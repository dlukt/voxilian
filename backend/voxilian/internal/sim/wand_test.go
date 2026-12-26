package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func wandFight(t *testing.T, charges int32) (*Engine, *entity, *entity, WandAction) {
	t.Helper()
	s := harmfulProfile("attack", 1, "combatant")
	s.School, s.Level, s.Range, s.Min, s.Max, s.Damage = 4, 5, 32, 12, 18, ResistSpellShock
	e, a, b := spellPair(t, EngineDeps{ItemSpell: func(v int32) (SpellProfile, bool) { return s, v == 4210 }})
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Items = []PlayerInventoryItemState{{ID: 7, ProtoID: 4210, Qty: 1, Slot: "pack", Hits: charges, Enchants: []byte("{}")}}
	p.vitals.Mana = 0
	return e, p, q, WandAction{Actor: a, Item: 7, Target: b}
}

func TestWandChargeAndRetirement(t *testing.T) {
	for _, commit := range []bool{false, true} {
		e, a, b, r := wandFight(t, 2)
		tr, err := e.BeginWand(r)
		if err != nil || len(tr.Moves) != 1 || tr.Moves[0].Kind != ModifyItem || tr.Moves[0].Item.Hits != 1 || a.durable.Items[0].Hits != 2 || b.vitals.HP != 40 {
			t.Fatal(err, tr)
		}
		if _, err = e.BeginWand(r); err == nil {
			t.Fatal("concurrent use")
		}
		receipt := TransferReceipt{ID: tr.ID}
		if !commit {
			if err = e.FinishTransfer(receipt, ChangeAborted); err != nil || b.vitals.HP != 40 || a.durable.Items[0].Hits != 2 {
				t.Fatal(err, b.vitals)
			}
			continue
		}
		if err = e.FinishTransfer(receipt, ChangeCommitted); err != nil || b.vitals.HP != 28 || a.durable.Items[0].Hits != 1 || a.vitals.Mana != 0 {
			t.Fatal(err, b.vitals, a.vitals)
		}
		if err = e.FinishTransfer(receipt, ChangeCommitted); err == nil || b.vitals.HP != 28 {
			t.Fatal("replay", err)
		}
		steps(t, e, 40)
		tr, err = e.BeginWand(r)
		if err != nil || len(tr.Moves) != 1 || tr.Moves[0].Kind != ExpendItem {
			t.Fatal(err, tr)
		}
		hp := b.vitals.HP
		if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil || b.vitals.HP != hp-12 || len(a.durable.Items) != 0 {
			t.Fatal(err, b.vitals)
		}
	}
}

func TestWandSightAndTargetType(t *testing.T) {
	for _, event := range []string{"self", "private", "ambiguous", "missing", "empty", "blocked", "hidden", "departed", "lawful", "stacked"} {
		e, a, b, r := wandFight(t, 3)
		blocked := false
		e.collision = &fakeCollision{solid: func(pos world.Vec3) bool { return blocked && pos.X < 0 }}
		switch event {
		case "self":
			r.Target = 0
		case "private":
			r.Gear = 1
			r.Target = 0
		case "ambiguous":
			r.Gear = 7
		case "empty":
			a.durable.Items[0].Hits = 0
		case "missing":
			r.Item = 9
		case "stacked":
			a.durable.Items[0].Qty = 2
		case "blocked":
			blocked = true
		case "lawful":
			b.durable.Flags = 0
		}
		tr, err := e.BeginWand(r)
		if event != "hidden" && event != "departed" {
			if err == nil || a.change != nil || b.vitals.HP != 40 {
				t.Fatal(event, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(event, err)
		}
		if event == "hidden" {
			blocked = true
		} else if err = e.RemoveEntity(b.id); err != nil {
			t.Fatal(err)
		}
		if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil || b.vitals.HP != 40 || a.durable.Items[0].Hits != 2 {
			t.Fatal(event, err, b.vitals)
		}
	}
}

func TestWandIdentifyOnOwnGear(t *testing.T) {
	var text string
	s := equipmentSpell("identify", 80)
	e, p, b := gearFixture(t, EngineDeps{ItemSpell: func(v int32) (SpellProfile, bool) { return s, v == 4209 }, Notice: func(id EntityID, msg string) { text = msg }})
	p.durable.Items = append(p.durable.Items, PlayerInventoryItemState{ID: 12, ProtoID: 4209, Qty: 1, Slot: "pack", Hits: 1, Enchants: []byte("{}")})
	if _, err := e.BeginWand(WandAction{Actor: p.id, Target: b, Item: 12}); err == nil {
		t.Fatal("world handle")
	}
	steps(t, e, 40)
	tr, err := e.BeginWand(WandAction{Actor: p.id, Gear: 1, Item: 12})
	if err != nil || text != "" {
		t.Fatal(err, text)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil || text == "" {
		t.Fatal(err, text)
	}
}

func TestWandAdmissionHoldsUnlawfulStatus(t *testing.T) {
	for _, outcome := range []ChangeOutcome{ChangeCommitted, ChangeAborted, ChangeUncertain} {
		e, p, b, r := wandFight(t, 4)
		p.durable.Flags = FlagSafetyOff
		b.durable.Flags = 0
		tr, err := e.BeginWand(r)
		if err != nil || tr.Players[0].Durable.Flags&FlagOutlaw == 0 || p.durable.Flags&FlagOutlaw != 0 {
			t.Fatal(err, tr.Players)
		}
		err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, outcome)
		if (outcome == ChangeUncertain) != (err == ErrPlayerRecoveryRequired) || (p.durable.Flags&FlagOutlaw != 0) != (outcome == ChangeCommitted) || (b.vitals.HP < 40) != (outcome == ChangeCommitted) {
			t.Fatal(err, outcome, b.vitals, p.durable.Flags)
		}
	}
}
