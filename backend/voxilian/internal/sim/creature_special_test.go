package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestGuardInitiatesOnlyAgainstMurderers(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
	guard := creature(1031, 0)
	guard.Flags = MobGuard | MobImmobile
	if err := e.InstallPopulation([]MobProfile{guard}); err != nil {
		t.Fatal(err)
	}
	outlaw := fighter(t, e, 1, world.Vec3{X: 1}, 40, PlayerDurableState{Flags: FlagOutlaw})
	e.Step()
	mob, _ := e.Mob(1)
	if mob.Target != 0 {
		t.Fatal(mob)
	}
	killer := fighter(t, e, 2, world.Vec3{X: -3}, 40, PlayerDurableState{Flags: FlagMurderer})
	steps(t, e, 3)
	mob, _ = e.Mob(1)
	if mob.Target != killer {
		t.Fatal(mob)
	}
	if err := e.RemoveEntity(killer); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 3)
	if _, err := e.PlayerAttack(outlaw, 1); err != nil {
		t.Fatal(err)
	}
	mob, _ = e.Mob(1)
	if mob.Target != outlaw {
		t.Fatal(mob)
	}
}

func TestRevenantDrainsVigorOnAttempt(t *testing.T) {
	for _, tc := range []struct {
		proc, hit uint64
		vigor, hp int
	}{{0, 99, 66, 40}, {1, 0, 73, 39}, {9, 0, 73, 39}} {
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
		m := creature(1050, -1)
		m.Flags = MobRevenant | MobAggressive | MobImmobile
		m.MinDamage, m.MaxDamage = 1, 1
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		a := fighter(t, e, 3, world.Vec3{}, 40, PlayerDurableState{})
		if _, err := e.PlayerApplyExertion(a, 270000, false); err != nil {
			t.Fatal(err)
		}
		e.rng = &scriptRNG{vals: []uint64{tc.proc, tc.hit, 0}}
		e.Step()
		v, _, _ := e.PlayerVitalsOf(a)
		if v.Vigor != tc.vigor || v.HP != tc.hp || (v.Exertion == 3000) != (tc.proc == 0) {
			t.Fatal(tc, v)
		}
	}
}
