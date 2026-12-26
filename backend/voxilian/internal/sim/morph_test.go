package sim

import "testing"

func TestMorphHealthNeverLeaksIntoSaves(t *testing.T) {
	for _, tc := range []struct{ level, want int }{{1, 20}, {100, 89}} {
		form := formProfile("morph", 104)
		e, a, _ := spellPair(t, EngineDeps{}, form)
		p, _ := e.registry.lookup(a)
		m := formBeast(7, "rat", tc.level)
		if err := e.applyMorph(p, &pendingCast{spell: form, power: 99}, &m); err != nil {
			t.Fatal(err)
		}
		if p.vitals.MaxHP != tc.want || p.vitals.BaseMaxHP != 40 || p.vitals.HP != 40 {
			t.Fatal(p.vitals)
		}
		if v := p.view().Status.DurableVitals(); v.MaxHP != 40 || v.HP != 40 {
			t.Fatal(v)
		}
		v, _, err := e.PlayerAdjustMaxHP(a, 2)
		if err != nil || v.MaxHP != tc.want+2 {
			t.Fatal(v, err)
		}
		if v = p.view().Status.DurableVitals(); v.MaxHP != 42 {
			t.Fatal(v)
		}
		e.endCondition(p, "morph", 0)
		if p.vitals.MaxHP != 42 || p.vitals.HP != 40 {
			t.Fatal(p.vitals)
		}
	}
}
func TestMorphDeathRestoresMaxHPBeforeCapture(t *testing.T) {
	var r *fakeDeathReservation
	form := formProfile("morph", 104)
	e, a, b := spellPair(t, EngineDeps{DeathRuntime: fatalTestRuntime(&r)}, form)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	m := formBeast(7, "rat", 1)
	if err := e.applyMorph(q, &pendingCast{spell: form, power: 99}, &m); err != nil {
		t.Fatal(err)
	}
	r = newFakeReservation(e, b)
	if result, err := e.damagePlayer(p, q, 40, 0, false); err != nil || !result.Killed {
		t.Fatal(result, err)
	}
	if r.gotCapture.Vitals.MaxHP != 40 {
		t.Fatal(r.gotCapture.Vitals)
	}
	if _, _, err := e.PlayerAcceptImmediateDeathCompletion(fatalTestCompletion(r)); err != nil || q.vitals.MaxHP != 40 || q.conditions["morph"] != nil {
		t.Fatal(q.vitals, err)
	}
}

func TestMorphCombatSuppressesGearAndChangesMelee(t *testing.T) {
	s := formProfile("morph", 104)
	gear := func(id int32) (Equipment, bool) {
		if id == 2406 {
			return testEquipment(2)
		}
		return testEquipment(id)
	}
	e, a, b := spellPair(t, EngineDeps{Equipment: gear}, s)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Items = []PlayerInventoryItemState{gearItem(1, "hand"), gearItem(2406, "offhand"), gearItem(3, "chest")}
	p.durable.Flags = 0
	beast := formBeast(7, "beast", 60)
	beast.MinDamage, beast.MaxDamage = 8, 10
	beast.Resists = []ResistanceEntry{{Tag: ResistWeaponBludgeon, Value: 60}}
	beast.Exposures = []Exposure{{Kind: "palsy", OneIn: 1, Seconds: 5, Amount: 3}}
	if err := e.applyMorph(p, &pendingCast{spell: s, power: 50}, &beast); err != nil {
		t.Fatal(err)
	}
	l, err := e.loadout(p)
	if err != nil || l.armed || !l.shield || len(l.resists) != 1 || l.resists[0].Value != 60 {
		t.Fatal(l, err)
	}
	if _, err = e.BeginItemAction(ItemAction{Kind: EquipItem, Actor: a, Item: 1}); err == nil {
		t.Fatal("gear enabled during morph")
	}
	result, err := e.PlayerAttack(a, b)
	if err != nil || result.Offense != 420 || result.Raw != 8 || result.Proficiency != 0 || q.combat.Might != 27 {
		t.Fatal(result, q.combat, err)
	}
	result, err = e.PlayerAttack(b, a)
	if err != nil || result.Defense != 420 || result.Unlawful {
		t.Fatal(result, err)
	}
	e.endCondition(p, "morph", 0)
	l, err = e.loadout(p)
	if err != nil || !l.armed || !l.shield || len(l.resists) != 1 || l.resists[0].Value != 25 {
		t.Fatal(l, err)
	}
}
