package sim

import "github.com/dlukt/voxilian/internal/world"

// walk deliberately has no gameplay hooks. Keep a complete history
// even for frozen entities. Use the same tick-start worklist as a
// normal step so crossing a cell never causes a second integration.
func (e *Engine) walk() {
	frame, tick := e.advanceTick(true)
	for _, item := range e.registry.residentWorklist() {
		p := e.registry.verifyResident(item)
		if p == nil {
			continue
		}
		if p.isPlayer {
			if u, emit := e.stepEntity(p, tick); emit && e.movement != nil {
				e.movement.OnMovement(u)
			}
		}
		p.history.Append(PositionSample{Tick: frame, Position: p.position})
	}
	e.finishMovement(frame)
}

// Grace treats entrance to a transport volume as a static obstacle.
// Compare consecutive collision samples, including across cells. This
// also blocks underworld portals and rifts narrower than one step.
func (e *Engine) entersTransport(prev, next world.Vec3) bool {
	if w, ok := e.collision.(world.WorldSource); ok {
		if dest, inside := w.PortalAt(next); inside {
			if prior, wasInside := w.PortalAt(prev); !wasInside || prior != dest {
				return true
			}
		}
	}
	if len(e.rifts.live) == 0 {
		return false
	}
	cell, err := world.CellForPosition(next)
	if err != nil {
		return true
	}
	for _, id := range e.rifts.cells[cell] {
		r := e.rifts.live[id]
		if distanceSquared(next, r.origin) <= 1 && distanceSquared(prev, r.origin) > 1 {
			return true
		}
	}
	return false
}

// A receipt may install a new restriction after input admission. Use
// this same predicate on each walking pulse, including held controls.
// Never let walking interrupt an action or make a transaction progress.
func (e *Engine) graceMoveError(p *entity, tick uint32) error {
	if !p.isPlayer {
		return ErrPersistenceUnavailable
	}
	if p.lifeState != PlayerLifeAlive {
		return ErrPlayerNotAlive
	}
	if p.vitals.HP <= 0 || p.pendingDeath != nil || p.penaltyAttempt != nil || p.portalInFlight ||
		p.changeError() != nil || p.restArmed || e.trades[p.id] != nil ||
		p.trance != nil || p.rescueDue != 0 || e.channel(p.id) != nil ||
		p.heldAt(tick) || p.condition("spider_web", tick) != nil ||
		p.condition("fade", tick) != nil || p.condition("mana_focus", tick) != nil {
		return ErrPersistenceUnavailable
	}
	return nil
}
