package sim

import (
	"fmt"
	"testing"
)

func crystalSong() SpellProfile {
	s := songProfile("crystalize_mana", 181, 2)
	s.DrainMS = 1000
	return s
}
func crystalPair(t *testing.T, submit func(Transfer) bool) (*Engine, *entity, EntityID) {
	t.Helper()
	c := Commerce{Product: func(id int32) (Product, bool) { return Product{Version: 1}, id == ManaCrystalID }}
	e, a, b := spellPair(t, EngineDeps{RNG: &scriptRNG{vals: []uint64{0, 62, 63}}, Commerce: c, AutomaticTransfers: submit}, crystalSong())
	p, _ := e.registry.lookup(a)
	p.durable.Items = []PlayerInventoryItemState{reagentStack(1, luteID, 1)}
	return e, p, b
}

func TestCrystalChannelCostAndCharge(t *testing.T) {
	var pending []Transfer
	e, p, b := crystalPair(t, func(tr Transfer) bool { pending = append(pending, tr); return true })
	payNow(t, e, p.id, 0, 181)
	before := p.vitals.Mana
	steps(t, e, 19)
	if len(pending) != 0 {
		t.Fatal("early charge")
	}
	e.Step()
	if len(pending) != 1 || p.vitals.Mana != before || len(p.durable.Items) != 1 {
		t.Fatal(pending, p.vitals)
	}
	first := pending[0]
	if first.Players[0].Status.Vitals.Mana != before-2 || first.Moves[0].Kind != ConjureItem || first.Moves[0].Item.ProtoID != ManaCrystalID {
		t.Fatal(first)
	}
	if err := e.FinishTransfer(TransferReceipt{ID: first.ID, Created: []int64{10}}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	it, charge, err := p.viewCrystal()
	if err != nil || it.ID != 10 || charge != 2 || p.vitals.Mana != before-2 {
		t.Fatal(it, charge, p.vitals, err)
	}
	if err := e.SetGifts(b, true); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []ItemActionKind{GiveItem, DropItem, PutItem, EquipItem} {
		if _, err := e.BeginItemAction(ItemAction{Actor: p.id, Target: b, Kind: kind, Item: 10, Qty: 1}); err == nil {
			t.Fatal(kind)
		}
	}
	if _, err := e.ApplyTrade(TradeRequest{Actor: p.id, Target: b, Action: OpenTrade, Items: []int64{10}}); err == nil || !e.keepOnDeath(it) || !it.directOnly() {
		t.Fatal("crystal protection")
	}
	steps(t, e, 20)
	if len(pending) != 2 || pending[1].Moves[0].Kind != ModifyItem || pending[1].Moves[0].Item.ID != 10 {
		t.Fatal(pending)
	}
	if err := e.FinishTransfer(TransferReceipt{ID: pending[1].ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	_, charge, err = p.viewCrystal()
	if err != nil || charge != 3 || p.vitals.Mana != before-4 {
		t.Fatal(charge, p.vitals, err)
	}
	steps(t, e, 20)
	if len(pending) != 3 {
		t.Fatal(pending)
	}
	if err := e.FinishTransfer(TransferReceipt{ID: pending[2].ID}, ChangeAborted); err != nil {
		t.Fatal(err)
	}
	_, charge, err = p.viewCrystal()
	if err != nil || charge != 3 || p.vitals.Mana != before-4 || e.channel(p.id) != nil {
		t.Fatal(charge, p.vitals, err)
	}
}
func TestCrystalRejectsInvalidOrFull(t *testing.T) {
	for _, key := range []string{"full", "busy", "foreign", "missing", "duplicate"} {
		var attempts int
		e, p, _ := crystalPair(t, func(tr Transfer) bool { attempts++; return false })
		switch key {
		case "full":
			for i := 2; i <= InventoryLimit; i++ {
				p.durable.Items = append(p.durable.Items, gearItem(int64(i), "pack"))
			}
		case "foreign", "missing", "duplicate":
			it := reagentStack(2, ManaCrystalID, 1)
			if key == "foreign" {
				it.Enchants = []byte(`{"maker":47,"mana":3}`)
			}
			if key == "duplicate" {
				it.Enchants = []byte(`{"maker":1,"mana":3}`)
				p.durable.Items = append(p.durable.Items, it)
				it.ID++
			}
			p.durable.Items = append(p.durable.Items, it)
		}
		payNow(t, e, p.id, 0, 181)
		before := p.vitals.Mana
		steps(t, e, 20)
		if e.channel(p.id) != nil || p.vitals.Mana != before || p.change != nil || (attempts != 0) != (key == "busy") {
			t.Fatal(key, p.vitals, attempts)
		}
	}
}
func TestCrystalChannelCapacity(t *testing.T) {
	for _, tc := range []struct{ max, cap int }{{20, 26}, {25, 32}, {200, 250}} {
		var tr Transfer
		e, p, _ := crystalPair(t, func(r Transfer) bool { tr = r; return true })
		p.vitals.MaxMana = tc.max
		it := reagentStack(2, ManaCrystalID, 1)
		it.Enchants = []byte(fmt.Sprintf(`{"maker":1,"mana":%d}`, tc.cap-1))
		p.durable.Items = append(p.durable.Items, it)
		payNow(t, e, p.id, 0, 181)
		steps(t, e, 20)
		if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		if _, charge, err := p.viewCrystal(); err != nil || charge != tc.cap {
			t.Fatal(tc, charge, err)
		}
	}
}

func TestCrystalConsumeOnceAndInterrupt(t *testing.T) {
	for _, before := range []int{9, 248, 250, 300} {
		e, p, _ := crystalPair(t, func(Transfer) bool { return false })
		it := reagentStack(2, ManaCrystalID, 1)
		it.Enchants = []byte(`{"maker":1,"mana":20}`)
		p.durable.Items = append(p.durable.Items, it)
		p.vitals.Mana = before
		p.trance = &pendingCast{spell: crystalSong()}
		if _, err := e.BeginItemUse(p.id, 2, true); err == nil {
			t.Fatal("food-only use")
		}
		for _, outcome := range []ChangeOutcome{ChangeAborted, ChangeCommitted} {
			change, err := e.BeginItemUse(p.id, 2, false)
			if err != nil || len(change.Debits) != 1 || p.trance == nil || p.vitals.Mana != before {
				t.Fatal(err, change)
			}
			if _, err = e.FinishPlayerChange(change.Token, outcome); err != nil {
				t.Fatal(err)
			}
			if outcome == ChangeAborted {
				if p.trance == nil || p.vitals.Mana != before || len(p.durable.Items) != 2 {
					t.Fatal(p.vitals, p.trance)
				}
			} else if p.trance != nil || p.vitals.Mana != max(before, min(250, before+20)) || len(p.durable.Items) != 1 {
				t.Fatal(p.vitals, p.trance)
			}
		}
		if _, err := e.BeginItemUse(p.id, 2, false); err == nil {
			t.Fatal("repeat use")
		}
	}
}
