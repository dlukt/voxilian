package sim

// A change of Warp Time cannot grant a new full cast duration. Round
// the reweighted remainder upward so an interval never ends too soon.
func (e *Engine) updateWarp(p *entity, c *pendingCast, tick uint32) bool {
	elapsed := tick - c.start
	if elapsed >= c.duration {
		return true
	}
	power := e.songPower(p, "warp_time", 0)
	if c.warp == power {
		return true
	}
	remaining := uint64(c.duration - elapsed)
	denominator := uint64(100 + c.warp)
	ticks := (remaining*uint64(100+power) + denominator - 1) / denominator
	if ticks >= 1<<31 {
		return false
	}
	c.start, c.duration, c.warp = tick, uint32(ticks), power
	return true
}
