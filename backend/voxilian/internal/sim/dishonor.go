package sim

func (e *Engine) markDishonor(a, b *entity, c *pendingCast) error {
	ms, reduction := 120000, 0
	if b.isPlayer {
		ms += 4000 * c.power
		reduction = (b.vitals.RestThreshold - minRestThreshold) * min(100, max(0, -b.karma())) / 100
	}
	return e.enchant(a, b, c, ms, reduction)
}

func (e *Engine) startDishonor(p *entity, c *timedSpell) {
	if p.mob != nil {
		if caster, err := e.registry.lookup(c.source); err == nil && e.canPursue(p, caster) {
			p.mob.ai.target = c.source
		}
		return
	}
	v := p.vitals
	if p.karma() < 0 {
		var err error
		v, err = ApplyExertion(v, 200000, false)
		if err != nil {
			impossibleState("dishonor exertion", err)
		}
		v, _, err = p.windBoost(v)
		if err != nil {
			impossibleState("dishonor second wind", err)
		}
	}
	e.commitRuntimeVitals(p, v, "dishonor health and vigor")
	e.reconcileHealth(p, c.start)
	if e.refresh != nil {
		e.refresh(p.view())
	}
}
