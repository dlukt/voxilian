package persist

import (
	"context"
	"time"
)

// AllowCompletion is exclusively for owner-generated work. During
// shutdown, ticks and new client actions are already stopped. Previously
// frozen proposals and their dependent receipts can still use capacity.
func (p *Players) AllowCompletion() bool {
	return p.quiescent.Load() || p.Ready == nil || p.Ready()
}

// Quiesce is terminal for this service. Call after stopping new traffic
// and before sealing executor admission. A timeout does not cancel or
// report success for outstanding work. Repeating the barrier is safe.
func (p *Players) Quiesce(ctx context.Context) error {
	if err := retryOwner(ctx, func() error { return p.engine.EnqueueQuiesce(ctx) }); err != nil {
		return err
	}
	p.quiescent.Store(true)
	for {
		var pending bool
		err := retryOwner(ctx, func() error {
			var err error
			pending, err = p.engine.EnqueueResolvePending(ctx)
			return err
		})
		if err != nil || !pending {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}
