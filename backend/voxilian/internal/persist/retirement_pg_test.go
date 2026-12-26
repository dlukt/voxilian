package persist

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestRetirePlayerFlushPG(t *testing.T) {
	g := liveTraders(t)
	ctx := t.Context()
	if _, err := g.e.EnqueuePersonalAction(ctx, g.x, sim.PersonalAction{Kind: sim.ToggleSafety}); err != nil {
		t.Fatal(err)
	}
	v, err := g.e.EnqueuePlayerView(ctx, g.x)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := g.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT id FROM characters WHERE id=$1 FOR UPDATE", g.a); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	attempt, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { done <- g.p.RetirePlayer(attempt, g.a, g.x) }()
	waitBlockedBackend(t, g.pool, "%UPDATE characters%")
	if _, err = g.e.EnqueuePersonalAction(ctx, g.x, sim.PersonalAction{Kind: sim.ToggleSafety}); err == nil {
		t.Fatal("mutated retiring entity")
	}
	if _, err = g.e.EnqueuePlayerView(ctx, g.y); err != nil {
		t.Fatal(err)
	}
	if s, err := g.p.saver.Inspect(deathCharacterKey(g.a)); err != nil || !s.InFlight {
		t.Fatal(s, err)
	}
	select {
	case <-done:
		t.Fatal("left before commit")
	default:
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal("failed exit", err)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	live, err := g.e.EnqueuePlayerView(ctx, g.x)
	if err != nil || live.Entity.ID != v.Entity.ID || live.Durable.Flags != v.Durable.Flags {
		t.Fatal(live, err)
	}
	if s, err := g.p.saver.Inspect(deathCharacterKey(g.a)); err != nil || !s.Dirty || s.Blocked {
		t.Fatal(s, err)
	}
	// Shutdown stops new gameplay but must still finish outstanding saves.
	g.p.Ready = func() bool { return false }
	if err = g.p.RetirePlayer(ctx, g.a, g.x); err != nil {
		t.Fatal(err)
	}
	if _, err = g.e.EnqueuePlayerView(ctx, g.x); !errors.Is(err, sim.ErrEntityNotFound) {
		t.Fatal(err)
	}
	if s, err := g.p.saver.Inspect(deathCharacterKey(g.a)); err != nil || s.Dirty || s.KnownRevision != 1 {
		t.Fatal(s, err)
	}
	if err = g.p.Release(ctx, g.a); err != nil {
		t.Fatal(err)
	}
	if _, err = g.p.saver.Inspect(deathCharacterKey(g.a)); !errors.Is(err, sim.ErrAggregateNotTracked) {
		t.Fatal(err)
	}
	g.p.Ready = nil
	boot, err := g.p.LoadPlayerBootstrap(ctx, g.a)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := g.e.EnqueueAddPlayerEntityWithRecovery(ctx, boot)
	if err != nil || fresh.ID == g.x {
		t.Fatal(fresh, err)
	}
	if err = g.p.RetirePlayer(ctx, g.a, g.x); !errors.Is(err, sim.ErrEntityNotFound) {
		t.Fatal(err)
	}
	result, err := g.e.EnqueuePlayerView(ctx, fresh.ID)
	if err != nil || result.Entity.Position != v.Entity.Position || result.Durable.Flags != v.Durable.Flags || len(result.Durable.Items) != len(v.Durable.Items) {
		t.Fatal(result, err)
	}
}

func TestRetirePlayerDuringTradePG(t *testing.T) {
	g := liveTraders(t)
	ctx := t.Context()
	terms := g.terms(t)
	tx, err := g.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "LOCK TABLE ledger IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	trade := make(chan error, 1)
	go func() { trade <- g.p.Trade(ctx, terms) }()
	waitBlockedBackend(t, g.pool, "%ledger%")
	short, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancel()
	if err := g.p.RetirePlayer(short, g.a, g.x); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	go func() { done <- g.p.RetirePlayer(ctx, g.a, g.x) }()
	go func() { done <- g.p.RetirePlayer(ctx, g.b, g.y) }()
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-trade; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = <-done; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []int64{g.a, g.b} {
		if err = g.p.Release(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if n := g.p.saver.TrackedCount(); n != 0 {
		t.Fatal(n)
	}
	a, err := g.p.LoadPlayerBootstrap(ctx, g.a)
	if err != nil || len(a.Contents) != 0 || len(a.Durable.Items) != 2 || a.Durable.Items[1].ID != g.coins {
		t.Fatal(a, err)
	}
	b, err := g.p.LoadPlayerBootstrap(ctx, g.b)
	if err != nil || len(b.Contents) != 2 || len(b.Durable.Items) != 2 || b.Durable.Items[0].ID != g.bag {
		t.Fatal(b, err)
	}
	var legs int
	if err = g.pool.QueryRow(ctx, "SELECT count(*) FROM ledger WHERE kind=9").Scan(&legs); err != nil || legs != 2 {
		t.Fatal(legs, err)
	}
}

func TestRetirePlayerStalePG(t *testing.T) {
	g := liveTraders(t)
	ctx := t.Context()
	failed := make(chan sim.EntityID, 1)
	g.p.CheckpointFailed = func(id sim.EntityID, err error) { failed <- id }
	if _, err := g.pool.Exec(ctx, "UPDATE characters SET revision=revision+1,karma=317 WHERE id=$1", g.a); err != nil {
		t.Fatal(err)
	}
	if err := g.p.RetirePlayer(ctx, g.a, g.x); !errors.Is(err, store.ErrStaleRevision) {
		t.Fatal(err)
	}
	select {
	case id := <-failed:
		if id != g.x {
			t.Fatal(id)
		}
	default:
		t.Fatal("conflict went unreported")
	}
	if _, err := g.e.EnqueuePlayerView(ctx, g.x); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	if err := g.p.RetirePlayer(ctx, g.a, g.x); err != nil {
		t.Fatal(err)
	}
	// Partial cleanup is retried by admission under the account lock.
	canceled, stop := context.WithCancel(ctx)
	stop()
	if err := g.p.Release(canceled, g.a); err == nil {
		t.Fatal("cleanup missing authoritative read")
	}
	boot, err := g.p.LoadPlayerBootstrap(ctx, g.a)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := g.e.EnqueueAddPlayerEntityWithRecovery(ctx, boot)
	if err != nil {
		t.Fatal(err)
	}
	v, err := g.e.EnqueuePlayerView(ctx, fresh.ID)
	if err != nil || v.Durable.Karma != 317 {
		t.Fatal(v, err)
	}
	if s, err := g.p.saver.Inspect(deathCharacterKey(g.a)); err != nil || s.Blocked || s.Dirty || s.KnownRevision != 1 {
		t.Fatal(s, err)
	}
}

func TestRetirePlayerIgnoresUnprovenImagePG(t *testing.T) {
	g := liveTraders(t)
	ctx := t.Context()
	if _, err := g.e.EnqueuePersonalAction(ctx, g.x, sim.PersonalAction{Kind: sim.ToggleSafety}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.e.EnqueueCheckpointPlayer(ctx, sim.CharacterID(g.a), g.p.recordCheckpoint); err != nil {
		t.Fatal(err)
	}
	if ok, err := g.e.EnqueueFenceCheckpoint(ctx, sim.CharacterID(g.a), g.x); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := g.p.RetirePlayer(ctx, g.a, g.x); err != nil {
		t.Fatal(err)
	}
	if err := g.p.saver.FlushKey(ctx, deathCharacterKey(g.a)); !errors.Is(err, sim.ErrSaverReconcileRequired) {
		t.Fatal(err)
	}
	if err := g.p.Release(ctx, g.a); err != nil {
		t.Fatal(err)
	}
	r, err := g.p.store.LoadPlayerBootstrapRecovery(ctx, g.a)
	if err != nil || r.ExpectedRevision != 0 || r.Flags != 5 {
		t.Fatal(r, err)
	}
}
