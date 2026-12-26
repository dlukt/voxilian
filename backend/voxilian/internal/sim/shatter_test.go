package sim

import "testing"

func prizeCatalog() Commerce {
	return Commerce{Coins: 2, Product: func(id int32) (Product, bool) {
		if id == 2 {
			return Product{Currency: true, UnitPrice: 1}, true
		}
		if id == 1 {
			return Product{UnitPrice: 200, Hits: 200}, true
		}
		return Product{UnitPrice: 25}, id > 0
	}}
}

func TestPrizeValue(t *testing.T) {
	c := prizeCatalog()
	for _, tc := range []struct {
		it   PlayerInventoryItemState
		want int64
	}{
		{reagentStack(21, 2, 100), 100},
		{reagentStack(22, 4, 30), 750},
		{gearItem(1, "hand"), 10},
		{PlayerInventoryItemState{ID: 1, ProtoID: 1, Slot: "hand", Hits: 100, Qty: 1, Enchants: []byte(`{"max_hits":120}`)}, 60},
	} {
		if value := c.prizeValue(tc.it); value != tc.want {
			t.Fatal(tc, value)
		}
	}
}

func TestShatterHighestEligibleSample(t *testing.T) {
	for _, test := range []struct {
		draws  []uint64
		first  int64
		amount int32
	}{
		{[]uint64{0, 1, 0, 1, 40}, 20, 50},
		{[]uint64{0, 1, 1, 1, 0}, 20, 10},
		{[]uint64{0, 1, 0, 2}, 10, 1},
		{[]uint64{0, 0, 2}, 0, 0},
	} {
		e, a, b, tr := inventoryMagic(t, EngineDeps{RNG: &scriptRNG{vals: test.draws}, Commerce: prizeCatalog()}, harmfulProfile("shatter", 57, "player"))
		b.durable.Items = []PlayerInventoryItemState{reagentStack(20, 2, 100), reagentStack(10, 3, 1), reagentStack(30, 2501, 10)}
		payNow(t, e, a.id, b.id, 57)
		if test.first == 0 {
			if tr.ID != 0 || b.change != nil {
				t.Fatal(*tr)
			}
			continue
		}
		if len(tr.Moves) != 1 || tr.Moves[0].Kind != ExpendItem || tr.Moves[0].Item.ID != test.first || tr.Moves[0].Qty != test.amount {
			t.Fatal(test, *tr)
		}
		if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		v := b.view()
		if test.first == 10 && v.direct(10) != nil || test.first == 20 && v.direct(20).Qty != 100-test.amount {
			t.Fatal(v.Durable)
		}
	}
}
func TestShatterProtection(t *testing.T) {
	for _, id := range []int32{2008, 2010, 2012, 2013, 2311, 2312, 2313, 2314, 2406, 2501, ManaCrystalID, 3101, 3102} {
		deps := EngineDeps{Commerce: prizeCatalog(), Container: func(id int32) bool { return id == 3101 || id == 3102 }}
		e, a, b, tr := inventoryMagic(t, deps, harmfulProfile("shatter", 57, "player"))
		b.durable.Items = []PlayerInventoryItemState{reagentStack(10, id, 1)}
		payNow(t, e, a.id, b.id, 57)
		if tr.ID != 0 {
			t.Fatal(id, *tr)
		}
	}
}
