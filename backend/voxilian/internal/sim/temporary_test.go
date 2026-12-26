package sim

import (
	"fmt"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func madeItem(id, until int64, slot string) PlayerInventoryItemState {
	it := gearItem(id, slot)
	it.ProtoID = 1
	it.Enchants = []byte(fmt.Sprintf(`{"made_until":%d,"hit":8}`, until))
	return it
}

func TestTemporaryWeaponDeadline(t *testing.T) {
	for _, offline := range []bool{false, true} {
		now := int64(100)
		if offline {
			now = 101
		}
		var admitted []Transfer
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Equipment: testEquipment, DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now }}, AutomaticTransfers: func(tr Transfer) bool { admitted = append(admitted, tr); return len(admitted) > 1 }})
		a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{madeItem(1, 101, "hand"), madeItem(2, 101, "pack"), madeItem(3, 105, "pack"), gearItem(4, "pack")}})
		p, _ := e.registry.lookup(a)
		if !offline {
			e.Step()
			if l, err := e.loadout(p); err != nil || !l.armed || len(admitted) != 0 {
				t.Fatal(l, err, admitted)
			}
			now = 101
		}
		if l, err := e.loadout(p); err != nil || l.armed {
			t.Fatal("armed past deadline", l, err)
		}
		e.Step()
		if len(admitted) != 1 || p.change != nil || len(p.durable.Items) != 4 {
			t.Fatal(admitted, p.change)
		}
		e.Step()
		if len(admitted) != 2 || p.change == nil || len(p.durable.Items) != 4 {
			t.Fatal(admitted, p.change)
		}
		for _, tr := range admitted {
			if len(tr.Moves) != 2 || tr.Moves[0].Kind != ExpendItem || tr.Moves[0].Item.ID != 1 || tr.Moves[1].Item.ID != 2 {
				t.Fatal(tr.Moves)
			}
		}
		if err := e.FinishTransfer(TransferReceipt{ID: admitted[1].ID}, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		e.Step()
		if len(admitted) != 2 || len(p.durable.Items) != 2 {
			t.Fatal(admitted, p.durable)
		}
		now = 105
		e.Step()
		if len(admitted) != 3 || len(admitted[2].Moves) != 1 || admitted[2].Moves[0].Item.ID != 3 {
			t.Fatal(admitted)
		}
	}
}
