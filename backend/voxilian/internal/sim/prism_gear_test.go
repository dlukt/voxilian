package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func gearCircle(t *testing.T, deps EngineDeps, key string) (*Engine, *entity, EntityID, EntityID, SpellProfile) {
	t.Helper()
	id := uint16(145)
	if key == "blood_inheritance" {
		id = 146
	}
	s := equipmentSpell(key, id)
	s.Drain, s.DrainMS = 1, 1000
	if deps.AutomaticTransfers == nil {
		deps.AutomaticTransfers = func(Transfer) bool { return false }
	}
	e, p, b := gearFixture(t, deps, s)
	d := fighter(t, e, 3, world.Vec3{Z: 1}, 40, PlayerDurableState{Karma: 20, Spells: []PlayerAbilityState{{ID: int32(id), Ability: 70}}})
	if err := e.InstallGround([]GroundObject{prismObject(555, world.Vec3{X: 1}), prismObject(556, world.Vec3{X: -2})}); err != nil {
		t.Fatal(err)
	}
	return e, p, b, d, s
}

func TestGearCircleDeferredRelease(t *testing.T) {
	for _, key := range []string{"bond", "blood_inheritance"} {
		for _, result := range []ChangeOutcome{ChangeAborted, ChangeCommitted, ChangeUncertain} {
			var tr Transfer
			var released, failed []EntityID
			e, p, b, d, s := gearCircle(t, EngineDeps{AutomaticTransfers: func(r Transfer) bool { tr = r; return true }, CombatEvents: func(ev CombatEvent) {
				switch ev.Effect {
				case EffectCastResolved:
					released = append(released, ev.Source)
				case EffectCastFailed:
					failed = append(failed, ev.Source)
				}
			}}, key)
			payEquipment(t, e, p, 1, s.ID)
			payNow(t, e, b, 0, s.ID)
			payNow(t, e, d, d, s.ID)
			r := e.rituals[4]
			if r == nil || len(r.members) != 3 || len(e.rituals) != 1 || tr.ID != 0 {
				t.Fatal("failed to gather", key, r)
			}
			r.charge = s.ritualGoal() - 1
			steps(t, e, 20)
			if len(e.rituals) != 0 || len(e.ground.claims) != 0 || len(tr.Players) != 1 || len(tr.Moves) != 1 || tr.Moves[0].Kind != ModifyItem || tr.Moves[0].Item.ID != 1 || tr.Players[0].Entity.ID != p.id {
				t.Fatal("proposal", tr)
			}
			if len(failed)+len(released) != 0 || string(p.durable.Items[0].Enchants) != "{}" {
				t.Fatal("published before commit")
			}
			err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, result)
			if (err != nil) != (result == ChangeUncertain) {
				t.Fatal(result, err)
			}
			if result == ChangeCommitted {
				if len(released) != 3 || released[0] != p.id || released[1] != b || released[2] != d || len(failed) > 0 || string(p.durable.Items[0].Enchants) == "{}" {
					t.Fatal(result, released, failed)
				}
				if p.durable.Items[0].bonded() != (key == "bond") {
					t.Fatal("wrong effect")
				}
			} else if len(released) > 0 || result == ChangeAborted && len(failed) != 3 || string(p.durable.Items[0].Enchants) != "{}" {
				t.Fatal("false release", result, released, failed)
			}
			if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err == nil {
				t.Fatal("replayed success")
			}
		}
	}
}

func TestGearCircleInterruptAndStaleItem(t *testing.T) {
	for _, which := range []string{"unowned", "departed", "damaged", "queue full"} {
		calls := 0
		e, p, b, d, s := gearCircle(t, EngineDeps{AutomaticTransfers: func(Transfer) bool { calls++; return false }}, "bond")
		if _, err := e.BeginCast(b, 0, s.ID); err == nil {
			t.Fatal("helper before leader")
		}
		if _, err := e.BeginCastItem(d, 1, s.ID); err == nil {
			t.Fatal("foreign handle")
		}
		steps(t, e, 40)
		payEquipment(t, e, p, 1, s.ID)
		payNow(t, e, b, 0, s.ID)
		payNow(t, e, d, 0, s.ID)
		r := e.rituals[4]
		r.charge = s.ritualGoal()
		switch which {
		case "unowned":
			p.durable.Items[0].ID = 50
		case "damaged":
			_, _, _ = e.PlayerLoseHealth(p.id, 1, false)
		case "departed":
			if err := e.RemoveEntity(p.id); err != nil {
				t.Fatal(err)
			}
		}
		e.Step()
		if len(e.rituals) != 0 || len(e.ground.claims) != 0 || e.channel(b) != nil || e.channel(d) != nil || p.change != nil || len(e.transfers) != 0 || (calls == 1) != (which == "queue full") {
			t.Fatal(which, calls)
		}
	}
}

func TestHelperCannotJoinReplacementCircle(t *testing.T) {
	e, p, b, d, s := gearCircle(t, EngineDeps{}, "bond")
	payEquipment(t, e, p, 1, s.ID)
	helper, err := e.BeginCast(b, 0, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.stopChannel(p.id)
	other, _ := e.registry.lookup(d)
	it := gearItem(1, "pack")
	it.ID = 20
	other.durable.Items = []PlayerInventoryItemState{it}
	payEquipment(t, e, other, 20, s.ID)
	if _, err := e.FinishPlayerChange(helper.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if e.channel(b) != nil || other.vitals.Mana == 20 || e.channel(d) == nil {
		t.Fatal("rebound to another leader")
	}
}
