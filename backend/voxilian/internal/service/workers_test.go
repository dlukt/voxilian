package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/observe"
	"github.com/dlukt/voxilian/internal/sim"
)

func testWorkers(t *testing.T, r *worldRuntime) *workers {
	t.Helper()
	w := &workers{worldRuntime: r}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		w.abort()
		if err := w.wait(ctx); err != nil {
			t.Error("workers did not join", err)
		}
	})
	return w
}

func TestWorldWorkersPG(t *testing.T) {
	r := testWorld(t)
	_, char := r.newCharacterForTest(t, "piper", "Piper")
	r.cfg.SnapshotIntervalSeconds = 1
	log := &blockedLog{first: make(chan []byte, 1), release: make(chan struct{})}
	close(log.release)
	var err error
	if r.log, err = observe.NewLogger(log, "info"); err != nil {
		t.Fatal(err)
	}
	w := testWorkers(t, r)
	start, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err = w.start(start); err != nil {
		t.Fatal(err)
	}
	cancel() // ending a successful startup budget must not stop the owner
	if !r.availability.Ready() {
		t.Fatal("not ready")
	}
	for _, ch := range []<-chan struct{}{r.deaths.Ready(), r.portals.Ready(), r.penalties.Ready()} {
		select {
		case <-ch:
		default:
			t.Fatal("premature readiness")
		}
	}
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	r.MovementAnomaly(sim.MovementAnomaly{EntityID: 123, Kind: sim.AnomalyExcessDisplacement})
	select {
	case event := <-log.first:
		if !strings.Contains(string(event), "movement corrected") {
			t.Fatal(string(event))
		}
	case <-ctx.Done():
		t.Fatal("missing audit")
	}
	boot, err := r.players.LoadPlayerBootstrap(ctx, char)
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.engine.EnqueueAddPlayerEntityWithRecovery(ctx, boot)
	if err != nil {
		t.Fatal(err)
	}
	if d, err := r.engine.EnqueueMove(ctx, a.ID, sim.MoveIntent{InputSeq: 1, HeldDirs: sim.MoveDirRight, SampleTick: r.engine.CurrentTick()}); err != nil || d != sim.MoveAccepted {
		t.Fatal(err, d)
	}
	for {
		saved, err := r.store.LoadPlayerBootstrapRecovery(ctx, char)
		if err != nil {
			t.Fatal(err)
		}
		if saved.PosX > 0 && saved.ExpectedRevision > 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("missing periodic checkpoint")
		case <-time.After(30 * time.Millisecond):
		}
	}
	w.stopBackground()
	if err = w.background.wait(ctx); err != nil || r.availability.Ready() {
		t.Fatal("monitor shutdown", err)
	}
	// This phase must leave the owner's mailbox and executors available.
	if err = r.players.Quiesce(ctx); err != nil {
		t.Fatal(err)
	}
	if err = r.players.RetirePlayer(ctx, char, a.ID); err != nil {
		t.Fatal(err)
	}
	if err = r.players.Release(ctx, char); err != nil {
		t.Fatal(err)
	}
	w.abort()
	if err = w.wait(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-r.fatal:
		t.Fatal(err)
	default:
	}
}

func TestWorkerStartupFailure(t *testing.T) {
	for _, stage := range []string{"canceled", "owner", "postgres"} {
		t.Run(stage, func(t *testing.T) {
			r := testWorld(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			switch stage {
			case "canceled":
				cancel()
			case "owner":
				run, stop := context.WithCancel(t.Context())
				ready, done := make(chan struct{}), make(chan error, 1)
				go func() { done <- r.engine.RunReady(run, ready) }()
				defer func() { stop(); <-done }()
				select {
				case <-ready:
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			case "postgres":
				r.store.Close()
			}
			w := testWorkers(t, r)
			err := w.start(ctx)
			if err == nil || r.availability.Ready() || errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(stage, err)
			}
			if stage == "owner" && !strings.Contains(err.Error(), "simulation") {
				t.Fatal(err)
			}
			join, stop := context.WithTimeout(t.Context(), time.Second)
			defer stop()
			if err := w.wait(join); err != nil {
				t.Fatal("leaked after failure", err)
			}
		})
	}
}

func TestUnexpectedWorkerExit(t *testing.T) {
	for _, why := range []error{nil, errors.New("remote failure with private data")} {
		ready := observe.NewReadiness()
		r := &worldRuntime{environment: &environment{availability: observe.NewAvailability(ready, func(context.Context) error { return nil }, time.Now)}, fatal: make(chan error, 1)}
		if err := r.availability.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
		w := testWorkers(t, r)
		w.background = w.launch(worker{"sentinel", func(context.Context) error { return why }})
		select {
		case err := <-r.fatal:
			if r.availability.Ready() || strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), "sentinel") {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("worker termination ignored")
		}
	}
}
