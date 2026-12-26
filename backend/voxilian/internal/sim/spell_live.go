package sim

import "slices"

type timedSpell struct {
	form            *MobProfile
	next            uint32
	spell           SpellProfile
	source          EntityID
	power, amount   int
	start, duration uint32
}

func (e *Engine) attackSpell(a, b *entity, c *pendingCast) error {
	s := c.spell
	if !s.Harmful {
		return ErrActionDenied
	}
	// Resolve the paid cast once. Its origin and focus belong to the
	// original caster, while the defender is the source of a reflected hit.
	source, victim := a, b
	hit := *c
	if ward := b.condition("deflect", e.CurrentTick()); ward != nil && a != b {
		draw, err := rollBounded(e.rng, 0, 100)
		if err != nil {
			return err
		}
		if draw < ward.amount {
			source, victim = b, a
			hit.power, hit.unlawful = max(1, c.power/2), false
		}
	}
	origin := OriginPlayer
	if a.mob != nil {
		origin = OriginMonster
	} else if c.origin == OriginItem {
		origin = OriginItem
	}
	focus := a.focusPower(e.CurrentTick())
	bonus := 5
	if s.FocusBonus != nil {
		bonus = *s.FocusBonus
	} else if s.Effect == "drain" {
		bonus = 0
	}
	roll, err := RollAttackSpellDamage(e.rng, AttackSpellInput{
		Min: s.Min, Max: s.Max, Power: hit.power, Origin: origin, Policy: PolicyOrdinary,
		Focus:     ManaFocusInput{Active: focus > 0, Power: focus, Bonus: bonus},
		Signature: DamageSignature{Spell: uint32(ResistSpellAll | s.Damage)},
	})
	if err != nil {
		return err
	}
	result, err := e.areaHit(source, victim, &hit, roll.Damage, roll.Signature)
	if err != nil || s.Effect != "drain" || victim == a && result.Killed {
		return err
	}
	heal, err := VampiricDrainHeal(result.Applied, result.Killed, s.Max)
	if err != nil {
		return err
	}
	if a.mob != nil {
		e.healMob(a, a.id, s.ID, heal)
		return nil
	}
	_, n, err := e.PlayerGainHealthOvercap(a.id, heal)
	if err == nil {
		e.combatEffect(EffectHeal, a.id, a, s.ID, n)
	}
	return err
}

func (e *Engine) startTouch(a *entity, c *pendingCast) error {
	ms, err := TouchDurationMs(e.rng, c.power)
	if err != nil {
		return err
	}
	duration, err := CastTicks(ms, e.tickHz)
	if err != nil {
		return err
	}
	a.touch = &timedSpell{spell: c.spell, source: a.id, power: c.power, start: e.CurrentTick(), duration: uint32(duration)}
	e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, 0)
	return nil
}

func (t *timedSpell) touchDamage(rng RNG, karma int, undead bool) (int, error) {
	damage, err := RollTouchDamage(rng, t.spell.Min, t.spell.Max, t.power)
	if err != nil {
		return 0, err
	}
	if t.spell.Damage == ResistSpellHoly {
		damage, err = ApplyHolyTouchModifier(damage, karma, undead)
	}
	return max(1, damage), err
}

func (p *entity) illusionVictim() IllusionaryVictim {
	if m := p.mob; m != nil {
		return IllusionaryVictim{Kind: VictimMonster, Difficulty: m.slot.profile.Difficulty, MaxHP: m.maxHP, HP: m.hp}
	}
	return IllusionaryVictim{Kind: VictimPlayer, Intellect: p.combat.Intellect, MaxHP: p.vitals.MaxHP, HP: p.vitals.HP}
}

func (e *Engine) illusionSpell(a, b *entity, c *pendingCast) error {
	if !c.spell.Harmful {
		return ErrActionDenied
	}
	loss, err := RollIllusionaryWounds(b.illusionVictim(), c.power)
	if err != nil {
		return err
	}
	return e.applyIllusion(a, b, c, loss.Loss, loss.DurationMs)
}

func (e *Engine) applyIllusion(a, b *entity, c *pendingCast, loss, ms int) error {
	ticks, err := CastTicks(ms, e.tickHz)
	if err != nil {
		return err
	}
	// The absolute loss is already capped to current HP - 1. No extra
	// floor, armor, resistance, or damage cap can be introduced here.
	lossState := &timedSpell{source: a.id, spell: c.spell, start: e.CurrentTick(), duration: uint32(ticks)}
	_, err = e.routeDamage(a, b, damageIntent{amount: loss, spell: c.spell.ID, unlawful: c.unlawful, illusion: lossState})
	return err
}

func (e *Engine) stepSpellEffects(p *entity, tick uint32) {
	e.stepForget(p)
	e.stepConditions(p, tick)
	if t := p.touch; t != nil && tick-t.start >= t.duration {
		p.touch = nil
	}
	e.stepIllusions(p, tick)
}
func (e *Engine) stepIllusions(p *entity, tick uint32) {
	if len(p.illusions) == 0 {
		return
	}
	p.illusions = slices.DeleteFunc(p.illusions, func(s timedSpell) bool {
		if tick-s.start < s.duration {
			return false
		}
		alive := p.lifeState == PlayerLifeAlive && p.vitals.HP > 0
		if p.mob != nil {
			alive = p.mob.hp > 0
		}
		n, err := IllusionaryRefund(s.amount, alive)
		if err == nil && n > 0 {
			if p.mob != nil {
				e.healMob(p, s.source, s.spell.ID, n)
				return true
			}
			if _, gained, err := e.PlayerGainHealthNormal(p.id, n); err == nil {
				e.combatEffect(EffectHeal, s.source, p, s.spell.ID, gained)
			}
		}
		return true
	})
}

// Conditions are local to the resident. Their timestamps are absolute
// owner ticks, so quiescence never extends their authorized lifetime.
func (e *Engine) enchant(a, b *entity, c *pendingCast, ms, amount int) error {
	s := c.spell
	if s.Duration > 0 {
		ms = s.Duration * 1000
	}
	ticks, err := CastTicks(ms, e.tickHz)
	if err != nil || ticks >= 1<<31 {
		return ErrInvalidCastTiming
	}
	return e.routeEffect(a, b, func(target *entity) error {
		now := e.CurrentTick()
		if target.condition(s.Effect, now) != nil {
			return ErrActionDenied
		}
		if target.conditions == nil {
			target.conditions = make(map[string]*timedSpell)
		}
		target.conditions[s.Effect] = &timedSpell{spell: s, source: a.id, start: now, duration: uint32(ticks), power: c.power, amount: amount}
		e.startCondition(target, target.conditions[s.Effect])
		e.combatEffect(EffectCastResolved, a.id, target, s.ID, amount)
		return nil
	})
}

func (p *entity) focusPower(tick uint32) int {
	if focus := p.condition("mana_focus", tick); focus != nil {
		return focus.power
	}
	return p.runtimeInputs.ManaFocusPower
}
