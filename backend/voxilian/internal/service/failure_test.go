package service

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

type blockedSocket struct {
	session.Connection
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
}

func (s *blockedSocket) CloseNow() error {
	if s.calls.Add(1) == 1 && s.started != nil {
		close(s.started)
		<-s.release
	}
	return nil
}

func testWorld(t *testing.T) *worldRuntime {
	t.Helper()
	r, err := assemble(t.Context(), serviceFixture(t).boot(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.live.Close)
	return r
}

func runTestOwner(t *testing.T, r *worldRuntime) {
	t.Helper()
	run, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	ready := make(chan struct{})
	go func() { done <- r.engine.RunReady(run, ready) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("owner failed to start")
	}
	if err := r.availability.Check(run); err != nil {
		t.Fatal(err)
	}
}

func assertMetrics(t *testing.T, r *worldRuntime, want ...string) {
	t.Helper()
	w := httptest.NewRecorder()
	r.metrics.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	for _, line := range want {
		if !strings.Contains(w.Body.String(), line+"\n") {
			t.Errorf("missing metric %q", line)
		}
	}
}

func TestWorldFailureIsolation(t *testing.T) {
	r := testWorld(t)
	runTestOwner(t, r)
	ctx, stop := context.WithTimeout(t.Context(), 8*time.Second)
	defer stop()
	add := func(name string, sock *blockedSocket) (session.ID, int64, sim.EntityID) {
		t.Helper()
		account, id := r.newCharacterForTest(t, name, name)
		boot, err := r.players.LoadPlayerBootstrap(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		ent, err := r.engine.EnqueueAddPlayerEntityWithRecovery(ctx, boot)
		if err != nil {
			t.Fatal(err)
		}
		sid := r.sessions.Create(sock)
		for _, err := range []error{
			r.sessions.Authenticate(sid, name, account, time.Now().Add(time.Hour)),
			r.sessions.BeginEnterWorld(sid, id), r.sessions.CompleteEnterWorld(sid, id),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
		if _, err := r.presence.Activate(sid, id, ent.ID, world.CellCoord{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		return sid, id, ent.ID
	}
	blocked := &blockedSocket{started: make(chan struct{}), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(blocked.release) })
	defer release()
	sid, char, a := add("Finch", blocked)
	good := &blockedSocket{}
	_, _, b := add("Rook", good)
	control, err := pgx.Connect(ctx, r.cfg.PGDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close(ctx)
	if _, err = control.Exec(ctx, "UPDATE characters SET revision=revision+1,karma=317 WHERE id=$1", char); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.players.SaveNow(ctx) }()
	select {
	case <-blocked.started:
	case err := <-done:
		t.Fatal("missing disconnect", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// The database callback can be inside CloseNow while the single owner
	// still serves another character and both registries answer lookups.
	if _, err = r.engine.EnqueuePlayerView(ctx, b); err != nil {
		t.Fatal(err)
	}
	if _, err = r.engine.EnqueuePlayerView(ctx, a); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	if current, ok := r.presence.Controller(a); !ok || current != sid {
		t.Fatal(current)
	}
	if _, ok := r.sessions.Get(sid); !ok {
		t.Fatal("closed under registry lock")
	}
	release()
	if err = <-done; !errors.Is(err, store.ErrStaleRevision) {
		t.Fatal(err)
	}
	if blocked.calls.Load() != 1 || good.calls.Load() != 0 || !r.availability.Ready() {
		t.Fatal("wrong actor or world shutdown")
	}
	if _, err = r.presence.Deactivate(sid); err != nil {
		t.Fatal(err)
	}
	if _, err = r.presence.Activate(sid, char, a+1000, world.CellCoord{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	r.players.Failed(sim.ChangeToken{EntityID: a, Epoch: 1}, sim.ErrPlayerRecoveryRequired)
	if blocked.calls.Load() != 1 {
		t.Fatal("closed a replacement")
	}
	r.players.TransferFailed(sim.Transfer{Players: []sim.PlayerView{{Entity: sim.EntitySnapshot{ID: a}}, {Entity: sim.EntitySnapshot{ID: b}}}}, sim.ErrPlayerRecoveryRequired)
	if blocked.calls.Load() != 1 || good.calls.Load() != 1 {
		t.Fatal("wrong transfer participants")
	}
	assertMetrics(t, r, `voxilian_persistence_total{operation="save_now",outcome="failed"} 1`)
}

func TestWorldFatalWorker(t *testing.T) {
	r := testWorld(t)
	runTestOwner(t, r)
	permit, ok := r.mobs.Reserve()
	if !ok {
		t.Fatal("no permit")
	}
	permit.Submit(sim.MobDefeat{})
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	if err := r.mobs.DrainContext(ctx); err != nil {
		t.Fatal(err)
	}
	if r.availability.Ready() || r.availability.AllowMovement() || r.availability.Check(ctx) == nil {
		t.Fatal("fatal world reopened")
	}
	select {
	case err := <-r.fatal:
		if err == nil {
			t.Fatal("silent failure")
		}
	default:
		t.Fatal("lost worker error")
	}
	assertMetrics(t, r, `voxilian_persistence_total{operation="mob_kill",outcome="failed"} 1`)
}

func TestWorldFanoutMetrics(t *testing.T) {
	r := testWorld(t)
	assertMetrics(t, r, "voxilian_fanout_queue_depth 0", "voxilian_fanout_queue_capacity 1024", "voxilian_fanout_movement_drops_total 0")
	r.live.Close()
	r.live.FanoutRuntime.OnMovement(sim.MovementUpdate{})
	assertMetrics(t, r, "voxilian_fanout_queue_depth 0", "voxilian_fanout_movement_drops_total 1")
	other := testWorld(t)
	assertMetrics(t, other, "voxilian_fanout_movement_drops_total 0")
}
