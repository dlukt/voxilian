package sim

import "testing"

func gazeProfile() SpellProfile {
	s := restoreProfile("gaze_of_the_basilisk", 127)
	s.Target = "self"
	return s
}

func TestGazeDoesNotCancelCurrentAttack(t *testing.T) {
	for _, tc := range []struct {
		resist  bool
		hitRoll uint64
		applied int
	}{{false, 0, 1}, {false, 99, 0}, {true, 0, 1}} {
		e, a, b := spellPair(t, EngineDeps{}, gazeProfile(), restoreProfile("free_action", 151))
		payNow(t, e, b, b, 127)
		if tc.resist {
			payNow(t, e, a, a, 151)
		}
		e.rng = &scriptRNG{vals: []uint64{0, tc.hitRoll, 0}}
		r, err := e.PlayerAttack(a, b)
		p, _ := e.registry.lookup(a)
		if err != nil || r.Applied != tc.applied || p.heldAt(0) == tc.resist || !tc.resist && p.hold.duration != 17 {
			t.Fatal(tc, r, p.hold, err)
		}
	}
}

func TestGazeOnlyOnCommittedShot(t *testing.T) {
	for _, tc := range []struct {
		outcome ChangeOutcome
		draw    uint64
		held    bool
	}{{ChangeCommitted, 48, false}, {ChangeCommitted, 49, true}, {ChangeAborted, 49, false}} {
		e, a, b, pending := archerPair(t, gazeProfile())
		payNow(t, e, b, b, 127)
		rng := &scriptRNG{vals: []uint64{0, tc.draw, 0, 0}}
		e.rng = rng
		r, err := e.PlayerAttack(a, b)
		if err != nil || !r.Pending || rng.at != 0 {
			t.Fatal(r, err, rng.at)
		}
		if _, err = e.FinishPlayerChange(pending.Token, tc.outcome); err != nil {
			t.Fatal(err)
		}
		p, _ := e.registry.lookup(a)
		v, _, _ := e.PlayerVitalsOf(b)
		if p.heldAt(0) != tc.held || (v.HP < 40) != (tc.outcome == ChangeCommitted) || tc.outcome == ChangeAborted && rng.at != 0 {
			t.Fatal(tc, p.hold, v.HP, rng.at)
		}
	}
}

func TestGazeCreatureContactSkipsRevenants(t *testing.T) {
	for _, flags := range []MobTraits{0, MobRevenant} {
		e, b := casterFixture(t, 0, gazeProfile())
		payNow(t, e, b, b, 127)
		m := creature(13, 1)
		m.Flags = MobAggressive | MobImmobile | flags
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		steps(t, e, 2)
		mob, _ := e.Mob(2)
		v, _, _ := e.PlayerVitalsOf(b)
		if mob.Held != (flags == 0) || v.HP >= 40 {
			t.Fatal(mob, v)
		}
	}
}
