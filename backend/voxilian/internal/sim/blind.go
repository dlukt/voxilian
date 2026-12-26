package sim

func (p *entity) blinded(tick uint32) bool {
	return p.condition("blind", tick) != nil || p.condition("dazzle", tick) != nil
}

func (p *entity) canBlind(effect string, tick uint32) bool {
	return !p.revenant() && p.condition(effect, tick) == nil
}

func (p *entity) karma() int {
	if p.mob != nil {
		return p.mob.slot.profile.Karma
	}
	return int(p.durable.Karma)
}

func (e *Engine) castBlind(a, b *entity, c *pendingCast) error {
	s := c.spell
	seconds, chance, limit := s.Duration, 5, 20
	if s.Effect == "dazzle" {
		chance, limit = 10, 15
		if seconds == 0 {
			seconds = min(limit, max(3, c.power/12+(a.karma()-b.karma())/20))
		}
	} else if seconds == 0 {
		n := 5 + c.power/6
		var err error
		seconds, err = rollBounded(e.rng, n/2, n)
		if err != nil {
			return err
		}
	}
	seconds, err := e.counterDuration(b.condition("eagle_eyes", e.CurrentTick()), seconds, chance, 200)
	if err != nil {
		return err
	}
	if seconds == 0 {
		e.combatEffect(EffectCastResolved, a.id, b, s.ID, 0)
		return nil
	}
	effective := *c
	effective.spell.Duration = min(limit, max(3, seconds))
	return e.enchant(a, b, &effective, 0, effective.spell.Duration)
}
