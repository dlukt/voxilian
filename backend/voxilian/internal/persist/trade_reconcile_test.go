package persist

import (
	"errors"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dlukt/voxilian/internal/sim"
)

type tradeLot struct {
	owner, parent int64
	proto, qty    int32
}

func (g *tradeFixture) ownership(t *testing.T, live bool) map[int64]tradeLot {
	t.Helper()
	result := map[int64]tradeLot{}
	for _, player := range []struct {
		id     int64
		entity sim.EntityID
	}{{g.a, g.x}, {g.b, g.y}} {
		add := func(id, parent int64, proto, qty int32) {
			if _, exists := result[id]; exists {
				t.Fatal("duplicate ownership", id)
			}
			result[id] = tradeLot{player.id, parent, proto, qty}
		}
		if live {
			v, err := g.e.EnqueuePlayerView(t.Context(), player.entity)
			if err != nil {
				t.Fatal(err)
			}
			for _, i := range v.Durable.Items {
				add(i.ID, 0, i.ProtoID, i.Qty)
			}
			for _, c := range v.Contents {
				add(c.Item.ID, c.ParentID, c.Item.ProtoID, c.Item.Qty)
			}
		} else {
			snap, err := g.p.store.LoadPlayerBootstrapRecovery(t.Context(), player.id)
			if err != nil {
				t.Fatal(err)
			}
			for _, i := range snap.Items {
				add(i.ID, 0, i.ProtoID, i.Qty)
			}
			for _, c := range snap.Contents {
				add(c.Item.ID, c.ParentID, c.Item.ProtoID, c.Item.Qty)
			}
		}
	}
	return result
}

func passLot(t *testing.T, lots map[int64]tradeLot, id, from, to int64) {
	t.Helper()
	it, ok := lots[id]
	if !ok || it.owner != from || from == to {
		t.Fatal("invalid transition", id, from, to, it)
	}
	it.owner = to
	lots[id] = it
	for child, c := range lots {
		if c.parent == id {
			passLot(t, lots, child, from, to)
		}
	}
}

// Replay just the principal item movements. Neither descendants nor
// aggregate revisions have independent trade ledger entries.
func (g *tradeFixture) reconcileLedger(t *testing.T, initial, want map[int64]tradeLot, expectedRows int) {
	t.Helper()
	replay := maps.Clone(initial)
	rows, err := g.pool.Query(t.Context(), `SELECT actor_character_id,cpty_character_id,item_id,qty
 FROM ledger WHERE kind=9 ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var from, to, id int64
		var qty int32
		if err := rows.Scan(&from, &to, &id, &qty); err != nil {
			t.Fatal(err)
		}
		if replay[id].parent != 0 || replay[id].qty != qty || qty < 1 {
			t.Fatal(id, qty)
		}
		passLot(t, replay, id, from, to)
		n++
	}
	if rows.Err() != nil || n != expectedRows || !maps.Equal(replay, want) {
		t.Fatal(n, expectedRows, replay, want, rows.Err())
	}
	if got := g.ownership(t, false); !maps.Equal(got, replay) {
		t.Fatal("database", got, replay)
	}
}

func TestRandomTradeLedgerPG(t *testing.T) {
	g := liveTraders(t)
	ctx := t.Context()
	rng := rand.New(rand.NewPCG(1234, 5678))
	initial := g.ownership(t, false)
	want := maps.Clone(initial)
	entities := []sim.EntityID{g.x, g.y}
	owners := []int64{g.a, g.b}
	committed, ledgerRows := 0, 0
	update := func(r sim.TradeRequest) sim.TradeEvent {
		t.Helper()
		if err := g.p.Trade(ctx, r); err != nil {
			t.Fatal(r, err)
		}
		if len(g.events) != 1 {
			t.Fatal("missing or duplicate event")
		}
		return <-g.events
	}
	for round := range 96 {
		var sides [2][]int64
		for _, id := range slices.Sorted(maps.Keys(want)) {
			if want[id].parent == 0 && rng.IntN(2) == 0 {
				i := slices.Index(owners, want[id].owner)
				sides[i] = append(sides[i], id)
			}
		}
		if len(sides[0])+len(sides[1]) == 0 {
			i := slices.Index(owners, want[g.coins].owner)
			sides[i] = []int64{g.coins}
		}
		first := rng.IntN(2)
		open := update(sim.TradeRequest{Action: sim.OpenTrade, Actor: entities[first], Target: entities[1-first], Items: sides[first]})
		last := update(sim.TradeRequest{Action: sim.CounterTrade, Actor: entities[1-first], Items: sides[1-first], Revision: open.Revision})
		if err := g.p.Trade(ctx, sim.TradeRequest{Action: sim.AcceptTrade, Actor: g.x, Revision: open.Revision}); !errors.Is(err, sim.ErrActionDenied) {
			t.Fatal("stale confirmation", err)
		}
		i := rng.IntN(2)
		update(sim.TradeRequest{Action: sim.AcceptTrade, Actor: entities[i], Revision: last.Revision})
		accept := sim.TradeRequest{Action: sim.AcceptTrade, Actor: entities[1-i], Revision: last.Revision}
		cancel := sim.TradeRequest{Action: sim.CancelTrade, Actor: entities[i]}
		var terminal sim.TradeEvent
		switch rng.IntN(4) {
		case 0:
			terminal = update(cancel)
			if err := g.p.Trade(ctx, accept); !errors.Is(err, sim.ErrActionDenied) {
				t.Fatal("late acceptance", err)
			}
		case 1:
			result := make(chan error, 2)
			go func() { result <- g.p.Trade(ctx, accept) }()
			go func() { result <- g.p.Trade(ctx, cancel) }()
			x, y := <-result, <-result
			if x != nil {
				x, y = y, x
			}
			if x != nil || !errors.Is(y, sim.ErrActionDenied) || len(g.events) != 1 {
				t.Fatal(x, y, len(g.events))
			}
			terminal = <-g.events
		default:
			terminal = update(accept)
		}
		switch terminal.Stage {
		case sim.TradeCompleted:
			committed++
			for i, side := range sides {
				for _, id := range side {
					passLot(t, want, id, owners[i], owners[1-i])
					ledgerRows++
				}
			}
		case sim.TradeCanceled:
		default:
			t.Fatal("non-terminal", terminal)
		}
		if got := g.ownership(t, true); !maps.Equal(got, want) {
			t.Fatal(round, got, want)
		}
		if round%16 == 15 {
			g.reconcileLedger(t, initial, want, ledgerRows)
		}
	}
	if committed < 30 || ledgerRows < 60 {
		t.Fatal("insufficient coverage", committed, ledgerRows)
	}
	for _, pid := range entities {
		if err := g.e.EnqueueRemoveEntity(ctx, pid); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range owners {
		if err := g.p.Release(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if g.p.saver.TrackedCount() != 0 {
		t.Fatal("registrations retained")
	}
	g.reconcileLedger(t, initial, want, ledgerRows)
	t.Logf("%d completed trades, %d ledger entries, %d carried items", committed, ledgerRows, len(want))
}
