package persist

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestPlayerUseAndReloadPG(t *testing.T) {
	ctx := t.Context()
	pool, q := openPG(t)
	st, err := store.New(pool, newPGRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	cid := pgAccountChar(t, q, "consumption", "Hungry")
	apple, _ := pgBootstrapState(t, ctx, pool, cid)
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: captureTestClock{}, RNG: &captureTestRNG{}, Collision: captureTestCollision{}, RunGate: captureTestRunGate{}, Food: func(proto int32) (sim.Food, bool) { return sim.Food{Nutrition: 10, Filling: 24}, proto == 1001 }})
	if err != nil {
		t.Fatal(err)
	}
	saver := mustSaverForPersist(t)
	service, err := NewPlayers(st, e, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := service.LoadPlayerBootstrap(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if saver.TrackedCount() != 3 {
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
	if err != nil || reread.Vitals != applied.Status.Vitals || reread.Durable.Items[0].Qty != 2 {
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
