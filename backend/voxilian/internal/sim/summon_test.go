package sim

import (
	"errors"
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestTransientCreatureIndependentRetirement(t *testing.T) {
	var obs []WorldEvent
	e, a, b := spellPair(t, EngineDeps{WorldEvents: func(ev WorldEvent) { obs = append(obs, ev) }})
	e.tick.Store(math.MaxUint32 - 2)
	m := creature(1050, 50)
	m.LootTID = "TID_GUARD"
	m.Loot = []LootEntry{{Item: 1, Min: 1, Max: 1, Chance: 10000}}
	m.Flags = MobRevenant | MobAggressive
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	spec := summonSpec{kind: "haunt", proto: 1050, position: world.Vec3{X: 1}, target: a, duration: 4, level: 60, difficulty: 8, karma: -20}
	summon, err := e.spawnSummon(p, spec)
	if err != nil {
		t.Fatal(err)
	}
	proto := summon.mob.slot.profile
	if proto.Level != 60 || proto.Karma != -20 || len(proto.Loot) != 0 || proto.Flags&MobNoAdvancement == 0 || e.canPursue(summon, q) || !e.canPursue(summon, p) {
		t.Fatal(proto)
	}
	if len(obs) != 2 || e.Population().Active != 2 || e.Population().Waiting != 0 || e.population.slots[0].profile.Level != 40 {
		t.Fatal(e.Population(), obs)
	}
	steps(t, e, 3)
	if _, err := e.Mob(summon.id); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if _, err := e.Mob(summon.id); err == nil || len(p.followers) != 0 || e.Population().Waiting != 0 || e.Population().Active != 1 || len(obs) != 3 || !obs[2].Removed {
		t.Fatal(obs, err, e.Population())
	}
	second, err := e.spawnSummon(p, spec)
	if err != nil || second.id == summon.id {
		t.Fatal(err)
	}
	if res, err := e.damageMob(q, second, 1000, 0); err != nil || !res.Killed || e.Population().Pending != 0 || len(q.killCredits) != 0 {
		t.Fatal(res, err)
	}
	steps(t, e, 100)
	if e.Population().Active != 1 || e.Population().Spawned != 3 || len(p.followers) != 0 {
		t.Fatal(e.Population())
	}
}

func TestSummonBoundariesAndOwnerLoss(t *testing.T) {
	for _, death := range []bool{false, true} {
		e, id, _ := spellPair(t, EngineDeps{})
		p, _ := e.registry.lookup(id)
		m := creature(1009, 0)
		m.Spawns = nil
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		spec := summonSpec{kind: "test", proto: 1009, position: p.position}
		e.collision = openCollision{world.NoMobCombat}
		if _, err := e.spawnSummon(p, spec); !errors.Is(err, ErrActionDenied) {
			t.Fatal(err)
		}
		e.collision = openCollision{}
		e.population.slots = make([]spawnSlot, MaxPopulation)
		if _, err := e.spawnSummon(p, spec); !errors.Is(err, ErrActionDenied) {
			t.Fatal(err)
		}
		e.population.slots = nil
		for range 3 {
			if _, err := e.spawnSummon(p, spec); err != nil {
				t.Fatal(err)
			}
		}
		var err error
		if death {
			err = e.PlayerQuiesceForDeath(id)
		} else {
			err = e.RemoveEntity(id)
		}
		if err != nil || e.Population().Active != 0 || e.Population().Waiting != 0 || len(p.followers) != 0 {
			t.Fatal(err, e.Population())
		}
	}
}
