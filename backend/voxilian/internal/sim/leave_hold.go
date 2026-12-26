package sim

import (
	"math"

	"github.com/dlukt/voxilian/internal/world"
)

// DeathPenaltyWorkFunc binds a nonblocking reservation after owner
// construction, when the executor has a completion sink.
type DeathPenaltyWorkFunc func(CharacterID) (DeathPenaltyWorkReservation, error)

func (f DeathPenaltyWorkFunc) ReserveDeathPenaltyWork(id CharacterID) (DeathPenaltyWorkReservation, error) {
	return f(id)
}

// Only the owner turns presence on a release gate into LeaveHold.
// The actor may walk off the gate while waiting for a reservation.
// Once the attempt is frozen the normal penalty life lock applies.
func (e *Engine) stepLeaveHold(p *entity) {
	r := e.deathRuntime
	if r.Penalties == nil || p.portalInFlight || p.changeError() != nil || p.leaveRetryAt > e.elapsedTicks || p.generation == math.MaxUint64 {
		return
	}
	w, ok := e.collision.(world.WorldSource)
	if !ok || w.VolumeFlagsAt(p.position)&world.Underworld == 0 {
		return
	}
	dest, ok := w.PortalAt(p.position)
	if !ok || dest != r.Home || !e.legalTransit(dest) {
		return
	}
	p.leaveRetryAt = e.elapsedTicks + uint64(e.tickHz)
	_, _ = e.orchestratePenalty(p.id, UnderworldExitResolvedInput{DefaultDeathCost: r.Cost}, e.rng, r.Penalties, &dest)
	if p.penaltyAttempt != nil {
		e.cancelTrade(p.id)
		e.breakTrance(p)
	}
}

// After reservation, never return to planning or read live cost. Only
// a rejected prepare/activation or explicit pre-Store notification
// can leave a frozen attempt inactive.
func (e *Engine) retryLeaveHold(p *entity) {
	if p.penaltyAttempt.persistenceActive || p.leaveRetryAt > e.elapsedTicks || p.changeError() != nil {
		return
	}
	p.leaveRetryAt = e.elapsedTicks + uint64(e.tickHz)
	_, _ = e.PlayerRetryDeathPenaltyPersistence(p.id, e.deathRuntime.Penalties)
}
