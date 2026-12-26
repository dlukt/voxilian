package sim

import "testing"

func TestSwapTwoWholeRoots(t *testing.T) {
	for _, outcome := range []ChangeOutcome{ChangeCommitted, ChangeAborted} {
		deps := EngineDeps{Commerce: prizeCatalog(), RNG: &scriptRNG{vals: []uint64{0, 0, 1, 0}}}
		e, a, b, tr := inventoryMagic(t, deps, harmfulProfile("swap", 55, "player"))
		a.durable.Items = []PlayerInventoryItemState{madeItem(7, 800, "hand")}
		b.durable.Items = []PlayerInventoryItemState{reagentStack(21, 3, 7), reagentStack(23, 2, 100)}
		payNow(t, e, a.id, b.id, 55)
		if len(tr.Moves) != 2 || tr.Moves[0].Kind != SwapItem || tr.Moves[0].Item.ID != 7 || tr.Moves[1].Item.ID != 21 || tr.Moves[1].Qty != 7 || a.change == nil || b.change == nil {
			t.Fatal(*tr)
		}
		if a.durable.Items[0].ID != 7 || b.durable.Items[0].ID != 21 {
			t.Fatal("visible before confirmation")
		}
		if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, outcome); err != nil {
			t.Fatal(err)
		}
		if outcome == ChangeAborted {
			if a.durable.Items[0].ID != 7 || b.durable.Items[0].ID != 21 || a.vitals.Mana >= 20 {
				t.Fatal("abort")
			}
			continue
		}
		if a.durable.Items[0].ID != 21 || a.durable.Items[0].Qty != 7 || b.durable.Items[0].ID != 7 || b.durable.Items[0].Slot != "pack" || b.durable.Items[0].madeUntil() != 800 {
			t.Fatal(a.durable, b.durable)
		}
	}
}
func TestSwapDoesNotRerollProtectedWinner(t *testing.T) {
	for _, id := range []int32{2501, 7001, 7007, ManaCrystalID, 2010} {
		rolls := &scriptRNG{vals: []uint64{0, 0, 0, 1}}
		e, a, b, tr := inventoryMagic(t, EngineDeps{RNG: rolls, Commerce: prizeCatalog()}, harmfulProfile("swap", 55, "player"))
		b.durable.Items = []PlayerInventoryItemState{reagentStack(21, 2, 1), reagentStack(22, id, 1)}
		payNow(t, e, a.id, b.id, 55)
		if tr.ID != 0 || rolls.at != 4 || a.change != nil || b.change != nil || a.vitals.Mana >= 20 {
			t.Fatal(id, rolls.at, *tr)
		}
	}
}
