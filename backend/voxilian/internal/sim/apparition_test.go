package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestApparitionDistribution(t *testing.T) {
	for _, tc := range []struct {
		power int
		want  [4]uint16
	}{
		{34, [4]uint16{1051, 1057, 1058, 1027}}, {35, [4]uint16{1048, 1054, 1058, 1008}}, {65, [4]uint16{1048, 1054, 1058, 1008}}, {66, [4]uint16{1062, 1025, 1048, 1054}},
	} {
		got := map[uint16]int{}
		for draw := 1; draw <= 60; draw++ {
			got[apparitionFallback(tc.power, draw)]++
		}
		for i, n := range []int{4, 10, 20, 26} {
			if got[tc.want[i]] != n {
				t.Fatal(tc, got)
			}
		}
	}
}
func TestApparitionLocalTemplate(t *testing.T) {
	s := harmfulProfile("apparition", 101, "combatant")
	col := &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return world.NoPK }}
	e, a, b := spellPair(t, EngineDeps{Collision: col}, s)
	m := creature(1234, 3)
	m.Spells = []MobSpell{{ID: 1, Chance: 100}}
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	original := e.population.slots[0].occupant
	if _, err := e.BeginCast(a, original, s.ID); err == nil {
		t.Fatal("NoPK even for a creature target")
	}
	col.flags = nil
	steps(t, e, 40)
	payNow(t, e, a, b, s.ID)
	p, _ := e.registry.lookup(a)
	if len(p.followers) != 1 {
		t.Fatal(p.followers)
	}
	f, _ := e.registry.lookup(p.followers[0])
	natural, _ := e.registry.lookup(original)
	if f.mob.summon.target != b || f.mob.maxHP != natural.mob.maxHP/5 || f.mob.hp != f.mob.maxHP || f.mob.slot.profile.ID != 1234 || f.mob.slot.profile.Flags&MobIllusion == 0 || len(f.mob.slot.profile.Spells) != 0 {
		t.Fatal(f.mob)
	}
	if natural.mob.slot.profile.Flags&MobIllusion != 0 || len(natural.mob.slot.profile.Spells) != 1 {
		t.Fatal("affected original")
	}
	steps(t, e, 40)
	payNow(t, e, a, original, s.ID)
	if len(p.followers) != 2 {
		t.Fatal("failed creature target", p.followers)
	}
}

func TestApparitionWithoutNaturalCreatures(t *testing.T) {
	s := harmfulProfile("apparition", 101, "combatant")
	e, a, b := spellPair(t, EngineDeps{}, s)
	var ms []MobProfile
	for _, id := range []uint16{1051, 1057, 1058, 1027, 1048, 1054, 1008, 1062, 1025} {
		m := creature(id, 0)
		m.Spawns = nil
		ms = append(ms, m)
	}
	if err := e.InstallPopulation(ms); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, b, s.ID)
	p, _ := e.registry.lookup(a)
	if len(p.followers) != 1 {
		t.Fatal(p.followers)
	}
	f, _ := e.registry.lookup(p.followers[0])
	if f.mob.slot.profile.ID != 1048 || f.mob.summon.target != b {
		t.Fatal(f.mob)
	}
}
