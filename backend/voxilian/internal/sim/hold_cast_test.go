package sim

import (
	"errors"
	"testing"
)

func TestHoldCastAndFreeActionThreshold(t *testing.T) {
	for _, tc := range []struct {
		resist bool
		roll   uint64
		ticks  uint32
	}{{false, 0, 37}, {true, 3, 0}, {true, 4, 31}} {
		h := harmfulProfile("hold", 47, "combatant")
		ward := restoreProfile("free_action", 151)
		e, a, b := spellPair(t, EngineDeps{}, h, ward)
		if tc.resist {
			payNow(t, e, b, b, ward.ID)
		}
		rng := &scriptRNG{vals: []uint64{0, 0, tc.roll}}
		e.rng = rng
		payNow(t, e, a, b, 47)
		p, _ := e.registry.lookup(b)
		if tc.ticks == 0 {
			if p.hold != nil || rng.at != 3 {
				t.Fatal(p.hold, rng.at)
			}
			continue
		}
		if p.hold == nil || p.hold.duration != tc.ticks || (rng.at == 3) != tc.resist {
			t.Fatal(tc, p.hold, rng.at)
		}
		steps(t, e, int(tc.ticks)-1)
		if !p.heldAt(e.CurrentTick()) {
			t.Fatal("early release")
		}
		e.Step()
		if p.heldAt(e.CurrentTick()) {
			t.Fatal("late release")
		}
	}
}
func TestHoldCombatantEligibility(t *testing.T) {
	for _, tc := range []struct {
		flags MobTraits
		held  bool
	}{{MobRevenant, false}, {MobIncorporeal, true}, {0, true}} {
		s := harmfulProfile("hold", 47, "combatant")
		e, a := casterFixture(t, 0, s)
		m := creature(10, 1)
		m.Flags = MobAggressive | MobImmobile | tc.flags
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		if !tc.held {
			if _, err := e.BeginCast(a, 2, s.ID); !errors.Is(err, ErrActionDenied) {
				t.Fatal(err)
			}
			continue
		}
		payNow(t, e, a, 2, 47)
		steps(t, e, 36)
		mob, _ := e.Mob(2)
		v, _, _ := e.PlayerVitalsOf(a)
		if !mob.Held || v.HP != 40 {
			t.Fatal(mob, v)
		}
		e.Step()
		mob, _ = e.Mob(2)
		v, _, _ = e.PlayerVitalsOf(a)
		if mob.Held || v.HP >= 40 {
			t.Fatal(mob, v)
		}
	}
}
func TestCreatureHoldCannotRefresh(t *testing.T) {
	s := harmfulProfile("hold", 47, "combatant")
	e, a := casterFixture(t, 0, s)
	m := creature(10, 1)
	m.Flags = MobAggressive | MobImmobile
	m.Spells = []MobSpell{{47, 100}}
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 22)
	p, _ := e.registry.lookup(a)
	if p.hold == nil || p.hold.start != 2 || p.hold.duration != 50 || p.vitals.HP == 40 {
		t.Fatal(p.hold, p.vitals)
	}
}
