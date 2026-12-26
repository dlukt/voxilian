package sim

import (
	"errors"
	"testing"
)

func TestBlindAndDazzleWithEagleEyes(t *testing.T) {
	for _, tc := range []struct {
		effect  string
		id      uint16
		ward    bool
		roll    uint64
		seconds int
	}{
		{"blind", 46, false, 0, 6}, {"blind", 46, true, 2, 0}, {"blind", 46, true, 3, 5},
		{"dazzle", 161, false, 0, 8}, {"dazzle", 161, true, 4, 0}, {"dazzle", 161, true, 5, 7},
	} {
		s := harmfulProfile(tc.effect, tc.id, "combatant")
		eyes := restoreProfile("eagle_eyes", 162)
		e, a, b := spellPair(t, EngineDeps{}, s, eyes)
		if tc.ward {
			payNow(t, e, b, b, 162)
		}
		p, _ := e.registry.lookup(b)
		p.durable.Karma = -80
		e.rng = &scriptRNG{vals: []uint64{0, tc.roll}}
		if s.Effect == "blind" {
			e.rng = &scriptRNG{vals: []uint64{0, 0, tc.roll}}
		}
		payNow(t, e, a, b, s.ID)
		x := p.condition(s.Effect, 0)
		if tc.seconds == 0 {
			if x != nil || p.cannotAttack(0) {
				t.Fatal(tc, x)
			}
			continue
		}
		if x == nil || x.duration != uint32(20*tc.seconds) {
			t.Fatal(tc, x)
		}
		if _, err := e.PlayerAttack(b, a); !errors.Is(err, ErrActionDenied) {
			t.Fatal(err)
		}
		if _, err := e.BeginCast(b, a, tc.id); !errors.Is(err, ErrActionDenied) {
			t.Fatal(err)
		}
		start := p.position
		if _, err := e.SubmitMove(b, MoveIntent{InputSeq: 1, HeldDirs: MoveDirForward}); err != nil {
			t.Fatal(err)
		}
		e.Step()
		if p.position == start {
			t.Fatal("movement disabled")
		}
		if _, err := e.SubmitMove(b, MoveIntent{InputSeq: 2}); err != nil {
			t.Fatal(err)
		}
		steps(t, e, tc.seconds*20-1)
		if _, err := e.PlayerAttack(b, a); err != nil {
			t.Fatal(err)
		}
	}
}
func TestBlindCreatureAbandonsTarget(t *testing.T) {
	for _, effect := range []string{"blind", "dazzle"} {
		s := harmfulProfile(effect, 46, "combatant")
		e, a := casterFixture(t, 0, s)
		m := creature(13, 1)
		m.Flags = MobAggressive | MobImmobile
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		steps(t, e, 2)
		before, _, _ := e.PlayerVitalsOf(a)
		payNow(t, e, a, 2, s.ID)
		steps(t, e, 55)
		mob, _ := e.Mob(2)
		after, _, _ := e.PlayerVitalsOf(a)
		if mob.Target != 0 || before.HP != after.HP {
			t.Fatal(effect, mob, before, after)
		}
		steps(t, e, 90)
		after, _, _ = e.PlayerVitalsOf(a)
		if before.HP <= after.HP {
			t.Fatal(effect, "failed to resume", before, after)
		}
	}
}

func TestOnlyAppliedBlindInterruptsTrance(t *testing.T) {
	for _, resisted := range []bool{false, true} {
		blind := harmfulProfile("blind", 46, "combatant")
		eyes := restoreProfile("eagle_eyes", 162)
		cast := restoreProfile("deflect", 138)
		cast.CastMS = 5000
		e, a, b := spellPair(t, EngineDeps{}, blind, eyes, cast)
		if resisted {
			payNow(t, e, b, b, 162)
			steps(t, e, 40)
		}
		plan, err := e.BeginCast(b, b, 138)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		payNow(t, e, a, b, 46)
		p, _ := e.registry.lookup(b)
		if (p.trance != nil) != resisted {
			t.Fatal(resisted, p.trance)
		}
		steps(t, e, int(plan.TranceTicks))
		if (p.condition("deflect", e.CurrentTick()) != nil) != resisted {
			t.Fatal(resisted, p.conditions)
		}
	}
}
