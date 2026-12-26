package sim

// The caster receives the whiteout once, independent of eligible
// occupants. Check live legal targets before drawing for each one.
func (e *Engine) flash(a *entity, c *pendingCast) error {
	ticks, err := CastTicks(750, e.tickHz)
	if err != nil {
		return err
	}
	until := e.elapsedTicks + uint64(ticks)
	a.flashUntil = until
	e.updatePerception(a)
	e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, c.power)
	r := c.spell.areaRadius()
	for _, p := range e.nearby(a.position, float64(r)) {
		if p == a {
			continue
		}
		if _, err := e.combatTarget(p.id); err != nil {
			continue
		}
		check, err := e.checkTarget(a, p, TargetCheck{Magic: true, Hostile: true, Reach: r})
		if err != nil || !check.ClearSight || p.mob != nil && !p.canHold(e.CurrentTick()) {
			continue
		}
		if roll, _ := RollD100(e.rng); roll > 33+2*c.power/3 {
			continue
		}
		_ = e.routeEffect(a, p, func(target *entity) error {
			if target.mob != nil {
				e.applyHold(target, a.id, uint32(e.tickHz), false)
				return nil
			}
			e.markAggression(a, target)
			e.breakTrance(target)
			target.flashUntil = until
			e.updatePerception(target)
			e.combatEffect(EffectCastResolved, a.id, target, c.spell.ID, c.power)
			return nil
		})
	}
	return nil
}
