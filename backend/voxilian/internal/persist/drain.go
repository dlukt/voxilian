package persist

import (
	"context"
	"sync"
)

// workSet tracks admission through the final receipt. Queue capacity
// has a shorter lifetime, ending when the worker dequeues the job.
// No goroutine or callback is launched to wait for a canceled join.
type workSet struct {
	mu     sync.Mutex
	active int
	sealed chan struct{}
}

func (w *workSet) begin() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.sealed != nil {
		return false
	}
	w.active++
	return true
}

func (w *workSet) finish() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.active == 0 {
		panic("persist: duplicate work completion")
	}
	w.active--
	if w.active == 0 && w.sealed != nil {
		close(w.sealed)
	}
}

func (w *workSet) drain(ctx context.Context) error {
	w.mu.Lock()
	if w.sealed == nil {
		w.sealed = make(chan struct{})
		if w.active == 0 {
			close(w.sealed)
		}
	}
	done := w.sealed
	idle := w.active == 0
	w.mu.Unlock()
	if idle {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Drain rejects new submissions and reservations. Already-issued
// reservations keep their right to activate or cancel. Keep Run and
// the simulation owner alive until the join completes.
func (x *DeathExecutor) Drain(ctx context.Context) error   { return x.work.drain(ctx) }
func (x *PortalExecutor) Drain(ctx context.Context) error  { return x.work.drain(ctx) }
func (x *PenaltyExecutor) Drain(ctx context.Context) error { return x.work.drain(ctx) }

// Ready closes once portal reservations can be admitted.
func (x *PortalExecutor) Ready() <-chan struct{} { return x.ready }
