package sim

import (
	"context"
	"errors"
)

var ErrEngineActive = errors.New("sim: quiesce the owner before draining gameplay work")

type resolvePending struct{}

// No gameplay clock advances here. An in-flight job keeps the barrier
// pending until its receipt reaches the owner. Receipts may themselves
// create a dependent change (for example a killer's confirmed award).
func (resolvePending) apply(e *Engine) (bool, error) {
	if !e.quiescent {
		return false, ErrEngineActive
	}
	pending := len(e.transfers) > 0
	for _, ref := range e.registry.residentWorklist() {
		p := e.registry.verifyResident(ref)
		if p == nil {
			continue
		}
		if p.mob != nil && p.mob.defeat != nil {
			pending = true
		}
		if !p.isPlayer {
			continue
		}
		if p.recoveryRequired {
			// Do not write untrusted state. Retirement owns recovery.
			continue
		}
		if p.penaltyAttempt != nil && !p.penaltyAttempt.persistenceActive {
			// Only pre-Store failures may reach this point. Retry the same
			// frozen plan in place of waiting for a gameplay timer.
			_, _ = e.PlayerRetryDeathPenaltyPersistence(p.id, e.deathRuntime.Penalties)
		}
		if len(e.deferredGains) > 0 && p.penaltyAttempt == nil {
			e.retryGain(p)
		}
		if p.change != nil || p.portalInFlight || p.lifeState == PlayerLifeDeathPersisting || p.lifeState == PlayerLifeDeathPenaltyPersisting || len(p.killCredits) > 0 {
			pending = true
		}
	}
	return pending, nil
}

// EnqueueResolvePending retries owner-held proposals and reports if any
// admitted obligation remains. Keep all producers and consumers running.
func (e *Engine) EnqueueResolvePending(ctx context.Context) (bool, error) {
	return submitOwner(ctx, e, resolvePending{})
}
