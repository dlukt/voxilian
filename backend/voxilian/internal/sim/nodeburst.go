package sim

import "slices"

func (e *Engine) burstState(p *entity) (Advancement, int64, error) {
	if e.automaticChanges == nil || e.deathRuntime.NowSeconds == nil {
		return Advancement{}, 0, ErrActionDenied
	}
	now := e.deathRuntime.NowSeconds()
	day := now / 86400
	state, err := DecodeAdvancement(p.durable.Advancement)
	if err != nil || len(state.ManaNodes) == 0 || now < 0 || state.NodeburstDay != nil && *state.NodeburstDay >= day {
		return Advancement{}, 0, ErrActionDenied
	}
	return state, day, nil
}

// Preserve the two special nodes while an ordinary node remains.
// Reverse ID order matches the source list made by prepending IDs.
func (a Advancement) burstCandidates() []uint16 {
	var ordinary, special []uint16
	for id := range a.ManaNodes {
		if id == feyNode || id == protectedNode {
			special = append(special, id)
		} else {
			ordinary = append(ordinary, id)
		}
	}
	if len(ordinary) == 0 {
		ordinary = special
	}
	slices.Sort(ordinary)
	slices.Reverse(ordinary)
	return ordinary
}

func (e *Engine) nodeburst(p *entity, c *pendingCast) error {
	state, day, err := e.burstState(p)
	if err != nil {
		return err
	}
	n := len(state.ManaNodes)
	available := state.burstCandidates()
	idx, _ := rollBounded(e.rng, 0, len(available)-1)
	id := available[idx]
	v, _, err := AdjustMaxMana(p.vitals, -state.ManaNodes[id])
	if err != nil || v.MaxMana < 1 {
		return ErrActionDenied
	}
	delete(state.ManaNodes, id)
	state.NodeburstDay = &day
	after := p.view()
	after.Durable.Advancement, err = state.Encode()
	if err != nil {
		return err
	}
	gain := n*n + n*n*c.power/100
	if v.Mana < 250 {
		v, _, err = GainMana(v, min(gain, 250-v.Mana), false)
		if err != nil {
			return err
		}
	}
	v, _, err = GainHealthNormal(v, gain/2)
	if err != nil {
		return err
	}
	after.Status.Vitals = v
	return e.deferRelease(p, c, after)
}

// A write on release is distinct from the original cast payment.
// Only its own token can complete it and publish the resulting spell.
func (e *Engine) deferRelease(p *entity, c *pendingCast, after PlayerView) error {
	if e.automaticChanges == nil {
		return ErrPlayerBusy
	}
	proposal, err := p.holdChange(after, p.stomachAnchorTick, nil)
	if err != nil {
		return err
	}
	if !e.automaticChanges(proposal) {
		_, _ = e.FinishPlayerChange(proposal.Token, ChangeAborted)
		return ErrPlayerBusy
	}
	p.change.release = c
	return nil
}
func (e *Engine) finishRelease(p *entity, c *pendingCast, committed bool) {
	if !committed {
		e.combatEffect(EffectCastFailed, p.id, p, c.spell.ID, 0)
		return
	}
	if c.risen != nil {
		if _, err := e.spawnSummon(p, *c.risen); err != nil {
			e.combatEffect(EffectCastFailed, p.id, p, c.spell.ID, 0)
			return
		}
	}
	if c.spell.Effect == "feign_death" {
		if err := e.playDead(p, c); err != nil {
			e.combatEffect(EffectCastFailed, p.id, p, c.spell.ID, 0)
			return
		}
	} else {
		e.combatEffect(EffectCastResolved, p.id, p, c.spell.ID, c.power)
	}
	if c.origin == OriginItem {
		return
	}
	e.schoolFeedback(p, c.spell)
	if c.spell.Effect == "reveal" {
		e.notify(p.id, c.equipment.description(true))
		if !c.equipment.discovered {
			return
		}
	}
	if c.spell.Effect == "defile" && c.defiled == 0 {
		return
	}
	if p.lifeState == PlayerLifeAlive && p.vitals.HP > 0 {
		e.train(p, practiceUse{ref: AbilityRef{ID: c.spell.ID, Spell: true}})
	}
}
