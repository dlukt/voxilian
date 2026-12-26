package persist

import (
	"context"
	"errors"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"runtime"
	"testing"
	"time"
)

func TestItemTransferLifecyclePG(t *testing.T) {
	pool, q := openPG(t)
	st, err := store.New(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a, b := pgAccountChar(t, q, "bag-a", "Bagger"), pgAccountChar(t, q, "bag-b", "Receiver")
	bag, coins := pgBootstrapState(t, ctx, pool, a)
	pgBootstrapState(t, ctx, pool, b)
	if _, err := pool.Exec(ctx, `UPDATE item_protos SET kind=8 WHERE id=1001;
 UPDATE item_locations SET slot='pack' WHERE kind=0;
 UPDATE characters SET pos_x=31000, pos_z=0, pos_y=0;
 UPDATE characters SET pos_x=33000 WHERE name='Receiver'`); err != nil {
		t.Fatal(err)
	}
	events := make(chan sim.WorldEvent, 8)
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: captureTestClock{}, RNG: &captureTestRNG{}, Collision: liveDeathCollision{}, RunGate: captureTestRunGate{}, Container: func(id int32) bool { return id == 1001 }, DeathRuntime: sim.DeathRuntime{NowSeconds: func() int64 { return 100 }}, WorldEvents: func(ev sim.WorldEvent) { events <- ev }})
	if err != nil {
		t.Fatal(err)
	}
	saver := mustSaverForPersist(t)
	p, err := NewPlayers(st, e, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	load := func(id int64) sim.EntityID {
		boot, err := p.LoadPlayerBootstrap(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		s, err := e.AddPlayerEntityWithRecovery(boot)
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	x, y := load(a), load(b)
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() { cancel(); <-done }()
	for {
		_, err = e.EnqueuePlayerView(ctx, x)
		if !errors.Is(err, sim.ErrEngineNotRunning) {
			break
		}
		runtime.Gosched()
	}
	if err = e.EnqueueSetGifts(ctx, y, true); err != nil {
		t.Fatal(err)
	}
	act := func(r sim.ItemAction) {
		t.Helper()
		if err := p.MoveItem(ctx, r); err != nil {
			t.Fatalf("%+v: %v", r, err)
		}
	}
	act(sim.ItemAction{Kind: sim.GiveItem, Actor: x, Target: y, Item: coins, Qty: 7})
	if saver.TrackedCount() != 9 {
		t.Fatal("split registration", saver.TrackedCount())
	}
	act(sim.ItemAction{Kind: sim.PutItem, Actor: x, Item: coins, Container: bag})
	act(sim.ItemAction{Kind: sim.DropItem, Actor: x, Item: bag})
	ev := <-events
	if ev.Kind != sim.KindGroundItem || ev.Position.X != 31 || ev.Removed {
		t.Fatal(ev)
	}
	claim := sim.ItemAction{Kind: sim.PickupItem, Actor: y, Ground: ev.Entity}
	claims := make(chan error, 2)
	for range 2 {
		go func() { claims <- p.MoveItem(ctx, claim) }()
	}
	first, second := <-claims, <-claims
	if (first == nil) == (second == nil) {
		t.Fatal(first, second)
	}
	if gone := <-events; !gone.Removed || gone.Entity != ev.Entity {
		t.Fatal(gone)
	}
	act(sim.ItemAction{Kind: sim.UnpackItem, Actor: y, Item: coins, Container: bag})
	if err = e.EnqueueRemoveEntity(ctx, x); err != nil {
		t.Fatal(err)
	}
	if err = p.Release(ctx, a); err != nil || saver.TrackedCount() != 8 {
		t.Fatal(err, saver.TrackedCount())
	}
	recovered, err := st.LoadPlayerBootstrapRecovery(ctx, b)
	if err != nil || len(recovered.Items) != 5 || len(recovered.Contents) != 2 {
		t.Fatal(recovered, err)
	}
	var sum int32
	for _, i := range recovered.Items {
		if i.ProtoID == 1002 {
			sum += i.Qty
		}
	}
	if sum != 1000 {
		t.Fatal("stack conservation", sum)
	}
	if _, err := pool.Exec(ctx, "UPDATE item_instances SET revision=revision+1 WHERE id=$1", coins); err != nil {
		t.Fatal(err)
	}
	if err := p.MoveItem(ctx, sim.ItemAction{Kind: sim.DropItem, Actor: y, Item: coins}); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	if len(events) > 0 {
		t.Fatal("stale placement published")
	}
	if err = e.EnqueueRemoveEntity(ctx, y); err != nil {
		t.Fatal(err)
	}
	if err = p.Release(ctx, b); err != nil || saver.TrackedCount() != 0 {
		t.Fatal(err, saver.TrackedCount())
	}
}

func TestMultiDropReceiptsPG(t *testing.T) {
	pool, q := openPG(t)
	st, err := store.New(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	owner := pgAccountChar(t, q, "multi-drop", "Scarlet")
	bag, other := pgBootstrapState(t, ctx, pool, owner)
	if _, err = pool.Exec(ctx, "UPDATE item_instances SET revision=7 WHERE id=$1", other); err != nil {
		t.Fatal(err)
	}
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: captureTestClock{}, RNG: &captureTestRNG{}, Collision: liveDeathCollision{}, RunGate: captureTestRunGate{}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPlayers(st, e, mustSaverForPersist(t), 2)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := p.LoadPlayerBootstrap(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.PlayerView(snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	tr := sim.Transfer{ID: 124, At: 100}
	for _, it := range v.Durable.Items {
		tr.Moves = append(tr.Moves, sim.ItemMove{Kind: sim.DropItem, Qty: it.Qty, Item: it, From: sim.ItemPlace{Owner: sim.CharacterID(owner), Slot: it.Slot}, To: sim.ItemPlace{Position: snap.Position}})
	}
	v.Durable.Items, v.Contents = nil, nil
	tr.Players = []sim.PlayerView{v}
	receipt, err := p.writeTransfer(ctx, tr)
	if err != nil || len(receipt.GroundRevisions) != 2 || receipt.GroundRevisions[bag] != 1 || receipt.GroundRevisions[other] != 8 {
		t.Fatal(receipt, err)
	}
	ground, err := st.LoadGround(ctx, nil, time.Now())
	if err != nil || len(ground.Items) != 2 {
		t.Fatal(ground, err)
	}
	for _, item := range ground.Items {
		if receipt.GroundRevisions[item.ID] != item.Revision {
			t.Fatal(item)
		}
	}
}
