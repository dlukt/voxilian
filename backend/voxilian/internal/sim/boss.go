package sim

type bossControl struct {
	spell                      SpellProfile
	chance, counter, low, high int
}

func (p *entity) bossControl() (bossControl, bool) {
	if p.mob == nil {
		return bossControl{}, false
	}
	s := SpellProfile{Target: "combatant", Range: 32, Harmful: true}
	switch p.mob.slot.profile.Flags & mobBossControls {
	case MobLich:
		s.ID, s.Effect = 46, "blind"
		return bossControl{s, 15, 7, 20, 30}, true
	case MobLupoggKing:
		s.ID, s.Effect = holdSpell, "hold"
		return bossControl{s, 12, 5, 30, 45}, true
	}
	return bossControl{}, false
}

// The boss's innate attack occupies one attack opportunity. Do not
// also run the ordinary, mana-powered decision for the same spell.
func (e *Engine) tryBossControl(a, b *entity) bool {
	action, ok := a.bossControl()
	if !ok || !e.mobSpellAllowed(a, b, action.spell) {
		return false
	}
	if distanceSquared(a.position, b.position) <= 4 {
		draw, err := rollBounded(e.rng, 1, e.mobChanceBase(a, action.chance))
		if err != nil || draw != 1 {
			return false
		}
	}
	return e.bossControlHit(a, b, action)
}

func (e *Engine) bossControlHit(a, b *entity, action bossControl) bool {
	seconds, err := rollBounded(e.rng, action.low, action.high)
	if err != nil {
		return false
	}
	action.spell.Duration = seconds
	return e.resolvePaidSpell(a, b, &pendingCast{spell: action.spell, power: mobSpellPower, target: b.id, success: true}) == nil
}

// Call once after payment and release-time checks. School zero denotes
// a fired projectile. A countered action retains its original debit.
func (e *Engine) bossCounter(attacker, boss *entity, school int) bool {
	action, ok := boss.bossControl()
	if !ok || boss.trance != nil || boss.cannotAttack(e.CurrentTick()) || !e.mobSpellAllowed(boss, attacker, action.spell) {
		return false
	}
	if school != 2 || boss.mob.slot.profile.Flags&MobLich == 0 {
		draw, err := rollBounded(e.rng, 1, e.mobChanceBase(boss, action.counter))
		if err != nil || draw != 1 {
			return false
		}
	}
	return e.bossControlHit(boss, attacker, action)
}
