package sim

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/world"
)

type testLoop struct {
	pulses    chan bool
	admission chan string
}

func (l *testLoop) OwnerPulse(_ time.Duration, held bool) { l.pulses <- held }
func (l *testLoop) OwnerAdmission(kind string, _ int)     { l.admission <- kind }

func TestOwnerQuiescence(t *testing.T) {
	clk := newManualClock()
	obs := &testLoop{make(chan bool, 1), make(chan string, 32)}
	var pause atomic.Bool
	e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(9), Clock: clk, Loop: obs, Policy: func() (bool, bool, uint64) { return true, !pause.Load(), 0 }})
	if err := e.EnqueueQuiesce(t.Context()); !errors.Is(err, ErrEngineNotRunning) || <-obs.admission != "stopped" {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- e.RunReady(ctx, started) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("owner never started")
	}
	tk := clk.firstTicker()
	if tk == nil {
		t.Fatal("owner readiness preceded ticker")
	}
	duplicate := make(chan struct{})
	if err := e.RunReady(ctx, duplicate); !errors.Is(err, ErrEngineAlreadyRunning) {
		t.Fatal(err)
	}
	select {
	case <-duplicate:
		t.Fatal("second owner signaled readiness")
	default:
	}
	p, err := e.EnqueueAddEntity(ctx, world.Vec3{})
	if err != nil || <-obs.admission != "accepted" {
		t.Fatal(err)
	}
	if _, err = e.EnqueueMove(ctx, p.ID, MoveIntent{InputSeq: 1, HeldDirs: MoveDirRight}); err != nil {
		t.Fatal(err)
	}
	pulse := func(tick uint32, held bool) {
		t.Helper()
		tk.pulse(ingressTestTick)
		select {
		case h := <-obs.pulses:
			if h != held || e.CurrentTick() != tick {
				t.Fatal(h, e.CurrentTick())
			}
		case <-time.After(3 * time.Second):
			t.Fatal("owner stopped responding")
		}
	}
	pulse(1, false)
	pause.Store(true)
	for range 4 {
		pulse(1, true)
	}
	pause.Store(false)
	pulse(2, false)
	if err = e.EnqueueQuiesce(ctx); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		pulse(2, true)
	}
	if err = e.EnqueueRemoveEntity(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if err = e.EnqueueQuiesce(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, want := range []string{"accepted", "accepted", "accepted", "canceled"} {
		if got := <-obs.admission; got != want {
			t.Fatal(got, want)
		}
	}
	stopOwner(t, cancel, done)
	if tk.stopCount() != 1 {
		t.Fatal("ticker still running")
	}
	shutdown, exit := runOwner(t, e, clk)
	defer stopOwner(t, shutdown, exit)
	clk.mu.Lock()
	tk = clk.tickers[1]
	clk.mu.Unlock()
	pulse(3, false)
}
