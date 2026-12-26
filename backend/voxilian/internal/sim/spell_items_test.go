package sim

import (
	"errors"
	"testing"
)

func TestMagicReceiptIsolatedAndAtomic(t *testing.T) {
	for _, test := range []struct {
		name   string
		out    ChangeOutcome
		ids    []int64
		fenced bool
	}{
		{"accept", ChangeCommitted, []int64{999}, false}, {"rollback", ChangeAborted, nil, false},
		{"missing", ChangeCommitted, nil, true}, {"surplus", ChangeCommitted, []int64{999, 1000}, true},
		{"retired", ChangeCommitted, []int64{3}, true}, {"duplicate", ChangeCommitted, []int64{1}, true}, {"ambiguous", ChangeUncertain, nil, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			e, a, _ := inventoryFixture(t)
			p, _ := e.registry.lookup(a)
			before := p.view()
			var tr Transfer
			e.automaticTransfers = func(v Transfer) bool { tr = v; return true }
			plan := e.spellItems(p, p)
			if len(plan.Players) != 1 || plan.At != 100 {
				t.Fatal(plan)
			}
			plan.Players[0].Status.Vitals.Mana--
			if err := plan.expend(0, 3, 1); err != nil {
				t.Fatal(err)
			}
			if err := plan.expend(0, 99, 4); err != nil {
				t.Fatal(err)
			}
			product := PlayerInventoryItemState{ProtoID: 3011, Qty: 7, Hits: 10, Enchants: []byte(`{"made":1}`)}
			if err := plan.conjure(product); err != nil {
				t.Fatal(err)
			}
			c := &pendingCast{spell: restoreProfile("create_food", 63)}
			if err := e.beginSpellTransfer(p, c, plan); err != nil {
				t.Fatal(err)
			}
			if len(tr.Moves) != 3 || tr.Moves[0].Kind != ExpendItem || tr.Moves[1].CreatesInstance() || !tr.Moves[2].CreatesInstance() || tr.Moves[2].Item.ID != 0 || tr.Moves[2].To.Owner != p.characterID {
				t.Fatal(tr)
			}
			tr.Moves[2].Item.Enchants[0] = '!'
			product.Enchants[0] = '!'
			if p.vitals.Mana != before.Status.Vitals.Mana {
				t.Fatal("early mana change")
			}
			if _, err := e.PlayerView(a); !errors.Is(err, ErrPlayerBusy) {
				t.Fatal(err)
			}
			err := e.FinishTransfer(TransferReceipt{ID: tr.ID, Created: test.ids}, test.out)
			if test.fenced != errors.Is(err, ErrPlayerRecoveryRequired) {
				t.Fatal(err)
			}
			v := p.view()
			if test.fenced || test.out != ChangeCommitted {
				if v.direct(3) == nil || v.direct(99).Qty != 50 || v.Status.Vitals != before.Status.Vitals {
					t.Fatal("partial result", v)
				}
				return
			}
			if v.direct(3) != nil || v.direct(99).Qty != 46 || v.direct(999) == nil || v.direct(999).Qty != 7 || v.direct(999).Slot != "pack" || string(v.direct(999).Enchants) != `{"made":1}` || v.Status.Vitals.Mana != before.Status.Vitals.Mana-1 {
				t.Fatal(v)
			}
		})
	}
}

func TestSpellItemChangesBindBothOwners(t *testing.T) {
	e, id, second := inventoryFixture(t)
	p, _ := e.registry.lookup(id)
	q, _ := e.registry.lookup(second)
	plan := e.spellItems(q, p)
	item := *plan.Players[1].direct(1)
	item.Hits = 5
	item.Enchants = []byte(`{"hit":50}`)
	if err := plan.modify(1, item); err != nil {
		t.Fatal(err)
	}
	if err := plan.expend(1, item.ID, 1); err == nil {
		t.Fatal("same item twice")
	}
	if err := plan.expend(1, 99, 51); err == nil {
		t.Fatal("overdraft")
	}
	if err := plan.expend(1, 8, 1); err == nil {
		t.Fatal("container")
	}
	var tr Transfer
	e.automaticTransfers = func(v Transfer) bool { tr = v; return true }
	if err := e.beginSpellTransfer(q, &pendingCast{spell: restoreProfile("brittle", 58)}, plan); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PlayerView(id); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if len(tr.Players) != 2 || len(tr.Moves) != 1 || tr.Moves[0].From != tr.Moves[0].To || tr.Moves[0].Kind != ModifyItem {
		t.Fatal(tr)
	}
	item.Enchants[0] = '!'
	if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	v, _ := e.PlayerView(id)
	if v.direct(1).Hits != 5 || string(v.direct(1).Enchants) != `{"hit":50}` {
		t.Fatal(v)
	}
}
