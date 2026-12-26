package persist

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

type observedWrite struct {
	op string
	ok bool
}

func TestPlayerWriteResultsPG(t *testing.T) {
	g := liveTraders(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	events := make(chan observedWrite, 10)
	g.p.Observe = func(op string, ok bool) { events <- observedWrite{op, ok} }
	terms := g.terms(t)
	if len(events) != 0 {
		t.Fatal("uncommitted offers counted")
	}
	if err := g.p.Trade(ctx, terms); err != nil {
		t.Fatal(err)
	}
	if err := g.p.SaveNow(ctx); err != nil {
		t.Fatal(err)
	}
	clk := &checkpointClock{make(chan time.Time, 1), make(chan struct{})}
	periodic, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- g.p.RunCheckpoints(periodic, clk, 17*time.Second, nil) }()
	clk.tick <- time.Time{}
	checkpointWait(t, "checkpoint outcome", func() bool { return len(events) >= 3 })
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := g.p.RetirePlayer(ctx, g.a, g.x); err != nil {
		t.Fatal(err)
	}
	if err := g.p.Release(ctx, g.a); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"trade", "save_now", "checkpoint", "retirement", "release"} {
		select {
		case got := <-events:
			if got != (observedWrite{op, true}) {
				t.Fatal(op, got)
			}
		default:
			t.Fatal("missing", op)
		}
	}
	if len(events) != 0 {
		t.Fatal("duplicate outcome")
	}
}

func TestPlayerUseAndReloadPG(t *testing.T) {
	ctx := t.Context()
	pool, q := openPG(t)
	st, err := store.New(pool, newPGRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	cid := pgAccountChar(t, q, "consumption", "Hungry")
	apple, bag := pgBootstrapState(t, ctx, pool, cid)
	// The food stack is consumable. Keep the fixture gem inside the other root.
	if _, err := pool.Exec(ctx, "UPDATE item_locations SET container_item_id=$1 WHERE kind=4 AND container_item_id=$2", bag, apple); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE characters SET might=11,intellect=12,stamina=13,agility=14,mysticism=15,aim=16 WHERE id=$1", cid); err != nil {
		t.Fatal(err)
	}
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: captureTestClock{}, RNG: &captureTestRNG{}, Collision: captureTestCollision{}, RunGate: captureTestRunGate{}, Food: func(proto int32) (sim.Food, bool) { return sim.Food{Nutrition: 10, Filling: 24}, proto == 1001 }})
	if err != nil {
		t.Fatal(err)
	}
	saver := mustSaverForPersist(t)
	service, err := NewPlayers(st, e, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	var results []observedWrite
	var failures []sim.ChangeToken
	service.Observe = func(op string, ok bool) { results = append(results, observedWrite{op, ok}) }
	service.Failed = func(tok sim.ChangeToken, cause error) {
		if !errors.Is(cause, sim.ErrPlayerRecoveryRequired) {
			t.Error("wrong reason", cause)
		}
		failures = append(failures, tok)
	}
	boot, err := service.LoadPlayerBootstrap(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if boot.Combat != (sim.CombatAttributes{Might: 11, Intellect: 12, Agility: 14, Aim: 16}) || boot.RuntimeInputs.EffectiveStamina != 13 || boot.RuntimeInputs.EffectiveMysticism != 15 {
		t.Fatalf("recovered attributes: %+v %+v", boot.Combat, boot.RuntimeInputs)
	}
	if len(boot.Contents) != 1 || boot.Contents[0].RootID != bag || boot.Contents[0].Item.ProtoID != 1003 {
		t.Fatal(boot.Contents)
	}
	if saver.TrackedCount() != 4 {
		t.Fatalf("registered %d roots", saver.TrackedCount())
	}
	snap, err := e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	run, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- e.Run(run) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(time.Second)
	for {
		_, err = e.EnqueuePlayerView(ctx, snap.ID)
		if !errors.Is(err, sim.ErrEngineNotRunning) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("engine not running")
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := service.UseItem(ctx, snap.ID, apple, true); err != nil {
		t.Fatal(err)
	}
	applied, err := e.EnqueuePlayerView(ctx, snap.ID)
	if err != nil || applied.Status.Vitals.Vigor != 110 || applied.Status.Vitals.Stomach != 25 || applied.Durable.Items[0].Qty != 2 {
		t.Fatalf("live: %+v %v", applied, err)
	}
	if err := e.EnqueueRemoveEntity(ctx, snap.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.Release(ctx, cid); err != nil {
		t.Fatal(err)
	}
	if saver.TrackedCount() != 0 {
		t.Fatal("leaked tracked roots")
	}
	reread, err := service.LoadPlayerBootstrap(ctx, cid)
	if err != nil || len(reread.Contents) != 1 || reread.Contents[0].Item.ID != boot.Contents[0].Item.ID || reread.Vitals != applied.Status.Vitals || reread.Durable.Items[0].Qty != 2 {
		t.Fatalf("reconnect: %+v %v", reread, err)
	}
	snap, err = e.EnqueueAddPlayerEntityWithRecovery(ctx, reread)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.UseItem(ctx, snap.ID, apple, false); err != nil {
		t.Fatal(err)
	}
	// Advance the durable root without a notification. A competing write
	// must fence the owner rather than expose the uncommitted after-image.
	if _, err := pool.Exec(ctx, "UPDATE item_instances SET revision=revision+1 WHERE id=$1", apple); err != nil {
		t.Fatal(err)
	}
	if err := service.UseItem(ctx, snap.ID, apple, true); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
		t.Fatalf("stale error: %v", err)
	}
	if _, err = e.EnqueuePlayerView(ctx, snap.ID); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
		t.Fatalf("unfenced player: %v", err)
	}
	if len(failures) != 1 || failures[0].EntityID != snap.ID || failures[0].Epoch == 0 ||
		!slices.Equal(results, []observedWrite{{"change", true}, {"release", true}, {"change", true}, {"change", false}}) {
		t.Fatal("wrong write outcomes", failures, results)
	}
	if err := e.EnqueueRemoveEntity(ctx, snap.ID); err != nil {
		t.Fatal(err)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if err := service.Release(cancelled, cid); err == nil {
		t.Fatal("release without recovering blocked revisions")
	}
	// A fresh admission must complete interrupted cleanup before tracking
	// the new roots. Already retired keys cannot block recovery.
	reread, err = service.LoadPlayerBootstrap(ctx, cid)
	if err != nil || reread.Vitals.Stomach != 49 || reread.Vitals.Vigor != 120 || reread.Durable.Items[0].Qty != 1 {
		t.Fatalf("rollback: %+v %v", reread, err)
	}
}
