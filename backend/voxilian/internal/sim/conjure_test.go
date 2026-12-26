package sim

import (
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

type islandCollision struct{ *fakeCollision }

func (islandCollision) IslandAt(world.Vec3) bool { return true }

func TestFoodCreationBands(t *testing.T) {
	for _, tc := range []struct {
		draw, bonus int
		proto       int32
	}{
		{0, 0, 3}, {29, 0, 3}, {30, 0, 3001}, {39, 0, 3001}, {40, 0, 3009}, {59, 0, 3009}, {60, 0, 3005}, {69, 0, 3005}, {70, 0, 3002}, {79, 0, 3002}, {80, 0, 3008}, {94, 0, 3008}, {95, 1, 3003}, {95, 2, 3008}, {99, 3, 3008},
	} {
		got := foodTemplate(tc.draw, tc.bonus)
		if got != tc.proto {
			t.Fatal(tc, got)
		}
	}
}
func TestCreateFoodReleaseAndIslandQuantity(t *testing.T) {
	for _, island := range []bool{false, true} {
		var tr Transfer
		var events []CombatEvent
		deps := EngineDeps{RNG: &scriptRNG{vals: []uint64{0, 19}}, AutomaticTransfers: func(x Transfer) bool { tr = x; return true }, CombatEvents: func(ev CombatEvent) { events = append(events, ev) }, Food: func(int32) (Food, bool) { return Food{Nutrition: 7}, true }}
		if island {
			deps.Collision = islandCollision{&fakeCollision{}}
		}
		s := restoreProfile("create_food", 63)
		s.Target = "self"
		e, a, _ := spellPair(t, deps, s)
		payNow(t, e, a, a, s.ID)
		want := int32(1)
		if island {
			want = 5
		}
		if len(events) != 1 || events[0].Effect != EffectCastStarted || len(tr.Moves) != 1 || tr.Moves[0].Kind != ConjureItem || tr.Moves[0].Item.ProtoID != 3009 || tr.Moves[0].Qty != want {
			t.Fatal(events, tr.Moves)
		}
		if err := e.FinishTransfer(TransferReceipt{ID: tr.ID, Created: []int64{999}}, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		v, err := e.PlayerView(a)
		if err != nil || len(events) != 2 || events[1].Effect != EffectCastResolved || len(v.Durable.Items) != 1 || v.direct(999).Qty != want {
			t.Fatal(v, events, err)
		}
	}
}
func TestCreateFoodUnavailableOrFull(t *testing.T) {
	s := restoreProfile("create_food", 63)
	s.Target = "self"
	var attempts int
	e, a, _ := spellPair(t, EngineDeps{AutomaticTransfers: func(Transfer) bool { attempts++; return true }}, s)
	if _, err := e.BeginCast(a, a, s.ID); err == nil {
		t.Fatal("missing catalog")
	}
	steps(t, e, 40)
	e.food = func(int32) (Food, bool) { return Food{Nutrition: 7}, true }
	p, _ := e.registry.lookup(a)
	for i := 1; i <= InventoryLimit; i++ {
		p.durable.Items = append(p.durable.Items, gearItem(int64(i), "pack"))
	}
	payNow(t, e, a, a, s.ID)
	if attempts != 0 || p.change != nil || len(p.durable.Items) != InventoryLimit {
		t.Fatal(attempts, p.change)
	}
}
