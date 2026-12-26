package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func inventoryMagic(t *testing.T, deps EngineDeps, profiles ...SpellProfile) (*Engine, *entity, *entity, *Transfer) {
	t.Helper()
	var pending Transfer
	deps.AutomaticTransfers = func(tr Transfer) bool { pending = tr; return true }
	e, p, id := gearFixture(t, deps, profiles...)
	b, _ := e.registry.lookup(id)
	b.durable.Items = []PlayerInventoryItemState{gearItem(11, "hand")}
	b.durable.Items[0].ProtoID = 1
	b.durable.Items[0].Hits = 100
	return e, p, b, &pending
}

func TestRemoveCurseForcesRelease(t *testing.T) {
	for _, self := range []bool{false, true} {
		e, a, b, pending := inventoryMagic(t, EngineDeps{}, restoreProfile("remove_curse", 31))
		if self {
			b = a
		}
		if _, err := e.BeginCast(a.id, b.id, 31); err == nil {
			t.Fatal("no curse")
		}
		steps(t, e, 40)
		it := &b.durable.Items[0]
		id := it.ID
		it.Enchants = []byte(`{"curse":{"until":400,"power":1}}`)
		payNow(t, e, a.id, b.id, 31)
		if len(pending.Moves) != 1 || pending.Moves[0].Kind != EquipItem || pending.Moves[0].To.Slot != "pack" || it.Slot != "hand" || a.change == nil || b.change == nil {
			t.Fatal(*pending)
		}
		if err := e.FinishTransfer(TransferReceipt{ID: pending.ID}, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		if b.durable.Items[0].Slot != "pack" || string(b.durable.Items[0].Enchants) != string(it.Enchants) {
			t.Fatal(b.durable.Items)
		}
		tr, err := e.BeginItemAction(ItemAction{Actor: b.id, Kind: EquipItem, Item: id})
		if err != nil || e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted) != nil || !e.curseLocked(b.durable.Items[0]) {
			t.Fatal("rebind", tr, err)
		}
	}
}
func TestBrittleBoundaries(t *testing.T) {
	for _, tc := range []struct {
		proto, hits, want int32
		attrs             string
		arena             bool
	}{
		{1, 100, 69, "{}", false}, {1, 4, 1, "{}", false}, {1, 0, 0, "{}", false}, {1, 100, 0, "{}", true}, {1, 100, 0, `{"shroud":{"until":101,"power":3}}`, false}, {2008, 100, 0, "{}", false}, {2010, 100, 0, "{}", false}, {2013, 100, 0, "{}", false},
	} {
		deps := EngineDeps{RNG: &scriptRNG{vals: []uint64{0, 20}}, Equipment: func(id int32) (Equipment, bool) {
			if id > 3 {
				return testEquipment(1)
			}
			return testEquipment(id)
		}}
		if tc.arena {
			deps.Collision = &fakeCollision{flags: func(p world.Vec3) world.VolumeFlags {
				if p.X < 0 {
					return world.Arena
				}
				return 0
			}}
		}
		e, a, b, tr := inventoryMagic(t, deps, harmfulProfile("brittle", 58, "player"))
		it := &b.durable.Items[0]
		it.ProtoID, it.Hits, it.Enchants = tc.proto, tc.hits, []byte(tc.attrs)
		if tc.want == 0 {
			if _, err := e.BeginCast(a.id, b.id, 58); err == nil {
				t.Fatal(tc)
			}
			continue
		}
		payNow(t, e, a.id, b.id, 58)
		if len(tr.Moves) != 1 || tr.Moves[0].Kind != ModifyItem || tr.Moves[0].Item.Hits != tc.want || tr.Moves[0].Item.ID != 11 || it.Hits != tc.hits {
			t.Fatal(tc, *tr)
		}
		if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil || b.durable.Items[0].Hits != tc.want {
			t.Fatal(tc, b.durable, err)
		}
	}
}
