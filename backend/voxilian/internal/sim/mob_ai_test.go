package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestStaggeredMobDecisions(t *testing.T) {
	for _, hz := range []int{1, 20, 30, 120} {
		e := mustEngine(t, hz, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
		proto := creature(2, 0)
		proto.Flags = MobAggressive | MobImmobile
		proto.Spawns[0].Count = 6
		if err := e.InstallPopulation([]MobProfile{proto}); err != nil {
			t.Fatal(err)
		}
		fighter(t, e, 9, world.Vec3{X: 1}, 150, PlayerDurableState{})
		e.Step()
		if got := e.Population().AttackDecisions; got != uint64(1+(6-1)/hz) {
			t.Fatalf("tick rate %d attack burst %d", hz, got)
		}
		steps(t, e, 3*hz-1)
		stats := e.Population()
		if stats.AttackDecisions != 18 || stats.ChaseDecisions != uint64(3*hz*6/((hz*150+999)/1000)) {
			t.Fatalf("tick rate %d %+v", hz, stats)
		}
	}
}
func TestTargetSelectionAndLoss(t *testing.T) {
	var protected bool
	worldFlags := func(p world.Vec3) world.VolumeFlags {
		if protected && p.X > 0 {
			return world.NoMobCombat
		}
		return 0
	}
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: &fakeCollision{flags: worldFlags}})
	m := creature(1, 0)
	m.Flags = MobKarmaAggro | MobSwitch | MobImmobile
	m.Karma = -50
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	fighter(t, e, 11, world.Vec3{X: 1}, 40, PlayerDurableState{Karma: -40})
	right := fighter(t, e, 12, world.Vec3{X: 6}, 40, PlayerDurableState{Karma: 40})
	left := fighter(t, e, 13, world.Vec3{X: -6}, 40, PlayerDurableState{Karma: 40})
	check := func(id EntityID) {
		t.Helper()
		steps(t, e, 3)
		v, err := e.Mob(1)
		if err != nil || v.Target != id || v.Entity.Position.X != 0 {
			t.Fatal(v, err)
		}
	}
	check(right) // tie broken by ID, even across a cell boundary
	protected = true
	check(left)
	if err := e.RemoveEntity(left); err != nil {
		t.Fatal(err)
	}
	check(0)
	protected = false
	check(right)
}
func TestMobStatePolicy(t *testing.T) {
	for _, tt := range []struct {
		name     string
		flags    MobTraits
		distance float64
		want     MobActivity
	}{
		{"neutral", 0, 3, MobWaiting},
		{"chase", MobAggressive, 7, MobPursuing},
		{"normal limit", MobAggressive, 22, MobWaiting},
		{"hyper", MobHyperAggro, 22, MobPursuing},
		{"flee", MobAggressive | MobFlee, 4, MobFleeing},
		{"regroup", MobAggressive | MobRegroup, 4, MobRegrouping},
		{"optimal", MobAggressive | MobOptimalRange, 2, MobFleeing},
		{"contact", MobAggressive, 2, MobFighting},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
			proto := creature(1, 0)
			proto.Flags = tt.flags
			profiles := []MobProfile{proto}
			if tt.flags&MobRegroup != 0 {
				profiles = append(profiles, creature(2, -5))
			}
			if err := e.InstallPopulation(profiles); err != nil {
				t.Fatal(err)
			}
			fighter(t, e, 2, world.Vec3{X: tt.distance}, 40, PlayerDurableState{})
			p, _ := e.registry.lookup(1)
			if tt.flags&(MobFlee|MobRegroup) != 0 {
				p.mob.hp = p.mob.maxHP / 4
			}
			e.Step()
			v, err := e.Mob(1)
			if err != nil || v.Activity != tt.want {
				t.Fatalf("%+v %v", v, err)
			}
		})
	}
}

func TestWizardPriorityRetaliationAndSight(t *testing.T) {
	blocked := true
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: &fakeCollision{solid: func(p world.Vec3) bool { return blocked && p.X > 4 }}})
	m := creature(1, 0)
	m.Flags = MobAggressive | MobWizardKiller | MobSwitch | MobImmobile
	if err := e.InstallPopulation([]MobProfile{m, creature(2, 1)}); err != nil {
		t.Fatal(err)
	}
	closeID := fighter(t, e, 1, world.Vec3{X: 3}, 40, PlayerDurableState{})
	caster := fighter(t, e, 2, world.Vec3{X: 8}, 40, PlayerDurableState{})
	b, _ := e.registry.lookup(caster)
	b.trance = &pendingCast{duration: 100}
	e.Step()
	got, _ := e.Mob(1)
	if got.Target != closeID {
		t.Fatal(got)
	}
	blocked = false
	steps(t, e, 3)
	got, _ = e.Mob(1)
	if got.Target != caster {
		t.Fatal(got)
	}
	neutral, _ := e.registry.lookup(2)
	e.retaliate(neutral, b)
	if neutral.mob.ai.target != caster {
		t.Fatal("neutral never retaliates")
	}
}
