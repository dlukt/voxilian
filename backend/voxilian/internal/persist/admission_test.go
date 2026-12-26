package persist

import (
	"errors"
	"github.com/dlukt/voxilian/internal/sim"
	"testing"
)

func TestTradeReadinessGatePG(t *testing.T) {
	g := liveTraders(t)
	ctx := t.Context()
	up := true
	g.p.Ready = func() bool { return up }
	req := g.terms(t)
	up = false
	if err := g.p.Trade(ctx, req); !errors.Is(err, sim.ErrPersistenceUnavailable) {
		t.Fatal(err)
	}
	if len(g.events) != 0 || len(g.p.permits) != 0 {
		t.Fatal("admitted")
	}
	if _, err := g.e.EnqueuePlayerView(ctx, g.x); err != nil {
		t.Fatal(err)
	}
	if err := g.p.Trade(ctx, sim.TradeRequest{Action: sim.CancelTrade, Actor: g.x}); err != nil {
		t.Fatal(err)
	}
	if len(g.events) != 1 || (<-g.events).Stage != sim.TradeCanceled {
		t.Fatal("cannot withdraw offer")
	}
	if err := g.p.Trade(ctx, sim.TradeRequest{Action: sim.OpenTrade, Actor: g.x, Target: g.y}); !errors.Is(err, sim.ErrPersistenceUnavailable) {
		t.Fatal(err)
	}
	if _, err := g.p.LoadPlayerBootstrap(ctx, g.a); !errors.Is(err, sim.ErrPersistenceUnavailable) {
		t.Fatal(err)
	}
	up = true
	if err := g.p.Trade(ctx, req); !errors.Is(err, sim.ErrActionDenied) {
		t.Fatal(err)
	}
	if err := g.p.Trade(ctx, g.terms(t)); err != nil {
		t.Fatal(err)
	}
}

func TestMarketReadinessGatePG(t *testing.T) {
	g := openMarket(t)
	g.p.Ready = func() bool { return false }
	ctx := t.Context()
	r := sim.ServiceRequest{Actor: g.id, NPC: 1, Kind: sim.BankDeposit, Qty: 25}
	_, bank := g.p.Bank(ctx, r)
	r.Kind, r.Qty, r.Item = sim.VaultStore, 0, g.bag
	_, vault := g.p.Vault(ctx, r, sim.VaultClaim{})
	for _, err := range []error{
		bank, vault, g.p.Buy(ctx, g.id, 3, 10, 1), g.p.UseItem(ctx, g.id, g.bag, false), g.p.Cast(ctx, g.id, 0, 1),
		g.p.MoveItem(ctx, sim.ItemAction{Kind: sim.DropItem, Actor: g.id, Item: g.bag}),
	} {
		if !errors.Is(err, sim.ErrPersistenceUnavailable) {
			t.Fatal(err)
		}
	}
	if g.p.SubmitGain(sim.PlayerChange{}) || len(g.p.permits) != 0 {
		t.Fatal("unready admission")
	}
	if _, err := g.p.engine.EnqueuePlayerView(ctx, g.id); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := g.pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM ledger)+(SELECT count(*) FROM banks)").Scan(&rows); err != nil || rows != 0 {
		t.Fatal(rows, err)
	}
	g.release(t)
}
