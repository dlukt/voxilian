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
