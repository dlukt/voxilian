package sim

import "testing"

func TestBaitIdleAndOccupiedThresholds(t *testing.T) {
	for _, tc := range []struct {
		occupied bool
		draw     uint64
		accept   bool
	}{
		{false, 43, true}, {false, 44, false}, {true, 33, true}, {true, 34, false},
	} {
		s := fieldProfile("bait", 115)
		s.School = 5
		e, a, b := spellPair(t, EngineDeps{}, s)
		m := creature(13, 2)
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		p, _ := e.registry.lookup(3)
		if tc.occupied {
			p.mob.ai.target = b
		}
		e.rng = &scriptRNG{vals: []uint64{0, tc.draw}}
		payNow(t, e, a, a, 115)
		if (p.mob.ai.target == a) != tc.accept {
			t.Fatal(tc, p.mob.ai)
		}
	}
}

func TestHolySymbolTurnsOnlyUndeadAndExpires(t *testing.T) {
	for _, tc := range []struct {
		draw         uint64
		target, flee bool
	}{
		{69, true, true}, {70, false, false}, {95, false, false}, {96, true, false},
	} {
		e, a, b := spellPair(t, EngineDeps{}, fieldProfile("holy_symbol", 132))
		live, dead := creature(13, 1), creature(14, 2)
		dead.Flags = MobUndead
		if err := e.InstallPopulation([]MobProfile{live, dead}); err != nil {
			t.Fatal(err)
		}
		p, _ := e.registry.lookup(a)
		other, _ := e.registry.lookup(b)
		m, _ := e.registry.lookup(4)
		normal, _ := e.registry.lookup(3)
		e.rng = &scriptRNG{vals: []uint64{0, tc.draw}}
		payNow(t, e, a, a, 132)
		if (m.mob.ai.target == a) != tc.target || normal.mob.ai.target != 0 {
			t.Fatal(tc, m.mob.ai, normal.mob.ai)
		}
		if action, _ := e.combatGoal(m, other); action == MobFleeing {
			t.Fatal("unrelated player")
		}
		if action, _ := e.combatGoal(m, p); (action == MobFleeing) != tc.flee {
			t.Fatal(tc, action)
		}
		if tc.flee {
			steps(t, e, 5)
			if m.position.X <= 2 || m.mob.ai.activity != MobFleeing || p.vitals.HP != 40 {
				t.Fatal(m.position, m.mob.ai, p.vitals)
			}
			e.elapsedTicks = 2700
			if goal, _ := e.combatGoal(m, p); goal == MobFleeing {
				t.Fatal("fear survived expiry")
			}
		}
	}
}
