package sim

func (p *entity) heldAt(tick uint32) bool {
	return p.hold != nil && tick-p.hold.start < p.hold.duration
}

func (p *entity) cannotAttack(tick uint32) bool {
	return p.heldAt(tick)
}

// Holding a character discards directional intent without disturbing
// message ordering, yaw or acknowledgement of the last accepted input.
func (p *entity) movementControl(intent MoveIntent, tick uint32) MoveIntent {
	if p.heldAt(tick) {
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
	e.combatEffect(EffectCastResolved, source, p, holdSpell, 0)
	return true
}
