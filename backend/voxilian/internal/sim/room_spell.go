package sim

// finiteField reports the upper duration and the size of one random
// step in milliseconds. Use a single draw at successful release.
func (s SpellProfile) finiteField(power int) (limit, unit int) {
	switch s.Effect {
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
