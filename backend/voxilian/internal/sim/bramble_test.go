package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestBrambleWallCanBeClearedWithoutRewards(t *testing.T) {
	s := harmfulProfile("bramble_wall", 141, "wall")
	var events []WorldEvent
	e, a, b := spellPair(t, EngineDeps{WorldEvents: func(ev WorldEvent) { events = append(events, ev) }}, s)
	if err := e.InstallPopulation(nil); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(b)
	if err := e.relocate(p, world.Vec3{Z: -1}); err != nil {
		t.Fatal(err)
	}
	if err := e.PlayerMarkActedSinceEntry(b); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, 0, s.ID)
	if len(events) != 5 || len(e.walls[a]) != 5 || e.Population().Active != 5 {
		t.Fatal(events, e.Population())
	}
	w := events[2]
	m, err := e.Mob(w.Entity)
	if err != nil || w.Position != p.position || w.Kind != KindWall || w.Proto != 141 || m.HP != 21 || m.MaxHP != 21 {
		t.Fatal(w, m, err)
	}
	e.rng = &scriptRNG{vals: []uint64{2}}
	steps(t, e, 3)
	if p.vitals.HP != 38 {
		t.Fatal(p.vitals)
	}
	plant, _ := e.registry.lookup(w.Entity)
	if r, err := e.routeDamage(p, plant, damageIntent{amount: 21}); err != nil || !r.Killed {
		t.Fatal(r, err)
	}
	steps(t, e, 100)
	if len(events) != 6 || !events[5].Removed || events[5].Entity != w.Entity || e.Population().Active != 4 || e.Population().Pending != 0 || len(e.walls[a]) != 4 || p.vitals.HP != 38 || len(p.killCredits) > 0 {
		t.Fatal(events, e.Population(), p.vitals)
	}
	if err = e.PlayerQuiesceForDeath(a); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if len(events) != 10 || e.Population().Active != 0 || len(e.walls) != 0 || e.population.temporary != 0 {
		t.Fatal(events, e.Population())
	}
}

func TestBrambleCapacityAndExpiry(t *testing.T) {
	s := harmfulProfile("bramble_wall", 141, "wall")
	e, a, b := spellPair(t, EngineDeps{}, s)
	if err := e.InstallPopulation(nil); err != nil {
		t.Fatal(err)
	}
	e.population.temporary = MaxPopulation - 4
	if _, err := e.BeginCast(a, 0, s.ID); err == nil {
		t.Fatal("exceeded creature cap")
	}
	e.population.temporary = 0
	steps(t, e, 40)
	payNow(t, e, a, 0, s.ID)
	pos, _ := e.registry.lookup(b)
	if err := e.relocate(pos, world.Vec3{Z: -1}); err != nil {
		t.Fatal(err)
	}
	if err := e.PlayerMarkActedSinceEntry(b); err != nil {
		t.Fatal(err)
	}
	// power 42, minimum jitter. Every damage roll is zero.
	steps(t, e, 151*20-1)
	if e.Population().Active != 5 || pos.vitals.HP != 40 || e.Population().AttackDecisions != 0 {
		t.Fatal(e.Population(), pos.vitals)
	}
	e.Step()
	owner, _ := e.registry.lookup(a)
	if len(owner.followers) != 0 || e.Population().Active != 0 || e.Population().Waiting != 0 || len(e.walls) > 0 {
		t.Fatal(owner.followers, e.Population())
	}
}
