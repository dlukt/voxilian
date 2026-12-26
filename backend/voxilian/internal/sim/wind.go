package sim

// Aim here is a combat input, not a change to the base attribute.
func (e *Engine) weatherAim(p *entity) int {
	aim := p.combat.Aim
	if w := e.roomAt(p, "winds"); w != nil {
		aim -= w.power / 4
	}
	if f, _, _ := e.weatherAt(p, "sandstorm"); f != nil {
		aim -= f.power / 3
	}
	return max(1, aim)
}

func (e *Engine) spoiledShot(p *entity) bool {
	if w := e.roomAt(p, "winds"); w != nil {
		roll, _ := RollD100(e.rng)
		if roll < min(60, max(25, 10+w.power/2)) {
			return true
		}
	}
	if f, _, _ := e.weatherAt(p, "sandstorm"); f != nil {
		roll, _ := RollD100(e.rng)
		return roll < min(40, max(15, 10+f.power/3))
	}
	return false
}
