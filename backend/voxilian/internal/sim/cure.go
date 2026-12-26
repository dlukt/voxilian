package sim

func (p *entity) needsCure(effect string, tick uint32) bool {
	switch effect {
	case "cure_disease":
		return p.condition("palsy", tick) != nil || p.condition("dementia", tick) != nil
	case "cure_poison":
		return p.condition("poison", tick) != nil
	}
	return false
}

// A single roll handles both diseases. A partial cure reduces the live
// penalty without resetting the poison pulse or the expiry deadline.
func (e *Engine) cure(a, b *entity, c *pendingCast) error {
	return e.routeEffect(a, b, func(target *entity) error {
		now := e.CurrentTick()
		if !target.needsCure(c.spell.Effect, now) {
			return ErrActionDenied
		}
		roll, err := RollD100(e.rng)
		if err != nil {
			return err
		}
		keys := []string{"palsy", "dementia"}
		if c.spell.Effect == "cure_poison" {
			keys = []string{"poison"}
		}
		for _, key := range keys {
			x := target.condition(key, now)
			if x == nil {
				continue
			}
			old := x.amount
			reduced := old - old*c.power/100
			clear := reduced <= 2
			if key == "poison" {
				clear = old <= 100 || reduced < 100 || reduced < old/10
			}
			if roll < c.power || clear {
				delete(target.conditions, key)
			} else {
				x.amount = reduced
			}
		}
		target.refreshAttributes(now)
		e.combatEffect(EffectCastResolved, a.id, target, c.spell.ID, 0)
		return nil
	})
}
