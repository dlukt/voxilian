package sim

// Direct healing always uses the recipient's current karma. The novice
// bonus comes after the Minor Heal cap and uses a separate draw.
func (e *Engine) healPlayer(a, b *entity, c *pendingCast) error {
	return e.routeEffect(a, b, func(target *entity) error {
		s := c.spell
		karma := int(target.durable.Karma)
		var amount int
		switch s.Effect {
		case "heal":
			roll, err := rollBounded(e.rng, s.Min, s.Max)
			if err != nil {
				return err
			}
			amount = min(10, max(1, roll+(c.power+1)/20+karma/20))
			if !PKEligible(target.vitals.BaseMaxHP, target.durable.Flags) {
				bonus, _ := rollBounded(e.rng, 2, 5)
				amount += bonus
			}
		case "hospice":
			roll, _ := rollBounded(e.rng, -3, 3)
			amount = min(25, max(0, roll+c.power/5+karma/10))
		case "major_heal":
			roll, _ := rollBounded(e.rng, 7, 13)
			amount = min(50, max(0, roll+c.power/5+karma/5))
		default:
			return ErrActionDenied
		}
		_, gained, err := e.PlayerGainHealthNormal(target.id, amount)
		if err == nil {
			e.combatEffect(EffectHeal, a.id, target, s.ID, gained)
		}
		return err
	})
}
