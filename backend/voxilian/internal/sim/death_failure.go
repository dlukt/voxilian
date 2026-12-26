package sim

import "context"

type failedDeath DeathAttemptToken

func (f failedDeath) apply(e *Engine) (struct{}, error) {
	p, duplicate, err := e.classifyDeathCompletion(DeathAttemptToken(f))
	if err != nil {
		return struct{}{}, err
	}
	if duplicate {
		return struct{}{}, ErrDeathAttemptMismatch
	}
	p.recoveryRequired = true
	return struct{}{}, nil
}

// EnqueueFailedDeath fences only the correlated, still-pending attempt.
// The next admission must hydrate a new entity from materialized state.
func (e *Engine) EnqueueFailedDeath(ctx context.Context, t DeathAttemptToken) error {
	_, err := submitOwner(ctx, e, failedDeath(t))
	return err
}

type failedPenalty DeathPenaltyAttemptToken

func (f failedPenalty) apply(e *Engine) (struct{}, error) {
	p, err := e.resolvePlayerAnyLife(f.EntityID)
	if err != nil {
		return struct{}{}, err
	}
	if p.lifeState != PlayerLifeDeathPenaltyPersisting || p.penaltyAttempt == nil || !p.penaltyAttempt.persistenceActive || p.penaltyAttempt.capture.Token != DeathPenaltyAttemptToken(f) {
		return struct{}{}, ErrDeathPenaltyAttemptMismatch
	}
	p.recoveryRequired = true
	return struct{}{}, nil
}

// EnqueueFailedPenalty leaves the active attempt locked until recovery.
// No other owner, epoch or completed release can be fenced by this token.
func (e *Engine) EnqueueFailedPenalty(ctx context.Context, t DeathPenaltyAttemptToken) error {
	_, err := submitOwner(ctx, e, failedPenalty(t))
	return err
}

type failedPortal PortalAttemptToken

func (f failedPortal) apply(e *Engine) (struct{}, error) {
	p, err := e.resolvePlayerAnyLife(f.EntityID)
	if err != nil {
		return struct{}{}, err
	}
	if !p.portalInFlight || f.Epoch == 0 || f.Epoch != p.portalEpoch || f.CharacterID != p.characterID {
		return struct{}{}, ErrPortalAttemptMismatch
	}
	p.recoveryRequired = true
	return struct{}{}, nil
}

// EnqueueFailedPortal preserves the unresolved attempt until the target
// retires. Only a new admission can recover its outcome from storage.
func (e *Engine) EnqueueFailedPortal(ctx context.Context, t PortalAttemptToken) error {
	_, err := submitOwner(ctx, e, failedPortal(t))
	return err
}
