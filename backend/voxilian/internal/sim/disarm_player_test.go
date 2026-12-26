package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestDisarmPlayerSettlement(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		flags                world.VolumeFlags
		protect, busy, abort bool
		wantKind             ItemActionKind
	}{
		{"drop", 0, false, false, false, DropItem},
		{"arena", world.Arena, false, false, false, EquipItem},
		{"protected", 0, true, false, false, EquipItem},
		{"backpressure", 0, false, true, false, DropItem},
		{"aborted", 0, false, false, true, DropItem},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tr Transfer
			var events []WorldEvent
			rng := &scriptRNG{vals: []uint64{0}}
			e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Equipment: testEquipment, Collision: openCollision{flags: tc.flags},
				AutomaticTransfers: func(x Transfer) bool { tr = x; return !tc.busy },
				DeathRuntime:       DeathRuntime{KeepItem: func(id int32) bool { return tc.protect && id == 1 }},
				WorldEvents:        func(ev WorldEvent) { events = append(events, ev) },
			})
			weapon := gearItem(1, "hand")
			a := fighter(t, e, 1, world.Vec3{X: 31}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{weapon}, Skills: []PlayerAbilityState{{ID: 406, Ability: 99}}})
			weapon.ID = 101
			b := fighter(t, e, 2, world.Vec3{X: 33}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{weapon}, Flags: FlagOutlaw})
			result, err := e.PlayerAttack(a, b)
			if err != nil || result.Applied == 0 || len(tr.Moves) != 1 || tr.Moves[0].Item.ID != 101 || tr.Moves[0].Kind != tc.wantKind || tr.Players[0].Entity.ID != b {
				t.Fatalf("attack %+v transfer %+v %v", result, tr, err)
			}
			if len(events) > 0 {
				t.Fatal("uncommitted drop")
			}
			v, _, _ := e.PlayerVitalsOf(a)
			spent := int64(12000)
			if !tc.busy {
				spent += 40000
			}
			if got := v.Exertion + int64(testVitals().Vigor-v.Vigor)*ExertionPerVigor; got != spent {
				t.Fatalf("spent %d want %d", got, spent)
			}
			draws := rng.at
			r := TransferReceipt{ID: tr.ID}
			if tc.wantKind == DropItem {
				r.GroundRevisions = map[int64]int64{101: 3}
			}
			if !tc.busy {
				if _, err = e.PlayerView(b); !errors.Is(err, ErrPlayerBusy) {
					t.Fatal(err)
				}
				outcome := ChangeCommitted
				if tc.abort {
					outcome = ChangeAborted
				}
				if err = e.FinishTransfer(r, outcome); err != nil {
					t.Fatal(err)
				}
			}
			if err = e.FinishTransfer(r, ChangeCommitted); !errors.Is(err, ErrStaleChange) {
				t.Fatal(err)
			}
			after, err := e.PlayerView(b)
			if err != nil || after.Status.Vitals.HP != 40-result.Applied || rng.at != draws {
				t.Fatalf("settled twice: %v", err)
			}
			it := after.direct(101)
			switch {
			case tc.busy || tc.abort:
				if it == nil || it.Slot != "hand" || len(events) != 0 {
					t.Fatal("lost weapon")
				}
			case tc.wantKind == EquipItem:
				if it == nil || it.Slot != "pack" || len(events) != 0 {
					t.Fatal("failed unwield")
				}
			default:
				if it != nil || len(events) != 1 || events[0].Position.X != 33 || events[0].Kind != KindGroundItem {
					t.Fatal(events)
				}
				floor, ok := e.GroundObject(events[0].Entity)
				if !ok || floor.Item.ID != 101 || floor.Revision != 3 {
					t.Fatal(floor)
				}
			}
		})
	}
}
