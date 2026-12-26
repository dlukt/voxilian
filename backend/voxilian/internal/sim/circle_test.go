package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestSummonCowUsesPrismAndLeavesWithOwner(t *testing.T) {
	s := prismProfile()
	s.Effect, s.School, s.ID = "summon_cow", 5, 135
	e, a, b := spellPair(t, EngineDeps{}, s)
	d := fighter(t, e, 3, world.Vec3{}, 40, PlayerDurableState{Spells: []PlayerAbilityState{{ID: 135, Ability: 80}}})
	cow := creature(1009, 0)
	cow.Spawns = nil
	if err := e.InstallPopulation([]MobProfile{cow}); err != nil {
		t.Fatal(err)
	}
	if err := e.InstallGround([]GroundObject{prismObject(555, world.Vec3{})}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []EntityID{a, b, d} {
		payNow(t, e, id, id, s.ID)
	}
	r := e.rituals[4]
	if r == nil || r.spell.ritualGoal() != 2250000 {
		t.Fatal(r)
	}
	r.charge = 2249999
	e.Step()
	if e.Population().Active != 0 {
		t.Fatal("released below threshold")
	}
	steps(t, e, 19)
	p, _ := e.registry.lookup(a)
	if e.Population().Active != 1 || len(p.followers) != 1 || len(e.rituals) != 0 {
		t.Fatal(e.Population(), p.followers)
	}
	m, _ := e.registry.lookup(p.followers[0])
	if m.mob.slot.profile.ID != 1009 || m.position != p.position || m.mob.summon.owner != a {
		t.Fatal(m.mob)
	}
	if err := e.RemoveEntity(a); err != nil || e.Population().Active != 0 {
		t.Fatal(err, e.Population())
	}
}

func TestSummoningCensusAtLocalBoundary(t *testing.T) {
	e, a, _ := spellPair(t, EngineDeps{})
	cow := creature(1009, 0)
	cow.Spawns = nil
	if err := e.InstallPopulation([]MobProfile{cow}); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(a)
	for i := range 7 {
		pos := world.Vec3{X: 20}
		if i == 0 {
			pos.X = 20.1
		}
		if !e.canSummon(p, summonSpec{kind: "summon_cow", proto: 1009, position: p.position}) {
			t.Fatal("premature limit", i)
		}
		if _, err := e.spawnSummon(p, summonSpec{kind: "summon_cow", proto: 1009, position: pos}); err != nil {
			t.Fatal(err)
		}
	}
	if e.canSummon(p, summonSpec{kind: "summon_cow", proto: 1009, position: p.position}) {
		t.Fatal("seventh cow in reach")
	}
}
