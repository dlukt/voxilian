package sim

import "testing"

func TestItemAttackRawEvenOnReflection(t *testing.T) {
	for _, reflect := range []bool{false, true} {
		sp := harmfulProfile("attack", 1, "combatant")
		sp.Min, sp.Max, sp.Damage = 12, 18, ResistSpellShock
		e, p, q := spellPair(t, EngineDeps{}, sp)
		a, _ := e.registry.lookup(p)
		b, _ := e.registry.lookup(q)
		a.runtimeInputs.ManaFocusPower = 80
		if reflect {
			b.conditions = map[string]*timedSpell{"deflect": {duration: 75, amount: 90}}
		}
		rng := d100Rolls(1, 1, 1)
		e.rng = rng
		e.startPaidCast(a, &pendingCast{origin: OriginItem, spell: sp, target: q, power: 25, success: true})
		if !reflect && (a.vitals.HP != 40 || b.vitals.HP != 28 || rng.at != 1) || reflect && (a.vitals.HP != 28 || b.vitals.HP != 40 || rng.at != 2) {
			t.Fatal(reflect, a.vitals, b.vitals, rng.at)
		}
	}
}

func TestItemQuakeMaximumSelfDamage(t *testing.T) {
	sp := harmfulProfile("earthquake", 14, "room")
	sp.Range = 20
	e, p, q := spellPair(t, EngineDeps{}, sp)
	a, _ := e.registry.lookup(p)
	b, _ := e.registry.lookup(q)
	rng := d100Rolls(1, 1)
	e.rng = rng
	e.startPaidCast(a, &pendingCast{origin: OriginItem, spell: sp, target: p, power: 35, success: true})
	if a.vitals.HP != 22 || b.vitals.HP != 30 || rng.at != 1 {
		t.Fatal(a.vitals, b.vitals, rng.at)
	}
}

func TestItemReleasesCannotTrainOrTriggerSchoolBane(t *testing.T) {
	s := healingSpell()
	e, p, b := spellPair(t, EngineDeps{}, s)
	a, _ := e.registry.lookup(p)
	q, _ := e.registry.lookup(b)
	a.durable.Advancement = []byte("{}")
	a.vitals.HP = 20
	if _, err := e.startArea(q, &pendingCast{spell: harmfulProfile("shalillebane", 118, "room"), power: 80}, 5000); err != nil {
		t.Fatal(err)
	}
	practice := 0
	e.progression = testTraining(func(PlayerChange) bool { practice++; return false })
	item := &pendingCast{origin: OriginItem, spell: s, target: p, power: 48, success: true}
	e.startPaidCast(a, item)
	if a.vitals.HP <= 20 || practice != 0 {
		t.Fatal(a.vitals, practice)
	}
	hp := a.vitals.HP
	e.finishRelease(a, item, true)
	if a.vitals.HP != hp || practice != 0 {
		t.Fatal(a.vitals, practice)
	}
	item.origin = OriginPlayer
	e.finishRelease(a, item, true)
	if a.vitals.HP >= hp || practice != 1 {
		t.Fatal("missing learned feedback", a.vitals, practice)
	}
}
