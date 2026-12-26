package sim

import (
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func exposedPlayer(t *testing.T, rolls []uint64, flag world.VolumeFlags, exposures ...Exposure) (*Engine, EntityID) {
	t.Helper()
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{vals: rolls}, Clock: newManualClock()})
	m := creature(10, -1)
	m.Flags = MobAggressive | MobImmobile
	m.MinDamage, m.MaxDamage, m.Spawns[0].Respawn = 1, 1, 86400
	m.Exposures = exposures
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	b := fighter(t, e, 2, world.Vec3{}, 40, PlayerDurableState{})
	e.Step()
	if err := e.RemoveEntity(1); err != nil {
		t.Fatal(err)
	}
	if flag != 0 {
		e.collision = conditionGround(flag)
	}
	return e, b
}

type conditionGround world.VolumeFlags

func (conditionGround) SolidAt(world.Vec3) bool                      { return false }
func (g conditionGround) VolumeFlagsAt(world.Vec3) world.VolumeFlags { return world.VolumeFlags(g) }

func TestPoisonContactCadence(t *testing.T) {
	for _, tc := range []struct {
		name             string
		rolls            []uint64
		flags            world.VolumeFlags
		vigor, hp, pulse int
	}{
		{"hit", nil, 0, 80, 39, 2},
		{"miss", []uint64{0, 99}, 0, 100, 40, 0},
		{"no poison", []uint64{0, 0, 0, 4}, 0, 100, 39, 0},
		{"safe", nil, world.SafeDeath, 80, 39, 0},
		{"protected", nil, world.NoCombat, 80, 39, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, b := exposedPlayer(t, tc.rolls, tc.flags, Exposure{Kind: "poison", OneIn: 5, Amount: 2500, Seconds: 30})
			for _, at := range []int{1, 200, 201, 400, 401, 601, 801} {
				steps(t, e, at-int(e.CurrentTick()))
				v, _, _ := e.PlayerVitalsOf(b)
				if v.HP != tc.hp-min(2, (at-1)/200)*tc.pulse || v.Vigor != tc.vigor {
					t.Fatalf("tick %d %+v", at, v)
				}
			}
		})
	}
}

func TestPoisonNeverKills(t *testing.T) {
	e, id := exposedPlayer(t, nil, 0, Exposure{Kind: "poison", OneIn: 1, Amount: 10000, Seconds: 180})
	steps(t, e, 1700)
	v, _, _ := e.PlayerVitalsOf(id)
	if v.HP != 1 {
		t.Fatal(v)
	}
}

func TestDiseaseContactExpiresOrClearsOnDeath(t *testing.T) {
	for _, death := range []bool{false, true} {
		e, id := exposedPlayer(t, nil, 0, Exposure{Kind: "palsy", OneIn: 1, Amount: 15, Seconds: 2}, Exposure{Kind: "dementia", OneIn: 1, Amount: 15, Seconds: 3})
		check := func(might, intellect int) {
			t.Helper()
			p, _ := e.registry.lookup(id)
			if (loadout{}).stroke(p).attr != might || p.spellStat(5) != intellect {
				t.Fatalf("effective stats %+v", p.combat)
			}
		}
		check(15, 1)
		if death {
			if err := e.PlayerQuiesceForDeath(id); err != nil {
				t.Fatal(err)
			}
		} else {
			steps(t, e, 39)
			check(15, 1)
			e.Step()
			check(30, 1)
			steps(t, e, 20)
		}
		check(30, 10)
	}
}

func TestPoisonDoesNotStackOrRefresh(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
	m := creature(1001, 0)
	m.Flags = MobAggressive | MobImmobile
	m.MinDamage, m.MaxDamage, m.Spawns[0].Respawn = 1, 1, 86400
	m.Exposures = []Exposure{{Kind: "poison", OneIn: 1, Amount: 5000, Seconds: 11}}
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{})
	if _, err := e.PlayerApplyExertion(b, 900000, false); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 22)
	if err := e.RemoveEntity(1); err != nil {
		t.Fatal(err)
	}
	v, _, _ := e.PlayerVitalsOf(b)
	if v.HP != 38 || v.Vigor != 1 {
		t.Fatal(v)
	}
	steps(t, e, 199)
	v, _, _ = e.PlayerVitalsOf(b)
	p, _ := e.registry.lookup(b)
	if v.HP != 33 || p.condition("poison", e.CurrentTick()) != nil {
		t.Fatal(v)
	}
}
