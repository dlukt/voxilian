package sim

func (p *entity) battleOffense(tick uint32) int {
	bonus := 0
	if b := p.condition("bless", tick); b != nil {
		bonus += b.amount
	}
	if c := p.condition("karahols_curse", tick); c != nil {
		bonus += 100 + 2*c.amount
	}
	return bonus
}

// Attack modifiers act after weapon proficiency and attribute scaling.
// A miss never consumes a bonus draw.
func (e *Engine) battleDamage(a *entity, raw int) (int, error) {
	tick := e.CurrentTick()
	if b := a.condition("bless", tick); b != nil {
		bonus, err := rollBounded(e.rng, 0, b.amount/33)
		if err != nil {
			return 0, err
		}
		raw += bonus
	}
	if c := a.condition("karahols_curse", tick); c != nil {
		bonus, err := rollBounded(e.rng, 0, c.amount/20)
		if err != nil {
			return 0, err
		}
		raw += 1 + bonus
	}
	return raw, nil
}

// Expiry and dispels share teardown. A late tick after a write barrier
// consumes the elapsed portion of the backlash, never extending it.
func (e *Engine) endCondition(p *entity, key string, now uint32) {
	c := p.conditions[key]
	delete(p.conditions, key)
	if key == "seduce" && p.mob != nil && c != nil {
		p.mob.resetAllegiance(now)
	}
	if key == "feign_death" && c != nil {
		e.stopChannel(p.id)
	}
	if key == "morph" && c != nil {
		e.commitRuntimeVitals(p, restoreMorph(p.vitals, c.amount), "revert morph")
		e.reconcileHealth(p, now)
	}
	if key == "denial" && c != nil {
		e.commitRuntimeVitals(p, repayHealth(p.vitals, c.amount), "repay denial")
		e.reconcileHealth(p, now)
	}
	if key == "mark_of_dishonor" && p.isPlayer {
		e.reconcileHealth(p, now)
		if e.refresh != nil {
			e.refresh(p.view())
		}
	}
	if key != "karahols_curse" || c == nil || p.lifeState != PlayerLifeAlive {
		return
	}
	ticks := (c.duration + 5) / 6
	if age := now - c.start; age >= c.duration {
		late := age - c.duration
		if late >= ticks {
			return
		}
		ticks -= late
	}
	e.applyHold(p, p.id, ticks, true)
}
