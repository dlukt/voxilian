package sim

// A static corpse has an entity handle but no combatant or movement
// history. Both preflight and release resolve the very same handle.
func (e *Engine) castTarget(a *entity, id EntityID, s SpellProfile, power int) (*entity, TargetResolution, error) {
	if s.Target == "corpse" || s.Effect == "portal_of_life" {
		check, err := e.corpseTarget(a, id, s, power)
		return nil, check, err
	}
	b, err := e.combatTarget(id)
	if err != nil {
		return nil, TargetResolution{}, err
	}
	check, err := e.spellTarget(a, b, s, power)
	return b, check, err
}

func (e *Engine) corpseTarget(a *entity, id EntityID, s SpellProfile, power int) (TargetResolution, error) {
	body, ok := e.ground.objects[id]
	if !ok || s.Target != "corpse" || s.Range != 3 || s.Harmful || body.Kind != KindCorpse || e.deathRuntime.NowSeconds == nil || e.ground.claims[id] != 0 || e.magicBlocked(a, power) {
		return TargetResolution{}, ErrActionDenied
	}
	now := e.deathRuntime.NowSeconds()
	if now < 0 || now >= body.ExpiresAt {
		return TargetResolution{}, ErrActionDenied
	}
	check, err := e.checkTarget(a, &entity{position: body.Position}, TargetCheck{Magic: true, Reach: s.Range})
	if err != nil || !check.ClearSight {
		return TargetResolution{}, ErrActionDenied
	}
	victim, _ := e.registry.lookup(e.registry.characters[body.Victim])
	if victim != nil && victim.portalInFlight && victim.portalAttempt.targetCorpseID == body.ID {
		return TargetResolution{}, ErrPlayerBusy
	}
	switch s.Effect {
	case "portal_of_life":
		if e.deathRuntime.ReservePortal == nil || victim == nil || victim.portalInFlight || victim.changeError() != nil || victim.penaltyAttempt != nil || victim.lifeState != PlayerLifeAlive && victim.lifeState != PlayerLifeAwaitingRespawn {
			return TargetResolution{}, ErrActionDenied
		}
		if p := victim.pendingDeath; p == nil || p.PortalUsed || p.CorpseID == nil || *p.CorpseID != body.ID || p.DeathTimeSeconds > now {
			return TargetResolution{}, ErrActionDenied
		}
	default:
		return TargetResolution{}, ErrActionDenied
	}
	return check, nil
}

func (e *Engine) castOnCorpse(a *entity, c *pendingCast) error {
	body := e.ground.objects[c.target]
	victim, err := e.registry.lookup(e.registry.characters[body.Victim])
	if err != nil {
		return err
	}
	now := e.deathRuntime.NowSeconds()
	if now >= body.ExpiresAt {
		return ErrActionDenied
	}
	permit, err := e.deathRuntime.ReservePortal()
	if err != nil {
		return err
	}
	input := PortalOfLifeResolvedInput{TargetCorpseID: body.ID, NowSeconds: now, SpellPower: c.power}
	if _, err = e.PlayerOrchestratePortalOfLife(victim.id, input, permit); err != nil {
		return err
	}
	victim.portalAttempt.caster, victim.portalAttempt.cast = a.id, c
	return nil
}

func (e *Engine) finishPortalSpell(attempt portalAttemptState, success bool) {
	if attempt.cast == nil {
		return
	}
	a, err := e.registry.lookup(attempt.caster)
	if err == nil && a.lifeState == PlayerLifeAlive && !a.recoveryRequired {
		e.finishRelease(a, attempt.cast, success)
	}
}
