package sim

// finiteField reports the upper duration and the size of one random
// step in milliseconds. Use a single draw at successful release.
func (s SpellProfile) finiteField(power int) (limit, unit int) {
	switch s.Effect {
	case "qorbane", "shalillebane":
		return (45 + 3*power) * 1000, 1
	case "antimagic_aura":
		return 60 + power, 1000
	}
	return 0, 0
}

func (e *Engine) castField(p *entity, c *pendingCast, limit, unit int) error {
	ms := c.spell.Duration * 1000
	if ms == 0 {
		n, err := rollBounded(e.rng, limit/2, limit)
		if err != nil {
			return err
		}
		ms = n * unit
	}
	if _, err := e.startArea(p, c, ms); err != nil {
		return err
	}
	e.combatEffect(EffectCastResolved, p.id, p, c.spell.ID, c.power)
	return nil
}

func (e *Engine) mobChanceBase(p *entity, base int) int {
	if e.roomAt(p, "antimagic_aura") != nil {
		return base * 3 / 2
	}
	return base
}

// Resolve only after a successful release. Do not retry a skipped
// reaction or let the hit itself count as a spell cast.
func (e *Engine) schoolFeedback(p *entity, s SpellProfile) {
	var key string
	var tag ResistanceTag
	switch s.School {
	case 1:
		key, tag = "shalillebane", ResistSpellUnholy
	case 2:
		key, tag = "qorbane", ResistSpellHoly
	default:
		return
	}
	field := e.roomAt(p, key)
	if field == nil || s.Level < 1 || s.Level > maxSpellLevel {
		return
	}
	a, err := e.combatPlayer(field.source)
	if err != nil {
		return
	}
	if _, err = e.combatTarget(p.id); err != nil {
		return
	}
	check, err := e.checkTarget(a, p, TargetCheck{Magic: true, Hostile: true, Reach: field.radius})
	if err != nil || !check.ClearSight {
		return
	}
	roll, err := rollBounded(e.rng, 8, 12)
	if err != nil {
		return
	}
	raw := field.power * s.Level * roll / 300
	if raw == 0 {
		return
	}
	hit := pendingCast{spell: field.spell, power: field.power, unlawful: check.Unlawful}
	_, _ = e.areaHit(a, p, &hit, raw, DamageSignature{Spell: uint32(ResistSpellAll | tag)})
}
