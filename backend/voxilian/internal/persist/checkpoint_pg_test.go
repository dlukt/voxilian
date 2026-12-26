package persist

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func checkpointWait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("waiting for", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestSaveNowPG(t *testing.T) {
	clk := &grindClock{captureTestTicker{ch: make(chan time.Time)}}
	g := liveTradersWithClock(t, clk)
	ctx := t.Context()
	if _, err := g.e.EnqueueMove(ctx, g.x, sim.MoveIntent{InputSeq: 21, HeldDirs: sim.MoveDirRight, RunFlag: 1}); err != nil {
		t.Fatal(err)
	}
	for range 24 {
		clk.ch <- time.Time{}
	}
	v, err := g.e.EnqueuePlayerView(ctx, g.x)
	if err != nil || v.Entity.Position.X <= 31 {
		t.Fatal(v.Entity, v.Status, err)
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
	go func() { done <- g.p.SaveNow(ctx) }()
	waitBlockedBackend(t, g.pool, "%UPDATE characters%")
	// Other keys can finish while the first row is locked.
	checkpointWait(t, "independent checkpoint", func() bool {
		s, err := g.p.saver.Inspect(deathCharacterKey(g.b))
		return err == nil && s.KnownRevision == 1
	})
	select {
	case <-done:
		t.Fatal("reported success before write")
	default:
	}
	// The owner continues to run and the pending image stays frozen.
	if _, err := g.e.EnqueuePersonalAction(ctx, g.x, sim.PersonalAction{Kind: sim.ToggleSafety}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	r, err := g.p.store.LoadPlayerBootstrapRecovery(ctx, g.a)
	if err != nil {
		t.Fatal(err)
	}
	var vitals sim.PlayerVitals
	x, _ := MetersToStoreMillimeters(v.Entity.Position.X)
	if json.Unmarshal(r.Vitals, &vitals) != nil || vitals != v.Status.DurableVitals() || r.PosX != x || r.Flags != v.Durable.Flags || len(r.Spells) != 1 || len(r.Skills) != 1 || r.ExpectedRevision != 1 {
		t.Fatal(r, vitals)
	}
	for range 2 {
		if err = g.p.SaveNow(ctx); err != nil {
			t.Fatal(err)
		}
	}
	r, err = g.p.store.LoadPlayerBootstrapRecovery(ctx, g.a)
	if err != nil || r.Flags == v.Durable.Flags || r.ExpectedRevision != 2 || len(r.Contents) != 1 {
		t.Fatal(r, err)
	}
	s, err := g.p.saver.Inspect(deathCharacterKey(g.b))
	if err != nil || s.KnownRevision != 1 {
		t.Fatal("unchanged player rewritten", s, err)
	}
	// Critical changes keep independent revisions and supersede the
	// previous checkpoint. A later manual flush must preserve the transfer.
	if _, err := g.e.EnqueueMove(ctx, g.x, sim.MoveIntent{InputSeq: 22, HeldDirs: sim.MoveDirLeft, RunFlag: 1}); err != nil {
		t.Fatal(err)
	}
	for range 24 {
		clk.ch <- time.Time{}
	}
	if err := g.p.Trade(ctx, g.terms(t)); err != nil {
		t.Fatal(err)
	}
	if err := g.p.SaveNow(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := g.p.store.LoadPlayerBootstrapRecovery(ctx, g.b)
	if err != nil || len(after.Contents) != 2 || len(after.Items) != 2 {
		t.Fatal(after, err)
	}
	var legs int
	if err = g.pool.QueryRow(ctx, "SELECT count(*) FROM ledger WHERE kind=9").Scan(&legs); err != nil || legs != 2 {
		t.Fatal(legs, err)
	}
}

func TestCheckpointConflictFencesOnlyOwner(t *testing.T) {
	g := liveTraders(t)
	ctx := t.Context()
	failed := make(chan sim.EntityID, 2)
	g.p.CheckpointFailed = func(id sim.EntityID, err error) { failed <- id }
	if _, err := g.pool.Exec(ctx, "UPDATE characters SET revision=revision+1,karma=317 WHERE id=$1", g.a); err != nil {
		t.Fatal(err)
	}
	err := g.p.SaveNow(ctx)
	if !errors.Is(err, store.ErrStaleRevision) || !errors.Is(err, sim.ErrSnapshotStale) {
		t.Fatal(err)
	}
	select {
	case id := <-failed:
		if id != g.x {
			t.Fatal(id)
		}
	default:
		t.Fatal("controller not notified")
	}
	if _, err := g.e.EnqueuePlayerView(ctx, g.x); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	if _, err := g.e.EnqueuePlayerView(ctx, g.y); err != nil {
		t.Fatal(err)
	}
	r, err := g.p.store.LoadPlayerBootstrapRecovery(ctx, g.a)
	if err != nil || r.Karma != 317 || r.ExpectedRevision != 1 {
		t.Fatal(r, err)
	}
	if s, err := g.p.saver.Inspect(deathCharacterKey(g.b)); err != nil || s.KnownRevision != 1 {
		t.Fatal(s, err)
	}
}

type checkpointClock struct {
	tick    chan time.Time
	stopped chan struct{}
}

func (c *checkpointClock) NewTicker(period time.Duration) sim.Ticker {
	if period != 17*time.Second {
		panic("wrong period")
	}
	return c
}
func (c *checkpointClock) C() <-chan time.Time { return c.tick }
func (c *checkpointClock) Stop()               { close(c.stopped) }

func TestPeriodicCheckpointRecoveryPG(t *testing.T) {
	g := openMarket(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	clk := &checkpointClock{make(chan time.Time), make(chan struct{})}
	failed := make(chan error, 2)
	done := make(chan error, 1)
	if _, err := g.pool.Exec(ctx, `ALTER TABLE characters ADD CONSTRAINT checkpoint_block CHECK(revision=0)`); err != nil {
		t.Fatal(err)
	}
	go func() { done <- g.p.RunCheckpoints(ctx, clk, 17*time.Second, func(err error) { failed <- err }) }()
	clk.tick <- time.Time{}
	select {
	case err := <-failed:
		if err == nil {
			t.Fatal("failure lost")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no failure report")
	}
	if s, err := g.p.saver.Inspect(deathCharacterKey(g.char)); err != nil || !s.Dirty || s.Blocked {
		t.Fatal(s, err)
	}
	if _, err := g.pool.Exec(ctx, "ALTER TABLE characters DROP CONSTRAINT checkpoint_block"); err != nil {
		t.Fatal(err)
	}
	clk.tick <- time.Time{}
	checkpointWait(t, "periodic retry", func() bool {
		s, err := g.p.saver.Inspect(deathCharacterKey(g.char))
		return err == nil && s.KnownRevision == 1 && !s.Dirty
	})
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case <-clk.stopped:
	default:
		t.Fatal("ticker still running")
	}
	g.release(t)
}
