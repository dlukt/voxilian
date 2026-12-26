package sim

func (e *Engine) canDisrupt(p *entity, s SpellProfile) bool {
	if s.Target != "room" || s.Harmful {
		return false
	}
	for _, f := range e.areas.cells[p.cell] {
		// A new cast stops the caster's own channel before release.
		if (f.source != p.id || f.period == 0) && e.inArea(f, p) {
			return true
		}
	}
	return false
}

func (e *Engine) discordance(p *entity, c *pendingCast) error {
	// Ending a field removes it from the cell index. Freeze the
	// eligible set before selecting or rolling any removals.
	var fields []*areaSpell
	for _, f := range e.areas.cells[p.cell] {
		if e.inArea(f, p) {
			fields = append(fields, f)
		}
	}
	if len(fields) == 0 {
		return ErrActionDenied
	}
	removed := 0
	if c.power >= 60 {
		idx, _ := rollBounded(e.rng, 0, len(fields)-1)
		e.endArea(fields[idx])
		removed++
	}
	for _, f := range fields {
		if f.ended {
			continue
		}
		chance := c.power
		if f.spell.School == 6 {
			chance /= 2
		}
		if roll, _ := RollD100(e.rng); roll < chance {
			e.endArea(f)
			removed++
		}
	}
	e.combatEffect(EffectCastResolved, p.id, p, c.spell.ID, removed)
	return nil
}
