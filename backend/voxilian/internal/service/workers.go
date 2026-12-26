package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dlukt/voxilian/internal/store"
)

// The startup and signal contexts cannot own worker lifetimes. After a
// signal, checkpoints stop first. Executors still deliver to the owner
// until every accepted result and retirement has been joined.
type workers struct {
	*worldRuntime
	owner, executors, background workerGroup
	stopping                     atomic.Bool
}

type worker struct {
	name string
	run  func(context.Context) error
}

type workerGroup struct {
	cancel context.CancelFunc
	done   <-chan struct{}
}

func (g workerGroup) stop() {
	if g.cancel != nil {
		g.cancel()
	}
}

func (g workerGroup) wait(ctx context.Context) error {
	if g.done == nil {
		return nil
	}
	select {
	case <-g.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *workers) launch(jobs ...worker) workerGroup {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var group sync.WaitGroup
	for _, job := range jobs {
		group.Go(func() {
			err := job.run(ctx)
			// Only report a fixed, local name. A remote error may contain a
			// connection URL, credentials or identity-provider response.
			if err != nil && !errors.Is(err, ctx.Err()) || ctx.Err() == nil && !w.stopping.Load() {
				w.fail(job.name + " worker exited")
			}
		})
	}
	go func() { group.Wait(); close(done) }()
	return workerGroup{cancel, done}
}

// start is called once, after handlers are built but before listening.
// On failure cancellation is issued here and the caller joins with its
// cleanup budget before closing fanout or releasing database ownership.
func (w *workers) start(ctx context.Context) (result error) {
	defer func() {
		if result != nil {
			w.abort()
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	started := make(chan struct{})
	w.owner = w.launch(worker{"simulation", func(run context.Context) error { return w.engine.RunReady(run, started) }})
	w.executors = w.launch(
		worker{"death", w.deaths.Run}, worker{"penalty", w.penalties.Run}, worker{"portal", w.portals.Run},
		worker{"world ownership", func(run context.Context) error {
			select {
			case <-w.store.OwnershipLost():
				return store.ErrWorldReplaced
			case <-run.Done():
				return nil
			}
		}},
	)
	for _, ready := range []<-chan struct{}{started, w.deaths.Ready(), w.penalties.Ready(), w.portals.Ready()} {
		select {
		case <-ready:
		case <-ctx.Done():
			return ctx.Err()
		case err := <-w.fatal:
			return err
		}
	}
	if !w.keys.Ready() {
		return errors.New("service: verification keys unavailable at startup")
	}
	if err := w.availability.Check(ctx); err != nil {
		return errors.Join(ctx.Err(), errors.New("service: final database readiness check failed"))
	}
	w.background = w.launch(
		worker{"signing key refresh", w.keys.Run},
		worker{"database monitor", func(run context.Context) error { w.availability.Run(run); return nil }},
		worker{"movement diagnostics", func(run context.Context) error { w.logAnomalies(run); return nil }},
		worker{"checkpoints", func(run context.Context) error {
			period := time.Duration(w.cfg.SnapshotIntervalSeconds) * time.Second
			return w.players.RunCheckpoints(run, w.clock, period, func(error) {
				w.log.Warn("periodic checkpoint failed", "tick", w.engine.CurrentTick())
			})
		}},
	)
	select {
	case err := <-w.fatal:
		return err
	default:
		return ctx.Err()
	}
}

func (w *workers) stopBackground() {
	w.stopping.Store(true)
	w.availability.Drain()
	w.background.stop()
}

// abort is the failure path, never a proof of graceful completion.
func (w *workers) abort() {
	w.stopBackground()
	w.executors.stop()
	w.owner.stop()
}

func (w *workers) wait(ctx context.Context) error {
	for _, group := range []workerGroup{w.background, w.executors, w.owner} {
		if err := group.wait(ctx); err != nil {
			return err
		}
	}
	return nil
}
