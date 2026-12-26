package sim

// Retain the projectile, even when the debit exhausts the equipped stack.
// No worker-provided effect data or hit roll is accepted on completion.
type pendingShot struct {
	target   EntityID
	weaponID int64
	ammo     Equipment
}

func (e *Engine) beginShot(a, b *entity, l loadout, cost int, unlawful bool) error {
	if !l.canShoot() {
		return ErrActionDenied
	}
	if e.automaticChanges == nil {
		return ErrPlayerBusy
	}
	after := a.view()
	v, err := ApplyExertion(a.vitals, int64(cost), false)
	if err != nil {
		return err
	}
	v, _, err = a.windBoost(v)
	if err != nil {
		return err
	}
	after.Status.Vitals = v
	if unlawful {
		after.Durable.Flags |= FlagOutlaw
	}
	q := l.ammoItem
	debits := []StackDebit{{ItemID: q.ID, ProtoID: q.ProtoID, Before: q.Qty, Amount: 1}}
	applyDebits(&after.Durable, debits)
	change, err := a.holdChange(after, a.stomachAnchorTick, debits)
	if err != nil {
		return err
	}
	a.change.shot = &pendingShot{target: b.id, weaponID: l.weaponItem.ID, ammo: l.ammo}
	if !e.automaticChanges(change) {
		_, _ = e.FinishPlayerChange(change.Token, ChangeAborted)
		return ErrPlayerBusy
	}
	e.disruptAttack(a)
	a.restArmed = false
	return nil
}

func (e *Engine) releaseShot(a *entity, shot *pendingShot) {
	swing, err := e.resolveSwing(a.id, shot.target, shot)
	if err == nil {
		_, err = e.applySwing(a.id, shot.target, swing)
	}
	if err != nil {
		// An absent, blocked or no longer hostile target cancels delivery.
		// Never send a handle for a target that left visibility.
		e.combatEffect(EffectMiss, a.id, a, 0, 0)
	}
}
