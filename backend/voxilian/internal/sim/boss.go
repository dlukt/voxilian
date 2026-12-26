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
		draw, err := rollBounded(e.rng, 1, action.chance)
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
