package sim

import (
	"errors"
	"testing"
)

func TestJigProtectsOccupantsAndRestoresHands(t *testing.T) {
	var events []CombatEvent
	s := songProfile("jig", 137, 10)
	e, a, b := spellPair(t, EngineDeps{Equipment: testEquipment, CombatEvents: func(ev CombatEvent) { events = append(events, ev) }}, s)
	src, _ := e.registry.lookup(a)
	p, _ := e.registry.lookup(b)
	src.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1), gearItem(1, "hand")}
	src.durable.Items[0].ID = 50
	p.durable.Items = []PlayerInventoryItemState{gearItem(1, "hand"), gearItem(2, "offhand"), gearItem(3, "chest")}
	m := creature(13, -2)
	m.Flags = MobAggressive | MobImmobile
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, a, s.ID)
	steps(t, e, 4)
	if len(events) != 3 || events[2].Source != a || events[2].Target != b || events[2].Spell != 137 || events[2].Effect != EffectCastResolved {
		t.Fatal(events)
	}
	own, err := e.loadout(src)
	if err != nil || !own.armed {
		t.Fatal(own, err)
	}
	load, err := e.loadout(p)
	if err != nil || load.armed || load.shield || len(load.defense) != 1 {
		t.Fatal(load, err)
	}
	if _, err = e.PlayerAttack(b, 3); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	if _, err = e.BeginItemUse(b, 1, false); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	if _, err = e.BeginItemAction(ItemAction{Kind: EquipItem, Actor: b, Item: 1}); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	if err = e.PlayerStartResting(a); err != nil {
		t.Fatal(err)
	}
	load, err = e.loadout(p)
	if err != nil || !load.armed || !load.shield || p.durable.Items[0].Slot != "hand" || p.durable.Items[1].Slot != "offhand" {
		t.Fatal(load, p.durable.Items, err)
	}
	if _, err = e.BeginItemUse(b, 1, false); !errors.Is(err, ErrEquipmentUse) {
		t.Fatal(err)
	}
	steps(t, e, 20)
	if p.vitals.HP == 40 {
		t.Fatal("creature aggression not restored")
	}
}
