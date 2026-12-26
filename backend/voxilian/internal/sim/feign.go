package sim

// The channel and the personal defense share one lifetime. No ground
// corpse, life transition, death receipt or respawn timer is involved.
func (e *Engine) playDead(p *entity, c *pendingCast) error {
	ch, err := e.startChannel(p, c)
	if err != nil {
		return err
	}
	e.endCondition(p, "morph", e.CurrentTick())
	e.endCondition(p, "illusionary_form", e.CurrentTick())
	if p.conditions == nil {
		p.conditions = make(map[string]*timedSpell)
	}
	ch.amount = 3 * c.power
	p.conditions["feign_death"] = &ch.timedSpell
	return nil
}
