package persist

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

type tradeFixture struct {
	pool             *pgxpool.Pool
	p                *Players
	e                *sim.Engine
	a, b, bag, coins int64
	x, y             sim.EntityID
	events           chan sim.TradeEvent
}

func liveTraders(t *testing.T) *tradeFixture {
	t.Helper()
	return liveTradersWithClock(t, captureTestClock{})
}

func liveTradersWithClock(t *testing.T, clock sim.Clock) *tradeFixture {
	t.Helper()
	pool, q := openPG(t)
	st, err := store.New(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	g := &tradeFixture{pool: pool, events: make(chan sim.TradeEvent, 64)}
	g.a = pgAccountChar(t, q, "trade-a", "Tradea")
	g.b = pgAccountChar(t, q, "trade-b", "Tradeb")
	g.bag, _ = pgBootstrapState(t, ctx, pool, g.a)
	_, g.coins = pgBootstrapState(t, ctx, pool, g.b)
	if _, err = pool.Exec(ctx, `UPDATE item_locations SET slot='pack' WHERE kind=0;
 UPDATE characters SET pos_x=31000,pos_y=0,pos_z=0;
 UPDATE characters SET pos_x=33000 WHERE name='Tradeb'`); err != nil {
		t.Fatal(err)
	}
	g.e, err = sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: clock, RNG: &captureTestRNG{}, Collision: captureTestCollision{}, RunGate: captureTestRunGate{},
		DeathRuntime: sim.DeathRuntime{NowSeconds: func() int64 { return 100 }},
		TradeEvents:  func(ev sim.TradeEvent) { g.events <- ev },
	})
	if err != nil {
		t.Fatal(err)
	}
	g.p, err = NewPlayers(st, g.e, mustSaverForPersist(t), 8)
	if err != nil {
		t.Fatal(err)
	}
	load := func(id int64) sim.EntityID {
		b, err := g.p.LoadPlayerBootstrap(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		s, err := g.e.AddPlayerEntityWithRecovery(b)
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	g.x, g.y = load(g.a), load(g.b)
	run, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- g.e.Run(run) }()
	t.Cleanup(func() { cancel(); <-done })
	for {
		_, err = g.e.EnqueuePlayerView(ctx, g.x)
		if !errors.Is(err, sim.ErrEngineNotRunning) {
			break
		}
		runtime.Gosched()
	}
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func (g *tradeFixture) terms(t *testing.T) sim.TradeRequest {
	t.Helper()
	var rev uint64
	for _, req := range []sim.TradeRequest{
		{Action: sim.OpenTrade, Actor: g.x, Target: g.y, Items: []int64{g.bag}},
		{Action: sim.CounterTrade, Actor: g.y, Items: []int64{g.coins}},
		{Action: sim.AcceptTrade, Actor: g.x},
	} {
		req.Revision = rev
		if err := g.p.Trade(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		select {
		case ev := <-g.events:
			rev = ev.Revision
		case <-time.After(time.Second):
			t.Fatal("missing update")
		}
	}
	return sim.TradeRequest{Action: sim.AcceptTrade, Actor: g.y, Revision: rev}
}

func TestTradeLiveCrossCellPG(t *testing.T) {
	g := liveTraders(t)
	ctx := t.Context()
	req := g.terms(t)
	// No accepted command may start without guaranteed persistence capacity.
	for range cap(g.p.permits) {
		g.p.permits <- struct{}{}
	}
	if err := g.p.Trade(ctx, req); !errors.Is(err, sim.ErrPlayerBusy) {
		t.Fatal(err)
	}
	for range cap(g.p.permits) {
		<-g.p.permits
	}
	results := make(chan error, 20)
	for range cap(results) {
		go func() { results <- g.p.Trade(ctx, req) }()
	}
	ok := 0
	for range cap(results) {
		if err := <-results; err == nil {
			ok++
		} else if !errors.Is(err, sim.ErrPlayerBusy) && !errors.Is(err, sim.ErrActionDenied) {
			t.Fatal(err)
		}
	}
	if ok != 1 || len(g.events) != 1 || (<-g.events).Stage != sim.TradeCompleted {
		t.Fatal(ok, len(g.events))
	}
	var count int
	if err := g.pool.QueryRow(ctx, `SELECT count(*) FROM ledger WHERE kind=9`).Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	for _, pid := range []sim.EntityID{g.x, g.y} {
		if err := g.e.EnqueueRemoveEntity(ctx, pid); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.p.Release(ctx, g.a); err != nil || g.p.saver.TrackedCount() != 5 {
		t.Fatal(err, g.p.saver.TrackedCount())
	}
	if err := g.p.Release(ctx, g.b); err != nil || g.p.saver.TrackedCount() != 0 {
		t.Fatal(err, g.p.saver.TrackedCount())
	}
	a, err := g.p.LoadPlayerBootstrap(ctx, g.a)
	if err != nil || len(a.Contents) != 0 || len(a.Durable.Items) != 2 || a.Durable.Items[1].ID != g.coins {
		t.Fatal(a, err)
	}
	b, err := g.p.LoadPlayerBootstrap(ctx, g.b)
	if err != nil || len(b.Contents) != 2 || len(b.Durable.Items) != 2 || b.Durable.Items[0].ID != g.bag {
		t.Fatal(b, err)
	}
}

func TestTradeProtectedChildAndStaleChildPG(t *testing.T) {
	g := liveTraders(t)
	ctx := t.Context()
	req := g.terms(t)
	if _, err := g.pool.Exec(ctx, `INSERT INTO item_pk_protections(item_id,victim_character_id,expires_at)
 SELECT item_id,$1,to_timestamp(110) FROM item_locations WHERE container_item_id=$2`, g.a, g.bag); err != nil {
		t.Fatal(err)
	}
	if err := g.p.Trade(ctx, req); !errors.Is(err, sim.ErrActionDenied) || len(g.events) != 1 || (<-g.events).Stage != sim.TradeCanceled {
		t.Fatal("known rejection", err)
	}
	if _, err := g.pool.Exec(ctx, "DELETE FROM item_pk_protections"); err != nil {
		t.Fatal(err)
	}
	req = g.terms(t)
	if _, err := g.pool.Exec(ctx, `UPDATE item_instances SET revision=revision+1 WHERE id IN (SELECT item_id FROM item_locations WHERE container_item_id=$1)`, g.bag); err != nil {
		t.Fatal(err)
	}
	failed := 0
	g.p.TransferFailed = func(tr sim.Transfer, err error) { failed++ }
	if err := g.p.Trade(ctx, req); !errors.Is(err, sim.ErrPlayerRecoveryRequired) || len(g.events) != 0 || failed != 1 {
		t.Fatal("stale", err)
	}
	for _, pid := range []sim.EntityID{g.x, g.y} {
		if _, err := g.e.EnqueuePlayerView(ctx, pid); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
			t.Fatal(pid, err)
		}
	}
}
