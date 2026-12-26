package sim

func (p *entity) heldAt(tick uint32) bool {
	return p.hold != nil && tick-p.hold.start < p.hold.duration
}

func (p *entity) cannotAttack(tick uint32) bool {
	return p.heldAt(tick) || p.blinded(tick)
}

// Holding a character discards directional intent without disturbing
// message ordering, yaw or acknowledgement of the last accepted input.
func (p *entity) movementControl(intent MoveIntent, tick uint32) MoveIntent {
	if p.heldAt(tick) || p.condition("spider_web", tick) != nil {
		intent.HeldDirs, intent.RunFlag = 0, 0
	}
	return intent
}

// applyHold runs on the target's owner. Only a mandatory backlash may
// replace a live hold. A moving target emits a stop right away.
func (e *Engine) applyHold(p *entity, source EntityID, ticks uint32, replace bool) bool {
	now := e.CurrentTick()
	if ticks == 0 || ticks >= 1<<31 || !replace && p.heldAt(now) {
		return false
	}
	e.breakTrance(p)
	p.hold = &timedSpell{source: source, spell: SpellProfile{ID: holdSpell, Effect: "hold", Harmful: true}, start: now, duration: ticks}
	e.stopBoundMovement(p, now)
	e.combatEffect(EffectCastResolved, source, p, holdSpell, 0)
	return true
}

func (p *entity) revenant() bool {
	return p.mob != nil && p.mob.slot.profile.Flags&MobRevenant != 0
}

func (p *entity) canHold(now uint32) bool { return !p.revenant() && !p.heldAt(now) }

// counterDuration operates in the spell's own time unit. Blind and
// Dazzle round whole seconds, while Free Action shortens milliseconds.
func (e *Engine) counterDuration(ward *timedSpell, value, chance, divisor int) (int, error) {
	if ward == nil {
		return value, nil
	}
	r, err := rollBounded(e.rng, 0, 100)
	if err != nil || r <= ward.amount*chance/100 {
		return 0, err
	}
	return value - value*ward.amount/divisor, nil
}

func (e *Engine) castHold(a, b *entity, c *pendingCast) error {
	ms := c.spell.Duration * 1000
	if ms == 0 {
		limit := 2000 + 40*c.power
		var err error
		ms, err = rollBounded(e.rng, limit/2, limit)
		if err != nil {
			return err
		}
	}
	return e.tryHold(a, b, ms, 0)
}

func (e *Engine) tryHold(a, b *entity, ms, floor int) error {
	return e.routeEffect(a, b, func(target *entity) error {
		now := e.CurrentTick()
		if !target.canHold(now) {
			return ErrActionDenied
		}
		duration, err := e.counterDuration(target.condition("free_action", now), ms, 15, 150)
		if err != nil {
			return err
		}
		if duration == 0 {
			e.combatEffect(EffectCastResolved, a.id, target, holdSpell, 0)
			return nil
		}
		ticks, err := CastTicks(max(floor, duration), e.tickHz)
		if err != nil || ticks >= 1<<31 || !e.applyHold(target, a.id, uint32(ticks), false) {
			return ErrInvalidCastTiming
		}
		return nil
	})
}

// Gaze reacts once to a real attack, even a miss. The attack that
// triggered it is already authorized and continues to resolution.
func (e *Engine) gaze(attacker, defender *entity, ranged bool) {
	now := e.CurrentTick()
	ward := defender.condition("gaze_of_the_basilisk", now)
	if ward == nil || !attacker.canHold(now) {
		return
	}
	factor, err := rollBounded(e.rng, 20, 25)
	if err != nil {
		return
	}
	if ranged && attacker.isPlayer {
		avoid, err := RollD100(e.rng)
		if err != nil || avoid < 50 {
			return
		}
	}
	_ = e.tryHold(defender, attacker, min(2500, max(500, ward.amount*factor)), 500)
}

func (e *Engine) stopBoundMovement(p *entity, now uint32) {
	p.activeHeldDirs, p.activeRun = 0, false
	if p.hasPending {
		p.pending = p.movementControl(p.pending, now)
	}
	if p.speed != 0 {
		update := e.finalize(p, now, 0, false, false)
		if e.movement != nil {
			e.movement.OnMovement(update)
		}
	}
}
