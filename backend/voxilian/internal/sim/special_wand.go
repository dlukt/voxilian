package sim

// These four implements are distinct from the learned spell roster.
// Their activation records use ID zero and cannot be selected by Cast.
func specialWand(proto int32) (SpellProfile, bool) {
	switch proto {
	case 4205:
		return SpellProfile{Effect: "wand_fire", Target: "combatant", Harmful: true, Range: 16, Min: 4, Max: 10, Damage: ResistSpellFire}, true
	case 4214:
		return SpellProfile{Effect: "wand_vampire", Target: "combatant", Harmful: true, Range: 16, Min: 2, Max: 6, Damage: ResistSpellUnholy | ResistSpellShock}, true
	case 4207:
		return SpellProfile{Effect: "wand_heal", Target: "player", Range: 16, Min: 2, Max: 10}, true
	case 4215:
		return SpellProfile{Effect: "staff_of_jolting", Target: "room", Harmful: true, Outlaw: true, Range: 20}, true
	}
	return SpellProfile{}, false
}

func (e *Engine) prepareImplement(p *entity, it PlayerInventoryItemState, r WandAction, s SpellProfile, next *PlayerDurableState) (*pendingCast, error) {
	if r.Gear != 0 {
		return nil, ErrActionDenied
	}
	delay := 2
	if s.Effect == "staff_of_jolting" {
		delay = 3
	}
	if err := e.itemCastReady(p, it, delay); err != nil {
		return nil, err
	}
	c := &pendingCast{origin: OriginItem, spell: s, target: r.Target, power: 1, success: true}
	_, check, err := e.checkCast(p, c)
	if err != nil || !check.ClearSight {
		return nil, ErrActionDenied
	}
	c.unlawful = check.Unlawful
	if s.Effect == "wand_vampire" {
		delta := karmaDelta(p.karma(), -80, 6, false)
		state, err := DecodeAdvancement(next.Advancement)
		if err != nil {
			return nil, err
		}
		next.Karma = state.addKarma(next.Karma, delta)
		next.Advancement, err = state.Encode()
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (e *Engine) strikeWithWand(a, b *entity, c *pendingCast) error {
	roll, err := RollD100(e.rng)
	if err != nil {
		return err
	}
	if roll >= min(90, max(10, a.runtimeInputs.EffectiveMysticism+a.combat.Aim)) {
		_, err = e.routeDamage(a, b, damageIntent{miss: true, unlawful: c.unlawful})
		return err
	}
	s := c.spell
	damage, err := rollBounded(e.rng, s.Min, s.Max)
	if err != nil {
		return err
	}
	_, err = e.areaHit(a, b, c, damage, DamageSignature{Spell: uint32(ResistSpellAll | s.Damage)})
	if err != nil || s.Effect != "wand_vampire" {
		return err
	}
	_, n, err := e.PlayerGainHealthNormal(a.id, damage-1)
	if err == nil && n > 0 {
		e.combatEffect(EffectHeal, a.id, a, 0, n)
	}
	return err
}

func (e *Engine) jolt(p *entity, c *pendingCast) error {
	for _, other := range e.nearby(p.position, float64(c.spell.Range)) {
		if other == p || !other.isPlayer {
			continue
		}
		target, err := e.combatPlayer(other.id)
		if err != nil {
			continue
		}
		check, err := e.checkTarget(p, target, TargetCheck{Magic: true, Hostile: true, Reach: c.spell.Range})
		if err != nil || !check.ClearSight || check.Unlawful && !c.unlawful {
			continue
		}
		roll, err := rollBounded(e.rng, 1, 8)
		if err != nil {
			return err
		}
		if roll == 1 {
			continue
		}
		if err = e.routeEffect(p, target, func(b *entity) error {
			e.breakTrance(b)
			e.markAggression(p, b)
			return nil
		}); err != nil {
			return err
		}
	}
	e.combatEffect(EffectCastResolved, p.id, p, 0, 0)
	return nil
}
