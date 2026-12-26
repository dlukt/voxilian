package sim

import (
	"errors"
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func tradePair(t *testing.T) (*Engine, EntityID, EntityID, *[]TradeEvent) {
	t.Helper()
	e, a, b := inventoryFixture(t)
	if err := e.SetGifts(b, true); err != nil {
		t.Fatal(err)
	}
	tr, err := e.BeginItemAction(ItemAction{Kind: GiveItem, Actor: a, Target: b, Item: 99, Qty: 50})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if err = e.SetGifts(b, false); err != nil {
		t.Fatal(err)
	}
	var events []TradeEvent
	e.tradeEvents = func(ev TradeEvent) { events = append(events, ev) }
	return e, a, b, &events
}

func tradeUpdate(t *testing.T, e *Engine, r TradeRequest) {
	t.Helper()
	if tr, err := e.ApplyTrade(r); err != nil || tr.ID != 0 {
		t.Fatal(r, tr, err)
	}
}

func TestTradeRejectInvalidAndStale(t *testing.T) {
	e, a, b, events := tradePair(t)
	third := fighter(t, e, 9, world.Vec3{X: 31.5}, 20, PlayerDurableState{})
	test := func(r TradeRequest) {
		t.Helper()
		n := len(*events)
		if tr, err := e.ApplyTrade(r); err == nil || tr.ID != 0 || len(*events) != n {
			t.Fatal(r, tr, err, *events)
		}
	}
	for _, ids := range [][]int64{{0}, {99}, {8, 8}, {8, 6}, {6}, {-1}, make([]int64, 33)} {
		test(TradeRequest{Action: OpenTrade, Actor: a, Target: b, Items: ids})
	}
	test(TradeRequest{Action: OpenTrade, Actor: a, Target: a})
	test(TradeRequest{Action: AcceptTrade, Actor: a})
	open := TradeRequest{Action: OpenTrade, Actor: a, Target: b, Items: []int64{8, 1}}
	tradeUpdate(t, e, open)
	test(open)
	test(TradeRequest{Action: OpenTrade, Actor: third, Target: b})
	test(TradeRequest{Action: AcceptTrade, Actor: b})
	first := (*events)[0]
	if first.Revision == 0 || first.Stage != TradeUpdated || len(first.Sides[0].Contents) != 2 || len(first.Sides[0].Items) != 2 || first.Sides[1].Player != b {
		t.Fatal(first)
	}
	test(TradeRequest{Action: CounterTrade, Actor: b, Revision: first.Revision, Items: []int64{8}})
	tradeUpdate(t, e, TradeRequest{Action: AcceptTrade, Actor: a, Revision: first.Revision})
	test(TradeRequest{Action: AcceptTrade, Actor: a, Revision: first.Revision})
	if ev := (*events)[1]; ev.Accepted != [2]bool{true, false} || ev.Revision != first.Revision {
		t.Fatal(ev)
	}
	// Caller and observer slices cannot change the approved item or tree.
	first.Sides[0].Items[0].Qty = 999
	first.Sides[0].Contents[0].Item.Enchants[0] = '!'
	open.Items[0] = 42
	tradeUpdate(t, e, TradeRequest{Action: CounterTrade, Actor: b, Revision: first.Revision, Items: []int64{99}})
	second := (*events)[2]
	if second.Revision == first.Revision || second.Accepted != [2]bool{} || second.Sides[0].Items[0].ID != 8 || second.Sides[0].Items[0].Qty != 1 || second.Sides[0].Contents[0].Item.Enchants[0] == '!' {
		t.Fatal(second)
	}
	test(TradeRequest{Action: AcceptTrade, Actor: b, Revision: first.Revision})
	test(TradeRequest{Action: CounterTrade, Actor: b, Revision: first.Revision})
	tradeUpdate(t, e, TradeRequest{Action: CancelTrade, Actor: a})
	if ev := (*events)[3]; ev.Stage != TradeCanceled {
		t.Fatal(ev)
	}
	test(TradeRequest{Action: AcceptTrade, Actor: a, Revision: second.Revision})
	tradeUpdate(t, e, TradeRequest{Action: OpenTrade, Actor: b, Target: a})
	test(TradeRequest{Action: AcceptTrade, Actor: b, Revision: (*events)[4].Revision})
}

func TestTradeCommitsOnceAfterBothConfirm(t *testing.T) {
	for _, outcome := range []ChangeOutcome{ChangeCommitted, ChangeAborted, ChangeUncertain} {
		e, a, b, events := tradePair(t)
		var order []TradeStage
		e.refresh = func(PlayerView) { order = append(order, 0) }
		e.tradeEvents = func(ev TradeEvent) {
			*events = append(*events, ev)
			if ev.Stage != TradeUpdated {
				order = append(order, ev.Stage)
			}
		}
		tradeUpdate(t, e, TradeRequest{Action: OpenTrade, Actor: a, Target: b, Items: []int64{8, 1}})
		tradeUpdate(t, e, TradeRequest{Action: CounterTrade, Actor: b, Revision: (*events)[0].Revision, Items: []int64{99}})
		rev := (*events)[1].Revision
		tradeUpdate(t, e, TradeRequest{Action: AcceptTrade, Actor: b, Revision: rev})
		last := TradeRequest{Action: AcceptTrade, Actor: a, Revision: rev}
		tr, err := e.ApplyTrade(last)
		if err != nil || tr.ID == 0 || len(tr.Moves) != 3 || tr.Moves[2].Qty != 50 || tr.Moves[0].Kind != TradeItem || len(tr.Players[1].Contents) != 2 {
			t.Fatal(tr, err)
		}
		for _, pid := range []EntityID{a, b} {
			if err := e.RemoveEntity(pid); !errors.Is(err, ErrPlayerBusy) {
				t.Fatal(err)
			}
			for _, action := range []TradeAction{AcceptTrade, CancelTrade, CounterTrade, OpenTrade} {
				if _, err := e.ApplyTrade(TradeRequest{Action: action, Actor: pid, Target: b, Revision: rev}); err == nil {
					t.Fatal(action)
				}
			}
		}
		if len(order) != 0 {
			t.Fatal("premature terminal", order)
		}
		tr.Players[0].Durable.Items = nil
		receipt := TransferReceipt{ID: tr.ID}
		err = e.FinishTransfer(receipt, outcome)
		if outcome == ChangeUncertain {
			if !errors.Is(err, ErrPlayerRecoveryRequired) || len(order) != 0 {
				t.Fatal(err, order)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.ApplyTrade(last); err == nil {
			t.Fatal("replayed accept")
		}
		if err = e.FinishTransfer(receipt, outcome); !errors.Is(err, ErrStaleChange) {
			t.Fatal(err)
		}
		x, _ := e.PlayerView(a)
		y, _ := e.PlayerView(b)
		if outcome == ChangeCommitted {
			if len(order) != 3 || order[2] != TradeCompleted || x.direct(99) == nil || y.direct(99) != nil || y.direct(1).Slot != "pack" || len(y.Contents) != 2 || len(x.Contents) != 1 {
				t.Fatal(order, x, y)
			}
		} else if len(order) != 1 || order[0] != TradeCanceled || x.direct(1).Slot != "hand" || y.direct(99) == nil {
			t.Fatal(order, x, y)
		}
	}
}

func TestTradeCancellationBoundaries(t *testing.T) {
	for _, reason := range []string{"range", "leave", "death", "timeout", "container", "debit"} {
		t.Run(reason, func(t *testing.T) {
			e, a, b, events := tradePair(t)
			e.tick.Store(math.MaxUint32 - 10)
			tradeUpdate(t, e, TradeRequest{Action: OpenTrade, Actor: a, Target: b, Items: []int64{8}})
			rev := (*events)[0].Revision
			tradeUpdate(t, e, TradeRequest{Action: CounterTrade, Actor: b, Revision: rev, Items: []int64{99}})
			switch reason {
			case "range":
				if err := e.SetPosition(b, world.Vec3{X: 34}); err != nil {
					t.Fatal(err)
				}
			case "leave":
				if err := e.RemoveEntity(a); err != nil {
					t.Fatal(err)
				}
			case "death":
				p, _ := e.registry.lookup(a)
				p.vitals.HP = 0
				if _, err := e.PlayerBeginDeathPersistence(a); err != nil {
					t.Fatal(err)
				}
			case "timeout":
				steps(t, e, 20*120-1)
				if len(*events) != 2 {
					t.Fatal("early timeout")
				}
				e.Step()
			case "container":
				tr, err := e.BeginItemAction(ItemAction{Kind: UnpackItem, Actor: a, Item: 4, Container: 6})
				if err != nil {
					t.Fatal(err)
				}
				if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
					t.Fatal(err)
				}
			case "debit":
				p, _ := e.registry.lookup(b)
				v := p.view()
				v.direct(99).Qty--
				c, err := p.holdChange(v, 0, nil)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = e.FinishPlayerChange(c.Token, ChangeCommitted); err != nil {
					t.Fatal(err)
				}
			}
			if len(*events) != 3 || (*events)[2].Stage != TradeCanceled {
				t.Fatal(*events)
			}
		})
	}
}

func TestTradeFullInventorySwapAndPreviewLimit(t *testing.T) {
	e, a, b, events := tradePair(t)
	for _, pid := range []EntityID{a, b} {
		p, _ := e.registry.lookup(pid)
		for n := len(p.durable.Items) + len(p.contents); n < InventoryLimit; n++ {
			p.durable.Items = append(p.durable.Items, reagentStack(int64(pid)*10000+int64(n), 5, 1))
		}
	}
	var roots []int64
	for i := range 30 {
		roots = append(roots, int64(a)*10000+100+int64(i))
	}
	// 31 roots with two extra nested items exceed the preview cap.
	if _, err := e.ApplyTrade(TradeRequest{Action: OpenTrade, Actor: a, Target: b, Items: append(roots, 8)}); err == nil {
		t.Fatal("oversized preview")
	}
	tradeUpdate(t, e, TradeRequest{Action: OpenTrade, Actor: a, Target: b, Items: []int64{1}})
	rev := (*events)[0].Revision
	tradeUpdate(t, e, TradeRequest{Action: AcceptTrade, Actor: a, Revision: rev})
	if _, err := e.ApplyTrade(TradeRequest{Action: AcceptTrade, Actor: b, Revision: rev}); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	tradeUpdate(t, e, TradeRequest{Action: CounterTrade, Actor: b, Revision: rev, Items: []int64{99}})
	rev = (*events)[2].Revision
	tradeUpdate(t, e, TradeRequest{Action: AcceptTrade, Actor: a, Revision: rev})
	tr, err := e.ApplyTrade(TradeRequest{Action: AcceptTrade, Actor: b, Revision: rev})
	if err != nil || len(tr.Moves) != 2 || inventorySpace(tr.Players[0]) != 0 || inventorySpace(tr.Players[1]) != 0 {
		t.Fatal(err)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
}
