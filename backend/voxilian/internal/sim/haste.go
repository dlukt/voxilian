package sim

// Each translated tick contributes one sample at the authorized speed.
// Retain partial moving seconds through stops and handoffs, including
// the fractional remainder after averaging mixed speeds.
type movementCost struct {
	samples, total int
}

func (e *Engine) chargeMovement(p *entity, speed uint8, tick uint32) {
	if !p.isPlayer || p.lifeState != PlayerLifeAlive {
		return
	}
	scaled := int(speed) * 5 / 6
	rate := 2 * scaled * scaled
	if h := p.condition("haste", tick); h != nil {
		rate = rate * (100 - h.amount) / 100
	}
	c := &p.moveCost
	c.total += rate
	c.samples++
	if c.samples < e.tickHz {
		return
	}
	cost := c.total / e.tickHz
	c.samples, c.total = 0, c.total%e.tickHz
	if _, err := e.PlayerApplyExertion(p.id, int64(cost), false); err != nil {
		impossibleState("movement exertion", err)
	}
}
