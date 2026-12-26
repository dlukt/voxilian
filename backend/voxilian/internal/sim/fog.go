package sim

func (e *Engine) fogLifetime(effect string, p int) (int, error) {
	if effect == "fog" {
		base := min(p+20, 95)
		n, err := rollBounded(e.rng, base-15, base+15)
		return max(22500, min(150000, n*750)), err
	}
	base := min(4*p/3+20, 130)
	if effect == "spider_web" {
		n, err := rollBounded(e.rng, base-20, base+20)
		return max(20, min(150, n)) * 1000, err
	}
	return RollWallLifetimeMs(e.rng, base)
}

// A monster's last wire speed can remain nonzero between AI turns.
// Check successive owner positions instead, including across handoffs.
func (p *entity) webCandidate(tick uint32) bool {
	if p.condition("spider_web", tick) != nil || p.mob != nil && p.mob.slot.profile.Flags&MobWebImmune != 0 {
		return false
	}
	h := p.history
	if h.count < 2 {
		return p.speed != 0
	}
	old := h.buf[(h.start+h.count-2)%len(h.buf)]
	return tick-old.Tick == 1 && (p.position.X != old.Position.X || p.position.Z != old.Position.Z)
}

func (e *Engine) bindWeb(a, b *entity, c *pendingCast) {
	h := min(5, 3+c.power/33)
	n, err := rollBounded(e.rng, h-2, h)
	if err != nil {
		return
	}
	if b.mob != nil {
		n = n * 3 / 2
	}
	if err = e.enchant(a, b, c, 1000*n, 0); err == nil && c.unlawful {
		a.durable.Flags |= FlagOutlaw
	}
}

func (e *Engine) poisonFog(a, b *entity, c *pendingCast) {
	if !b.isPlayer {
		return
	}
	r, err := RollD100(e.rng)
	if err != nil || r >= min(90, 50+c.power/2) {
		return
	}
	tick := e.CurrentTick()
	existing := b.condition("poison", tick)
	if existing != nil {
		refresh, err := rollBounded(e.rng, 1, 30)
		if err != nil || refresh != 1 || e.resistsPoison(b) {
			return
		}
		// Refresh the one existing pulse schedule. A cloud cannot
		// suppress damage indefinitely by resetting the next pulse.
		err = e.routeEffect(a, b, func(target *entity) error {
			x := target.condition("poison", tick)
			if x != existing {
				return ErrActionDenied
			}
			x.source, x.start, x.duration, x.amount = a.id, tick, uint32(180*e.tickHz), 5000
			return nil
		})
		if err != nil {
			return
		}
	} else {
		err = e.applyExposure(a, b, Exposure{Kind: "poison", OneIn: 1, Seconds: 180, Amount: 5000})
		if err != nil || b.condition("poison", tick) == nil {
			return
		}
	}
	if c.unlawful {
		a.durable.Flags |= FlagOutlaw
	}
}
