package sim

import "testing"

func TestInheritedEquipProficiency(t *testing.T) {
	for _, kind := range []string{"vampirism", "blinding", "paralysis"} {
		e, p, _ := gearFixture(t, EngineDeps{})
		item := &p.durable.Items[0]
		item.Enchants = []byte(`{"inheritance":"` + kind + `"}`)
		r := ItemAction{Kind: EquipItem, Actor: p.id, Item: item.ID}
		if _, err := e.planItemAction(r); err != nil {
			t.Fatal("unequip", err)
		}
		item.Slot = "pack"
		p.durable.Skills = []PlayerAbilityState{{ID: 452, Ability: 49}}
		if _, err := e.planItemAction(r); err == nil {
			t.Fatal("proficiency 49", kind)
		}
		p.durable.Skills[0].Ability = 50
		if _, err := e.planItemAction(r); err != nil {
			t.Fatal("proficiency 50", err)
		}
	}
}

func inheritedFight(t *testing.T, kind string, mob bool) (*Engine, *entity, *entity) {
	t.Helper()
	var creatureID EntityID
	e, p, other := gearFixture(t, EngineDeps{WorldEvents: func(ev WorldEvent) { creatureID = ev.Entity }})
	p.durable.Items[0].Enchants = []byte(`{"inheritance":"` + kind + `","damage":7}`)
	p.durable.Skills = []PlayerAbilityState{{ID: 452, Ability: 80}}
	p.vitals.HP = 20
	if mob {
		if err := e.InstallPopulation([]MobProfile{creature(37, 1)}); err != nil {
			t.Fatal(err)
		}
		other = creatureID
	}
	q, err := e.registry.lookup(other)
	if err != nil {
		t.Fatal(err)
	}
	return e, p, q
}

func TestInheritedWeaponOnLandedSwing(t *testing.T) {
	for _, mob := range []bool{false, true} {
		for _, tc := range []struct {
			kind string
			roll int
			want bool
		}{
			{"vampirism", 10, true}, {"vampirism", 11, false},
			{"blinding", 14, true}, {"blinding", 15, false},
			{"paralysis", 15, true}, {"paralysis", 16, false},
		} {
			e, a, b := inheritedFight(t, tc.kind, mob)
			e.rng = d100Rolls(1, 5, tc.roll, 1)
			out, err := e.PlayerAttack(a.id, b.id)
			if err != nil || !out.Hit.Landed || out.Raw <= 8 || out.Killed {
				t.Fatal(err, out)
			}
			var did bool
			switch tc.kind {
			case "vampirism":
				did = a.vitals.HP == 28
			case "blinding":
				v := b.condition("blind", e.CurrentTick())
				did = v != nil && v.power == 50 && v.source == a.id
			case "paralysis":
				did = b.heldAt(e.CurrentTick()) && b.hold.duration == 60 && b.hold.source == a.id
			}
			if did != tc.want {
				t.Fatal(mob, tc, a.vitals, b.hold, b.conditions, out)
			}
		}
	}
}

func TestInheritedWeaponMissAndCounters(t *testing.T) {
	for _, kind := range []string{"vampirism", "blinding", "paralysis"} {
		e, a, b := inheritedFight(t, kind, false)
		rng := d100Rolls(100, 1)
		e.rng = rng
		out, err := e.PlayerAttack(a.id, b.id)
		if err != nil || out.Hit.Landed || a.vitals.HP != 20 || b.blinded(0) || b.heldAt(0) || rng.at != 1 {
			t.Fatal(err, out, rng.at)
		}
	}
	for kind, ward := range map[string]string{"blinding": "eagle_eyes", "paralysis": "free_action"} {
		e, a, b := inheritedFight(t, kind, false)
		b.conditions = map[string]*timedSpell{ward: {duration: 100, amount: 80}}
		if _, err := e.PlayerAttack(a.id, b.id); err != nil || b.heldAt(0) || b.blinded(0) {
			t.Fatal(err, kind)
		}
		delete(b.conditions, ward)
		a.hasSwung = false
		if _, err := e.PlayerAttack(a.id, b.id); err != nil || !b.heldAt(0) && !b.blinded(0) {
			t.Fatal(err, kind)
		}
		previous, blind := b.hold, b.conditions["blind"]
		a.hasSwung = false
		b.vitals.HP = 40
		if _, err := e.PlayerAttack(a.id, b.id); err != nil || b.hold != previous || b.conditions["blind"] != blind {
			t.Fatal("refreshed", err, kind)
		}
	}
}
