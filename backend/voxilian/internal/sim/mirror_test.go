package sim

import "testing"

func TestMirroredCombatUsesTheOriginalLiveMelee(t *testing.T) {
	e, a, b := spellPair(t, EngineDeps{Equipment: testEquipment})
	m := creature(1049, 0)
	m.Spawns, m.Flags = nil, MobIllusion
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Items = []PlayerInventoryItemState{gearItem(1, "hand")}
	p.durable.Skills = []PlayerAbilityState{{ID: 421, Ability: 50}, {ID: 452, Ability: 60}}
	copy, err := e.spawnSummon(p, summonSpec{kind: "reflection", proto: m.ID, position: p.position, original: a, health: 9})
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.Mob(copy.id)
	if err != nil || v.MaxHP != 9 || v.Offense != 505 || v.Defense != 140 || copy.look(0).Override.Kind != KindPlayer {
		t.Fatal(v, err)
	}
	before := q.vitals.HP
	p.recordFight(q.id, dealtDamage)
	steps(t, e, 20)
	if q.vitals.HP >= before || p.hasSwung || p.durable.Items[0].Hits != 10 {
		t.Fatal(q.vitals, p.hasSwung, p.durable.Items)
	}
	p.durable.Items[0].Slot = "pack"
	v, _ = e.Mob(copy.id)
	if v.Offense != 160 {
		t.Fatal("stale weapon", v)
	}
}

func TestReflectionWaitsForOwnerCommitBeforeDrain(t *testing.T) {
	e, a, _ := spellPair(t, EngineDeps{})
	m := creature(1049, 0)
	m.Spawns = nil
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(a)
	p.vitals.Mana = 1
	copy, err := e.spawnSummon(p, summonSpec{kind: "reflection", proto: m.ID, position: p.position, original: a, health: 1})
	if err != nil {
		t.Fatal(err)
	}
	steps(t, e, 159)
	if p.vitals.Mana != 1 {
		t.Fatal(p.vitals)
	}
	ch, err := p.holdChange(p.view(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	steps(t, e, 3)
	if p.vitals.Mana != 1 {
		t.Fatal(p.vitals)
	}
	if _, err = e.FinishPlayerChange(ch.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if p.vitals.Mana != 0 {
		t.Fatal("missing debit", p.vitals)
	}
	steps(t, e, 160)
	if _, err = e.Mob(copy.id); err == nil {
		t.Fatal("unpaid reflection survived")
	}
}
