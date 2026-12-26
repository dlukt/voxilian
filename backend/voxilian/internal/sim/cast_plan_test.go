package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func casterFixture(t *testing.T, roll uint64, p SpellProfile, items ...PlayerInventoryItemState) (*Engine, EntityID) {
	t.Helper()
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{vals: []uint64{roll}}, Clock: newManualClock(), Spells: func(id uint16) (SpellProfile, bool) { return p, id == p.ID }, Equipment: func(id int32) (Equipment, bool) {
		if id == 999 {
			return Equipment{Slot: "ring", Kind: EquipArmor, ReagentRing: true}, true
		}
		return testEquipment(id)
	}})
	caster := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Karma: 20, Spells: []PlayerAbilityState{{ID: int32(p.ID), Ability: 80}}, Items: items})
	return e, caster
}

func healingSpell() SpellProfile {
	return SpellProfile{ID: 2, School: 1, Level: 1, Mana: 6, Exertion: 2, CastMS: 600, Range: 10, Effect: "heal", Min: 1, Max: 5, Reagents: []ReagentCost{{ProtoID: 4, Qty: 3}, {ProtoID: 5, Qty: 1}}}
}

func reagentStack(id int64, proto, qty int32) PlayerInventoryItemState {
	return PlayerInventoryItemState{ID: id, ProtoID: proto, Qty: qty, Slot: "pack", Enchants: []byte("{}")}
}

func TestSpellPreflightOrderingAndDebit(t *testing.T) {
	p := healingSpell()
	e, id := casterFixture(t, 0, p, reagentStack(8, 4, 4), reagentStack(3, 5, 1), reagentStack(2, 4, 1))
	if err := e.PlayerStartResting(id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.BeginCast(id, 0, 2); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("resting cast: %v", err)
	}
	if err := e.PlayerStopResting(id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.BeginCast(id, 0, 99); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	v, _, _ := e.PlayerVitalsOf(id)
	plan, err := e.BeginCast(id, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	// Power 80/2 + 20/10. 600*108/100 = 648ms at 20Hz -> 13 ticks.
	if plan.Power != 42 || plan.TranceTicks != 13 || !plan.Payment.BeginTrance || !plan.Roll.Success || plan.Payment.ManaCharge != 5 || plan.Payment.ExertionCharge != 20000 {
		t.Fatalf("plan %+v", plan)
	}
	c := plan.Change
	if c.After.Status.Vitals.Mana != v.Mana-5 || len(c.Debits) != 3 || c.Debits[0].ItemID != 2 || c.Debits[1].ItemID != 3 || c.Debits[2].ItemID != 8 || c.Debits[2].Amount != 2 || len(c.After.Durable.Items) != 1 || c.After.Durable.Items[0].Qty != 2 {
		t.Fatalf("change %+v", c)
	}
	if _, err := e.BeginCast(id, 0, 2); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if got, _, _ := e.PlayerVitalsOf(id); got != v {
		t.Fatal("cast published before commit")
	}
	if _, err := e.FinishPlayerChange(c.Token, ChangeAborted); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 39)
	if _, err := e.BeginCast(id, 0, 2); !errors.Is(err, ErrCombatCooldown) {
		t.Fatal(err)
	}
	e.Step()
	if _, err := e.BeginCast(id, 0, 2); err != nil {
		t.Fatal(err)
	}
}
func TestSpellRejectionAndHalfCost(t *testing.T) {
	p := healingSpell()
	e, id := casterFixture(t, 99, p, reagentStack(4, 4, 2))
	if _, err := e.BeginCast(id, 0, 2); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("missing reagents: %v", err)
	}
	if _, err := e.BeginCast(id, 0, 2); !errors.Is(err, ErrCombatCooldown) {
		t.Fatalf("missing reagent must arm: %v", err)
	}
	e, id = casterFixture(t, 99, p, reagentStack(4, 4, 3), reagentStack(5, 5, 1))
	plan, err := e.BeginCast(id, 0, 2)
	if err != nil || plan.Roll.Success || plan.Payment.ManaCharge != 2 || plan.Payment.ExertionCharge != 10000 || len(plan.Change.Debits) != 0 || plan.TranceTicks != 0 {
		t.Fatalf("failed roll %+v %v", plan, err)
	}
	ring := reagentStack(12, 999, 2)
	ring.Slot = "ring"
	e, id = casterFixture(t, 99, p, ring, reagentStack(4, 4, 2))
	plan, err = e.BeginCast(id, 0, 2)
	if err != nil || !plan.Roll.Success || !plan.Payment.SubstituteConsumed || len(plan.Change.Debits) != 1 || plan.Change.Debits[0].ItemID != 12 || plan.Change.Debits[0].Amount != 1 {
		t.Fatalf("ring substitution %+v %v", plan, err)
	}
	p.School = 2
	e, id = casterFixture(t, 0, p, ring)
	if _, err := e.BeginCast(id, 0, 2); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("positive karma Qor: %v", err)
	}
}
