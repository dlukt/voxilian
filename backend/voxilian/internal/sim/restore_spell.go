package sim

// Direct healing always uses the recipient's current karma. The novice
// bonus comes after the Minor Heal cap and uses a separate draw.
func (e *Engine) healPlayer(a, b *entity, c *pendingCast) error {
	return e.routeEffect(a, b, func(target *entity) error {
		s := c.spell
		karma := int(target.durable.Karma)
		var amount int
		switch s.Effect {
		case "wand_heal":
			amount, _ = rollBounded(e.rng, s.Min, s.Max)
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

// A transfer is computed from both current residents. No side can become
// visible if authorization, calculation or delivery fails.
const mysticTouchMana = 3

type vitalTransfer struct {
	sender, receiver PlayerVitals
	effect           CombatEffect
	gain             int
}

func (e *Engine) planVitalTransfer(a, b *entity, effect string, power int) (vitalTransfer, error) {
	var plan vitalTransfer
	if a == b || b.mob != nil || a.mob != nil || power < 1 || power > 99 {
		return plan, ErrActionDenied
	}
	from, to := a.vitals, b.vitals
	var err error
	switch effect {
	case "breath_of_life":
		ceiling := min(to.MaxHP, 130)
		if b.condition("mark_of_dishonor", e.CurrentTick()) != nil {
			ceiling = min(ceiling, to.BaseMaxHP)
		} else {
			ceiling = min(130, 3*ceiling/2)
		}
		if from.HP <= 10 || to.HP >= ceiling {
			return plan, ErrActionDenied
		}
		percent := min(80, max(10, int(b.durable.Karma)))
		// HP is not bounded above. Scale the quotient and remainder
		// separately, and saturate the gain before the recipient cap.
		cost := min(from.HP-10, from.HP/100*percent+(from.HP%100)*percent/100)
		gain := min(ceiling-to.HP, int(satMul(int64(cost), int64(75+power/2))/100))
		if gain == 0 {
			return plan, ErrActionDenied
		}
		plan.sender, _, err = LoseHealth(from, cost, false)
		if err != nil {
			return plan, err
		}
		plan.receiver, plan.gain, err = GainHealthOvercap(to, gain)
		plan.effect = EffectHeal
	case "mystic_touch":
		ceiling := min(75, min(to.MaxMana, 50)*3/2)
		if from.Mana <= mysticTouchMana || to.Mana >= ceiling {
			return plan, ErrActionDenied
		}
		share := min(55, max(10, power/2))
		amount := min(from.Mana-mysticTouchMana, ceiling-to.Mana, max(1, int(satMul(int64(from.Mana), int64(share))/100)))
		plan.sender, _, err = LoseMana(from, amount)
		if err != nil {
			return plan, err
		}
		plan.receiver, plan.gain, err = GainMana(to, amount, false)
		plan.effect = EffectCastResolved
	case "relay":
		if from.Vigor <= 15 || to.Vigor >= 150 || to.WindSeconds != 0 {
			return plan, ErrActionDenied
		}
		units := int64(min(power, from.Vigor-10, 150-to.Vigor))
		plan.sender, err = ApplyExertion(from, units*ExertionPerVigor, false)
		if err != nil {
			return plan, err
		}
		plan.sender, _, err = a.windBoost(plan.sender)
		if err != nil {
			return plan, err
		}
		plan.receiver, err = ApplyExertion(to, -units*ExertionPerVigor*5/4, false)
		plan.effect = EffectCastResolved
		plan.gain = plan.receiver.Vigor - to.Vigor
	default:
		return plan, ErrActionDenied
	}
	return plan, err
}

func (e *Engine) transferVitals(a, b *entity, c *pendingCast) error {
	return e.routeEffect(a, b, func(target *entity) error {
		plan, err := e.planVitalTransfer(a, target, c.spell.Effect, c.power)
		if err != nil {
			return err
		}
		e.commitRuntimeVitals(a, plan.sender, "spell transfer sender")
		e.commitRuntimeVitals(target, plan.receiver, "spell transfer recipient")
		if c.spell.Effect == "mystic_touch" {
			e.reconcileMana(a, e.CurrentTick())
			e.reconcileMana(target, e.CurrentTick())
		}
		if plan.effect == EffectHeal {
			e.reconcileHealth(a, e.CurrentTick())
			e.reconcileHealth(target, e.CurrentTick())
		}
		e.combatEffect(plan.effect, a.id, target, c.spell.ID, plan.gain)
		return nil
	})
}
