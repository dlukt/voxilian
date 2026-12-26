package sim

func repayHealth(v PlayerVitals, debt int) PlayerVitals {
	if v.HP > 0 && debt > 0 {
		v.HP = max(1, v.HP-debt)
	}
	return v
}

// DurableVitals removes temporary effects from a detached snapshot.
// Reconciliation and the owner's HUD continue to use live Vitals.
func (s PlayerStatus) DurableVitals() PlayerVitals {
	return repayHealth(restoreMorph(s.Vitals, s.morphHP), s.healthDebt)
}

func (e *Engine) denyWounds(a *entity, c *pendingCast) error {
	gain := a.healthLimit() - a.vitals.HP
	if gain <= 0 {
		return ErrActionDenied
	}
	percent := (c.power + 1) / 5
	keep := gain/100*percent + gain%100*percent/100
	ms := 0
	if c.spell.Duration == 0 {
		base, _ := rollBounded(e.rng, 10000, 20000)
		ms = min(120000, max(20000, base+c.power*1000))
	}
	if err := e.enchant(a, a, c, ms, gain-keep); err != nil {
		return err
	}
	v := a.vitals
	v.HP += gain
	e.commitRuntimeVitals(a, v, "denial")
	e.reconcileHealth(a, e.CurrentTick())
	return nil
}
