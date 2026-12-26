package persist

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
)

func expectOutcomes(t *testing.T, want string, success bool, n int32) func(string, bool) {
	t.Helper()
	var seen atomic.Int32
	t.Cleanup(func() {
		if got := seen.Load(); got != n {
			t.Errorf("%s outcomes %d, want %d", want, got, n)
		}
	})
	return func(op string, ok bool) {
		if op != want || ok != success {
			t.Errorf("wrong outcome %s %t", op, ok)
		}
		seen.Add(1)
	}
}

type drainable interface {
	Ready() <-chan struct{}
	Drain(context.Context) error
}

func sealPending(t *testing.T, ex drainable) {
	t.Helper()
	select {
	case <-ex.Ready():
	default:
		t.Fatal("executor not ready")
	}
	canceled, stop := context.WithCancel(t.Context())
	stop()
	if err := ex.Drain(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("returned before terminal receipt: %v", err)
	}
}

func joinSealed(t *testing.T, ex drainable) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	for range 2 {
		if err := ex.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeathDrainThroughDelivery(t *testing.T) {
	s := mustSaverForPersist(t)
	trackExecutorRoots(t, s, 0, 0)
	bs := &blockingDeathStore{fakeRecoveryStore: newFakeRecoveryStore(), entered: make(chan struct{}), release: make(chan struct{})}
	sink := &fakeCompletionSink{}
	ex, _ := startExecutor(t, DeathExecutorConfig{Observe: expectOutcomes(t, "death", true, 2), Workers: 1, QueueCapacity: 2, Store: bs, Saver: s, Sink: sink})
	seen := mustSubmit(t, ex, executorWork(t))
	<-bs.entered
	r, err := ex.ReserveImmediateDeath()
	if err != nil {
		t.Fatal(err)
	}
	queued := mustSubmit(t, ex, executorWork(t))
	sealPending(t, ex)
	r.CancelImmediateDeathWork()
	r.CancelImmediateDeathWork()
	if _, err := ex.ReserveImmediateDeath(); !errors.Is(err, ErrDeathExecutorNotRunning) {
		t.Fatal(err)
	}
	if _, err := ex.TrySubmit(executorWork(t)); !errors.Is(err, ErrDeathExecutorNotRunning) {
		t.Fatal(err)
	}
	sealPending(t, ex)
	close(bs.release)
	joinSealed(t, ex)
	for _, ch := range []<-chan ImmediateDeathPersistenceResult{seen, queued} {
		select {
		case v := <-ch:
			if v.Err != nil {
				t.Fatal(v.Err)
			}
		default:
			t.Fatal("missing delivery")
		}
	}
	if bs.calls != 2 || sink.numCalls() != 2 {
		t.Fatal(bs.calls, sink.numCalls())
	}
}

func TestExecutorDrainReserved(t *testing.T) {
	t.Run("portal", func(t *testing.T) {
		s := mustSaverForPersist(t)
		portalTestTrack(t, s, 7, 5)
		fs := newPortalFakeStore()
		fs.onPortal = echoPortalSuccess(5)
		cfg := portalTestConfig(fs, s, &portalFakeSink{})
		cfg.Observe = expectOutcomes(t, "portal", true, 1)
		ex, _ := startPortalExecutor(t, cfg)
		r, err := ex.ReservePortalOfLife()
		if err != nil {
			t.Fatal(err)
		}
		sealPending(t, ex)
		if _, err := ex.ReservePortalOfLife(); !errors.Is(err, ErrPortalExecutorNotRunning) {
			t.Fatal(err)
		}
		e, id := portalOrchestrationEngine(t, 7)
		if _, err = e.PlayerOrchestratePortalOfLife(id, portalOrchestrationInput(), r); err != nil {
			t.Fatal(err)
		}
		joinSealed(t, ex)
		ch, err := r.Result()
		if err != nil || len(ch) != 1 {
			t.Fatal(err)
		}
		if result := <-ch; result.Err != nil {
			t.Fatal(result.Err)
		}
	})
	t.Run("penalty", func(t *testing.T) {
		s := mustSaverForPersist(t)
		penaltyTestTrack(t, s, 7, 5)
		fs := newPenaltyFakeStore()
		fs.onPenalty = echoPenaltySuccess()
		cfg := penaltyTestConfig(fs, s, &penaltyFakeSink{})
		cfg.Observe = expectOutcomes(t, "penalty", true, 1)
		ex, _ := startPenaltyExecutor(t, cfg)
		r := mustReservePenalty(t, ex, 7)
		sealPending(t, ex)
		if _, err := ex.ReserveDeathPenaltyWork(7); !errors.Is(err, ErrPenaltyExecutorNotRunning) {
			t.Fatal(err)
		}
		if err := r.PrepareDeathPenaltyWork(penaltyTestCapture(t)); err != nil {
			t.Fatal(err)
		}
		if err := r.ActivateDeathPenaltyWork(); err != nil {
			t.Fatal(err)
		}
		joinSealed(t, ex)
		ch, err := r.Result()
		if err != nil || len(ch) != 1 {
			t.Fatal(err)
		}
		if result := <-ch; result.Err != nil {
			t.Fatal(result.Err)
		}
	})
	t.Run("rejected", func(t *testing.T) {
		s := mustSaverForPersist(t)
		ex, _ := startExecutor(t, DeathExecutorConfig{Workers: 1, QueueCapacity: 1, Store: newFakeRecoveryStore(), Saver: s, Sink: &fakeCompletionSink{}})
		r, err := ex.ReserveImmediateDeath()
		if err != nil {
			t.Fatal(err)
		}
		sealPending(t, ex)
		if err = r.PrepareImmediateDeathWork(sim.ImmediateDeathCapture{}, sim.PlayerVitalsRuntimeInputs{}); err == nil {
			t.Fatal("invalid capture")
		}
		joinSealed(t, ex)
	})
}

func TestDeathDrainEmptyQueue(t *testing.T) {
	s := mustSaverForPersist(t)
	trackExecutorRoots(t, s, 0, 0)
	bs := &blockingDeathStore{fakeRecoveryStore: newFakeRecoveryStore(), entered: make(chan struct{}), release: make(chan struct{})}
	close(bs.release)
	delivered, release := make(chan struct{}), make(chan struct{})
	sink := &fakeCompletionSink{onCall: func(_ int, _ sim.ImmediateDeathCompletion) (sim.EntitySnapshot, sim.DeathCompletionDisposition, error) {
		close(delivered)
		<-release
		return sim.EntitySnapshot{}, sim.DeathCompletionApplied, nil
	}}
	ex, _ := startExecutor(t, DeathExecutorConfig{Workers: 1, QueueCapacity: 1, Store: bs, Saver: s, Sink: sink})
	seen := mustSubmit(t, ex, executorWork(t))
	select {
	case <-delivered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("no delivery")
	}
	func() { defer close(release); sealPending(t, ex) }()
	joinSealed(t, ex)
	if len(seen) != 1 || (<-seen).Err != nil {
		t.Fatal("drain preceded notification")
	}
}
