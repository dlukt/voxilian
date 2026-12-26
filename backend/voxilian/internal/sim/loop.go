package sim

import (
	"context"
	"time"
)

// LoopObserver must not perform I/O or wait for clients. OwnerAdmission
// is called concurrently. Its outcomes are accepted, full, stopped and
// canceled. OwnerPulse runs on the owner after a step or held pulse.
type LoopObserver interface {
	OwnerPulse(work time.Duration, held bool)
	OwnerAdmission(outcome string, depth int)
}

func (e *Engine) observeAdmission(err error) {
	label := "canceled"
	switch err {
	case nil:
		label = "accepted"
	case ErrEngineNotRunning:
		label = "stopped"
	case ErrSimIngressFull:
		label = "full"
	}
	e.loop.OwnerAdmission(label, len(e.ingress))
}

func (e *Engine) runPulse() {
	held := e.quiescent || e.allowStep != nil && !e.allowStep()
	if held {
		if e.loop != nil {
			e.loop.OwnerPulse(0, true)
		}
		return
	}
	if e.loop == nil {
		e.Step()
		return
	}
	started := time.Now()
	e.Step()
	e.loop.OwnerPulse(time.Since(started), false)
}

type quiesce struct{}

func (quiesce) apply(e *Engine) (struct{}, error) {
	e.quiescent = true
	return struct{}{}, nil
}

// EnqueueQuiesce is a barrier for simulation ticks during drain.
// Completion, checkpoint and retirement commands remain available.
func (e *Engine) EnqueueQuiesce(ctx context.Context) error {
	_, err := submitOwner(ctx, e, quiesce{})
	return err
}
