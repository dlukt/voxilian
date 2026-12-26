package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestItemUsePendingAndCompletion(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{Clock: newManualClock(), RNG: newTestRNG(9), Food: func(id int32) (Food, bool) { return Food{Nutrition: 10, Filling: 24}, id == 42 }})
	item := PlayerInventoryItemState{ID: 91, ProtoID: 42, Qty: 1, Enchants: []byte("{}")}
	state := PlayerDurableState{Advancement: []byte("{}"), Items: []PlayerInventoryItemState{item, {ID: 92, ProtoID: 40, Qty: 10, Enchants: []byte("{}")}}}
	s, err := e.AddPlayerEntityWithDurableState(7, world.Vec3{Z: 0.1}, testVitals(), testRuntimeInputs(), state)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{0, 92, 93} {
		if _, err := e.BeginItemUse(s.ID, id, true); !errors.Is(err, ErrActionDenied) {
			t.Fatalf("invalid item %d: %v", id, err)
		}
	}
	submitMove(t, e, s.ID, 1, MoveDirForward, 0, 0)
	e.Step()
	before, _ := e.Entity(s.ID)
	first, err := e.BeginItemUse(s.ID, 91, true)
	if err != nil {
		t.Fatal(err)
	}
	if first.After.Status.Vitals.Vigor != 110 || first.After.Status.Vitals.Stomach != 25 || len(first.After.Durable.Items) != 1 || len(first.Debits) != 1 || first.Debits[0].Amount != 1 {
		t.Fatalf("plan %+v", first)
	}
	if _, err := e.BeginItemUse(s.ID, 91, false); !errors.Is(err, ErrPlayerBusy) {
		t.Fatalf("concurrent item use: %v", err)
	}
	if _, err := e.PlayerPersonalAction(s.ID, PersonalAction{Kind: ToggleSafety}); !errors.Is(err, ErrPlayerBusy) {
		t.Fatalf("changed flags while held: %v", err)
	}
	if err := e.RemoveEntity(s.ID); !errors.Is(err, ErrPlayerBusy) {
		t.Fatalf("removed during write: %v", err)
	}
	steps(t, e, 40)
	if got, _ := e.Entity(s.ID); got != before {
		t.Fatalf("movement while held: %+v", got)
	}
	if _, err := e.FinishPlayerChange(first.Token, ChangeAborted); err != nil {
		t.Fatal(err)
	}
	if v, err := e.PlayerView(s.ID); err != nil || v.Status.Vitals.Vigor != 100 || v.Status.Vitals.Stomach != 0 || len(v.Durable.Items) != 2 {
		t.Fatalf("rollback: %+v %v", v, err)
	}
	second, err := e.BeginItemUse(s.ID, 91, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.FinishPlayerChange(first.Token, ChangeCommitted); !errors.Is(err, ErrStaleChange) {
		t.Fatalf("stale completion: %v", err)
	}
	second.After.Durable.Items[0].Qty = 555
	second.After.Durable.Items[0].Enchants[0] = 'x'
	view, err := e.FinishPlayerChange(second.Token, ChangeCommitted)
	if err != nil || view.Status.Vitals.Vigor != 110 || view.Status.Vitals.Stomach != 25 || len(view.Durable.Items) != 1 || view.Durable.Items[0].Qty != 10 || string(view.Durable.Items[0].Enchants) != "{}" {
		t.Fatalf("commit: %+v %v", view, err)
	}
	if _, err := e.FinishPlayerChange(second.Token, ChangeCommitted); !errors.Is(err, ErrStaleChange) {
		t.Fatalf("duplicate completion: %v", err)
	}
	if _, err := e.BeginItemUse(s.ID, 91, true); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("reuse spent item: %v", err)
	}
}

func TestUncertainConsumptionRequiresNewEntity(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{Clock: newManualClock(), RNG: newTestRNG(9), Food: func(int32) (Food, bool) { return Food{Nutrition: 10, Filling: 24}, true }})
	state := PlayerDurableState{Advancement: []byte("{}"), Items: []PlayerInventoryItemState{{ID: 91, ProtoID: 42, Qty: 2, Enchants: []byte("{}")}}}
	s, err := e.AddPlayerEntityWithDurableState(7, world.Vec3{}, testVitals(), testRuntimeInputs(), state)
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.BeginItemUse(s.ID, 91, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(c.Token, ChangeUncertain); !errors.Is(err, ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	if _, err = e.SubmitMove(s.ID, MoveIntent{InputSeq: 1}); !errors.Is(err, ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	if _, err = e.PlayerView(s.ID); !errors.Is(err, ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	if _, err = e.BeginItemUse(s.ID, 91, true); !errors.Is(err, ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	if err = e.RemoveEntity(s.ID); err != nil {
		t.Fatal(err)
	}
}
