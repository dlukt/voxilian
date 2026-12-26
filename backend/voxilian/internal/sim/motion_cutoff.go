package sim

import (
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

// A command may be the first observation of a changed policy. Clear
// controls before dispatch so the first fresh one survives the pulse.
func (e *Engine) syncPolicy() stepMode {
	next := e.samplePolicy()
	if next != e.observed {
		e.observed = next
		e.cutoffMotion()
	}
	return next.mode
}

func (e *Engine) cutoffMotion() {
	r := e.registry
	for _, item := range r.residentWorklist() {
		if p := r.verifyResident(item); p != nil {
			e.clearMotion(p, p.position)
		}
	}
	// A failed retirement restores this object. A staged entrant
	// has never accepted input and needs no reset.
	for _, id := range slices.Sorted(maps.Keys(r.retiring)) {
		p := r.retiring[id].player
		e.clearMotion(p, p.position)
	}
	// Local handoffs normally finish within one step. If a handoff
	// is parked, keep the route's accepted sequence on either outcome
	// without publishing an uncommitted destination.
	for _, id := range slices.Sorted(maps.Keys(r.migrations)) {
		rec := r.migrations[id]
		rec.entity.hasAccepted, rec.entity.lastAcceptedSeq = rec.hasFrontier, rec.frontier
		rec.queued = rec.queued[:0]
		e.clearMotion(rec.entity, rec.sourcePosition)
	}
	if sink, ok := e.movement.(MovementCutoffSink); ok {
		sink.OnMovementCutoff(e.CurrentTick())
	}
}

func (e *Engine) clearMotion(p *entity, pos world.Vec3) {
	p.activeHeldDirs, p.activeRun = 0, false
	p.pending, p.hasPending = MoveIntent{}, false
	if p.speed == 0 {
		return
	}
	p.speed = 0
	if e.movement != nil {
		// No volume changes, action disruption or other gameplay here.
		u := e.update(p, e.gameTick(), 0, false, false)
		u.Position = pos
		e.movement.OnMovement(u)
	}
}
