package persist

import (
	"context"
	"errors"
	"runtime"
	"testing"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
	"github.com/jackc/pgx/v5/pgxpool"
)

type liveMarket struct {
	pool             *pgxpool.Pool
	p                *Players
	id               sim.EntityID
	char, bag, coins int64
}

func openMarket(t *testing.T) *liveMarket {
	t.Helper()
	pool, q := openPG(t)
	st, err := store.New(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	g := &liveMarket{pool: pool, char: pgAccountChar(t, q, "service", "Customer")}
	g.bag, g.coins = pgBootstrapState(t, ctx, pool, g.char)
	if _, err = pool.Exec(ctx, `UPDATE characters SET pos_x=0,pos_y=0,pos_z=0;
 UPDATE item_protos SET kind=8,base='{"Bulk":4}' WHERE id=1001;
 UPDATE item_protos SET kind=9,base='{"Hits":99}' WHERE id=1004;
 INSERT INTO mob_protos(id,key,level,difficulty,karma,atk,resists,spells,version) VALUES
 (1,'one',1,1,1,'{"Role":"banker","Bank":"mainland","Vault":"mainland"}','{}','[]',1),
 (2,'two',1,1,1,'{"Role":"banker","Bank":"island","Vault":"island"}','{}','[]',1),
 (3,'three',1,1,1,'{"Role":"vendor"}','{}','[]',1);
 INSERT INTO shop_listings(vendor_id,listing,item_proto,price,qty) VALUES(3,10,1004,100,3)`); err != nil {
		t.Fatal(err)
	}
	comm := sim.Commerce{Coins: 1002, Product: func(id int32) (sim.Product, bool) {
		p := sim.Product{Version: 1, Bulk: 1, Currency: id == 1002}
		switch id {
		case 1001:
			p.Bulk = 4
		case 1004:
			p.Hits = 99
		}
		return p, id >= 1001 && id <= 1004
	}}
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: captureTestClock{}, RNG: &captureTestRNG{}, Collision: captureTestCollision{}, RunGate: captureTestRunGate{}, Commerce: comm,
		DeathRuntime: sim.DeathRuntime{NowSeconds: func() int64 { return 100 }},
	})
	if err != nil {
		t.Fatal(err)
	}
	var npcs []sim.MobProfile
	for i, name := range []string{"mainland", "island", ""} {
		m := sim.MobProfile{ID: uint16(i + 1), Role: "banker", Bank: name, Vault: name, Version: 1, Level: 1, Difficulty: 1, Spawns: []sim.SpawnDisc{{Center: world.Vec3{X: float64(i + 1)}, Count: 1, Respawn: 1}}}
		if name == "" {
			m.Role = "vendor"
			m.Listings = []sim.ShopListing{{ID: 10, Item: 1004, Price: 100, Qty: 3}}
		}
		npcs = append(npcs, m)
	}
	if err = e.InstallPopulation(npcs); err != nil {
		t.Fatal(err)
	}
	g.p, err = NewPlayers(st, e, mustSaverForPersist(t), 8)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := g.p.LoadPlayerBootstrap(ctx, g.char)
	if err != nil {
		t.Fatal(err)
	}
	s, err := e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	g.id = s.ID
	run, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Run(run) }()
	t.Cleanup(func() { cancel(); <-done })
	for {
		_, err = e.EnqueuePlayerView(ctx, g.id)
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

func (g *liveMarket) release(t *testing.T) {
	t.Helper()
	if err := g.p.engine.EnqueueRemoveEntity(t.Context(), g.id); err != nil {
		t.Fatal(err)
	}
	if err := g.p.Release(t.Context(), g.char); err != nil || g.p.saver.TrackedCount() != 0 {
		t.Fatal(err, g.p.saver.TrackedCount())
	}
}

func TestMarketRecoveryPG(t *testing.T) {
	g := openMarket(t)
	ctx := t.Context()
	call := func(kind sim.ServiceKind, npc sim.EntityID, qty uint16, want int64) {
		t.Helper()
		balance, err := g.p.Bank(ctx, sim.ServiceRequest{Actor: g.id, NPC: npc, Kind: kind, Qty: qty})
		if err != nil || balance != want {
			t.Fatal(balance, err)
		}
	}
	call(sim.BankBalance, 1, 0, 0)
	call(sim.BankDeposit, 1, 500, 500)
	if _, err := g.p.saver.Inspect(deathItemKey(g.coins)); !errors.Is(err, sim.ErrAggregateNotTracked) {
		t.Fatal(err)
	}
	if n := g.p.saver.TrackedCount(); n != 3 {
		t.Fatal(n)
	}
	call(sim.BankBalance, 2, 0, 0)
	call(sim.BankWithdraw, 1, 500, 0)
	if n := g.p.saver.TrackedCount(); n != 4 {
		t.Fatal(n)
	}
	if err := g.p.Buy(ctx, g.id, 3, 10, 2); err != nil {
		t.Fatal(err)
	}
	if err := g.p.Buy(ctx, g.id, 3, 10, 4); !errors.Is(err, sim.ErrActionDenied) {
		t.Fatal(err)
	}
	call(sim.BankDeposit, 2, 100, 100)
	call(sim.BankBalance, 1, 0, 0)
	if n := g.p.saver.TrackedCount(); n != 5 {
		t.Fatal(n)
	}
	g.release(t)
	boot, err := g.p.LoadPlayerBootstrap(ctx, g.char)
	if err != nil || len(boot.Durable.Items) != 3 {
		t.Fatal(boot, err)
	}
	coins, product := boot.Durable.Items[1], boot.Durable.Items[2]
	if coins.ID == g.coins || coins.ProtoID != 1002 || coins.Qty != 200 || product.ProtoID != 1004 || product.Qty != 6 || product.Hits != 99 {
		t.Fatal(coins, product)
	}
	if s, err := g.p.saver.Inspect(deathItemKey(coins.ID)); err != nil || s.KnownRevision != 2 {
		t.Fatal(s, err)
	}
}

func TestMarketDenialAndRecoveryPG(t *testing.T) {
	g := openMarket(t)
	ctx := t.Context()
	r := sim.ServiceRequest{Actor: g.id, NPC: 1, Kind: sim.BankDeposit, Qty: 50}
	if _, err := g.pool.Exec(ctx, "INSERT INTO item_pk_protections(item_id,victim_character_id,expires_at) VALUES ($1,$2,to_timestamp(110))", g.coins, g.char); err != nil {
		t.Fatal(err)
	}
	if _, err := g.p.Bank(ctx, r); !errors.Is(err, sim.ErrActionDenied) {
		t.Fatal(err)
	}
	if _, err := g.pool.Exec(ctx, "DELETE FROM item_pk_protections; UPDATE item_instances SET revision=revision+1"); err != nil {
		t.Fatal(err)
	}
	failed := 0
	g.p.Failed = func(tok sim.ChangeToken, err error) {
		if tok.EntityID == g.id {
			failed++
		}
	}
	if _, err := g.p.Bank(ctx, r); !errors.Is(err, sim.ErrPlayerRecoveryRequired) || failed != 1 {
		t.Fatal(err, failed)
	}
	if _, err := g.p.engine.EnqueuePlayerView(ctx, g.id); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	g.release(t)
	if b, err := g.p.store.LoadBankBalance(ctx, g.char, "mainland"); err != nil || b.Balance != 0 || b.ExpectedRevision != 0 {
		t.Fatal(b, err)
	}
	boot, err := g.p.LoadPlayerBootstrap(ctx, g.char)
	if err != nil || boot.Durable.Items[1].Qty != 500 {
		t.Fatal(boot, err)
	}
}

func TestMarketConcurrentBankPG(t *testing.T) {
	g := openMarket(t)
	ctx := t.Context()
	r := sim.ServiceRequest{Actor: g.id, NPC: 1, Kind: sim.BankDeposit, Qty: 500}
	release, err := g.p.reserveService(g.id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.p.Bank(ctx, r); !errors.Is(err, sim.ErrPlayerBusy) {
		t.Fatal(err)
	}
	release()
	if _, err := g.p.Bank(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.Kind = sim.BankWithdraw
	results := make(chan error, 24)
	for range cap(results) {
		go func() { _, err := g.p.Bank(ctx, r); results <- err }()
	}
	n := 0
	for range cap(results) {
		err := <-results
		if err == nil {
			n++
		} else if !errors.Is(err, sim.ErrActionDenied) && !errors.Is(err, sim.ErrPlayerBusy) {
			t.Fatal(err)
		}
	}
	if n != 1 {
		t.Fatal(n)
	}
	g.release(t)
	var minted int
	if err := g.pool.QueryRow(ctx, "SELECT sum(qty) FROM ledger WHERE kind=11").Scan(&minted); err != nil || minted != 500 {
		t.Fatal(minted, err)
	}
}
