package sim

import (
	"errors"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestSweepAllOrNothing(t *testing.T) {
	for _, outcome := range []ChangeOutcome{ChangeCommitted, ChangeAborted, ChangeUncertain} {
		s := SpellProfile{ID: 156, Effect: "sweep", School: 4, Level: 1, Target: "ground", Range: 3, Mana: 1}
		var sub Transfer
		var events []CombatEvent
		e, a, b := spellPair(t, EngineDeps{AutomaticTransfers: func(tr Transfer) bool { sub = tr; return true }, CombatEvents: func(ev CombatEvent) { events = append(events, ev) }}, s)
		var objects []GroundObject
		for i := range 10 {
			it := gearItem(int64(100+i), "")
			objects = append(objects, GroundObject{ID: it.ID, Item: it, Kind: KindGroundItem, Position: world.Vec3{X: -1}})
		}
		objects[1].Position.X = 3
		objects[1].Contents = []ContainedItem{{RootID: 101, ParentID: 101, Item: gearItem(501, "pack")}}
		objects[2].Position.X = 3.01
		if err := e.InstallGround(objects); err != nil {
			t.Fatal(err)
		}
		payNow(t, e, a, 0, s.ID)
		if len(events) != 1 || events[0].Effect != EffectCastStarted || len(sub.Moves) != 7 || len(sub.Players) != 1 || len(sub.Players[0].Contents) != 1 {
			t.Fatal(events, sub)
		}
		for i, m := range sub.Moves {
			if m.Kind != PickupItem || m.Item.ID == 102 || m.To.Owner != 1 || m.To.Slot != "pack" {
				t.Fatal(i, m)
			}
			id := e.ground.byKey[groundKey{KindGroundItem, m.Item.ID}]
			if _, err := e.BeginItemAction(ItemAction{Kind: PickupItem, Actor: b, Ground: id}); !errors.Is(err, ErrPlayerBusy) {
				t.Fatal(id, err)
			}
		}
		sub.Players[0].Durable.Items[0].Qty = 90
		r := TransferReceipt{ID: sub.ID}
		err := e.FinishTransfer(r, outcome)
		if errors.Is(err, ErrPlayerRecoveryRequired) != (outcome == ChangeUncertain) || len(e.ground.claims) != 0 {
			t.Fatal(err, e.ground.claims)
		}
		if err := e.FinishTransfer(r, outcome); !errors.Is(err, ErrStaleChange) {
			t.Fatal(err)
		}
		p, _ := e.registry.lookup(a)
		switch outcome {
		case ChangeCommitted:
			if len(e.ground.objects) != 3 || len(p.contents) != 1 || len(p.durable.Items) != 7 || p.durable.Items[0].Qty != 1 || len(events) != 2 || events[1].Effect != EffectCastResolved {
				t.Fatal(p.contents, p.durable.Items, events)
			}
		case ChangeAborted:
			if len(e.ground.objects) != 10 || len(p.durable.Items) != 0 || len(events) != 2 || events[1].Effect != EffectCastFailed {
				t.Fatal(p.durable.Items, events)
			}
		case ChangeUncertain:
			if !p.recoveryRequired || len(e.ground.objects) != 3 || len(p.durable.Items) != 0 || len(events) != 1 {
				t.Fatal(p.durable.Items, events)
			}
		}
	}
}

func TestSweepRespectsProtectionObstructionsAndFullQueue(t *testing.T) {
	s := SpellProfile{ID: 156, Effect: "sweep", School: 4, Level: 1, Target: "ground", Range: 3, Mana: 1}
	var calls int
	e, a, _ := spellPair(t, EngineDeps{Collision: &fakeCollision{solid: func(p world.Vec3) bool { return p.X > 1 }}, DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 100 }}, AutomaticTransfers: func(tr Transfer) bool {
		calls++
		if len(tr.Moves) != 1 || tr.Moves[0].Item.ID != 3 {
			t.Fatal(tr)
		}
		return false
	}}, s)
	p, _ := e.registry.lookup(a)
	p.vitals.HP, p.vitals.MaxHP, p.vitals.BaseMaxHP, p.durable.Flags = 20, 20, 20, 0
	if err := e.InstallGround([]GroundObject{
		{Kind: KindGroundItem, ID: 1, Item: gearItem(1, ""), Position: world.Vec3{X: 2}},
		{Kind: KindGroundItem, ID: 2, Item: gearItem(2, ""), Victim: 2, ProtectedUntil: 101},
		{Kind: KindGroundItem, ID: 3, Item: gearItem(3, ""), Victim: 1, ProtectedUntil: 101},
		{Kind: KindCorpse, ID: 4, Victim: 2, ExpiresAt: 210},
	}); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, 0, s.ID)
	if calls != 1 || p.change != nil || len(e.ground.claims) != 0 || len(e.ground.objects) != 4 || len(p.durable.Items) != 0 {
		t.Fatal(calls, p.change, e.ground)
	}
}
