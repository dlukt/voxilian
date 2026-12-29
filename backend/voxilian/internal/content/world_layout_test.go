package content_test

import (
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Walk every reachable square on the same foot plane as the simulation.
// A trigger is a directed edge. No jumps, diagonal corner cutting,
// spells or access through a neighboring interior are assumed.
func walkMap(t *testing.T, w world.WorldSource, start world.Vec3) func(world.Vec3) bool {
	t.Helper()
	const width, depth = 1152, 512
	type tile struct{ x, z int }
	index := func(x, z int) int { return (z+depth/2)*width + x + width/2 }
	known := make([]bool, width*depth)
	pending := make([]tile, 0, 65536)
	visit := func(x, z int) bool {
		if x < -width/2 || x >= width/2 || z < -depth/2 || z >= depth/2 {
			return false
		}
		i := index(x, z)
		if known[i] || w.SolidAt(world.Vec3{X: float64(x), Z: float64(z)}) {
			return false
		}
		known[i] = true
		pending = append(pending, tile{x, z})
		return true
	}
	if !visit(int(start.X), int(start.Z)) {
		t.Fatal("blocked start", start)
	}
	for n := 0; n < len(pending); n++ {
		p := pending[n]
		if dest, ok := w.PortalAt(world.Vec3{X: float64(p.x), Z: float64(p.z)}); ok {
			visit(int(dest.X), int(dest.Z))
			continue
		}
		visit(p.x-1, p.z)
		visit(p.x+1, p.z)
		visit(p.x, p.z-1)
		visit(p.x, p.z+1)
	}
	return func(v world.Vec3) bool {
		if v.X < -width/2 || v.X >= width/2 || v.Z < -depth/2 || v.Z >= depth/2 || v.Y != 0 {
			return false
		}
		return known[index(int(v.X), int(v.Z))]
	}
}

func TestClassicSurface(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	checkSurface(t, c, w)
}

func checkSurface(t *testing.T, c *content.Catalog, w world.WorldSource) {
	t.Helper()
	l := w.Landmarks()
	if l.Home != (world.Vec3{}) || len(l.Sites) != 6 {
		t.Fatal(l)
	}
	safe := world.Hometown | world.NoPK | world.NoCombat
	if w.VolumeFlagsAt(l.Home)&safe != safe || w.VolumeFlagsAt(world.Vec3{X: -3, Z: 6})&world.TripleHeal == 0 {
		t.Fatal("town protection")
	}
	east := w.VolumeFlagsAt(world.Vec3{X: 44})
	if east&(world.NoCombat|world.NoMobCombat) != 0 || east&(world.NoPK|world.NewbieArea) != (world.NoPK|world.NewbieArea) {
		t.Fatal("starter flags", east)
	}
	if !w.IslandAt(world.Vec3{X: 304, Z: -96}) || w.IslandAt(world.Vec3{}) {
		t.Fatal("island")
	}
	for _, p := range []world.Vec3{{X: -194}, {X: 415}, {Z: 255}, {Z: -256}} {
		if !w.SolidAt(p) {
			t.Fatal("open edge", p)
		}
	}
	reached := walkMap(t, w, l.Home)
	if reached(l.Underworld) {
		t.Fatal("walked into the Underworld")
	}
	for _, s := range l.Sites {
		if !reached(s.Position) || w.VolumeFlagsAt(s.Position)&world.NoCombat == 0 {
			t.Error("unprotected or unreachable settlement", s)
		}
	}
	var hostileDiscs, services int
	for _, m := range c.Mobs() {
		for _, s := range m.Spawns {
			if s.Center.X < -192 {
				continue
			}
			if !reached(s.Center) {
				t.Error("unreachable", m.Key, s.Center)
			}
			if !m.Hostile() {
				services += s.Count
				if w.VolumeFlagsAt(s.Center)&world.NoCombat == 0 {
					t.Error("unprotected service", m.Key)
				}
				continue
			}
			hostileDiscs++
			for dz := -s.Radius; dz <= s.Radius; dz++ {
				for dx := -s.Radius; dx <= s.Radius; dx++ {
					if dx*dx+dz*dz > s.Radius*s.Radius {
						continue
					}
					p := world.Vec3{X: s.Center.X + float64(dx), Z: s.Center.Z + float64(dz)}
					if w.VolumeFlagsAt(p)&(world.NoCombat|world.NoMobCombat|world.Interior) != 0 {
						t.Fatalf("invalid spawn flags %s %v", m.Key, p)
					}
					if !w.SolidAt(p) && !reached(p) {
						t.Fatalf("stranded spawn %s %v", m.Key, p)
					}
				}
			}
		}
	}
	if services != 16 || hostileDiscs != 41 {
		t.Fatalf("got %d services and %d hostile spawn discs", services, hostileDiscs)
	}
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: sim.NewSystemClock(), RNG: lootRoll(0), Collision: w, RunGate: sim.RunGateFunc(func(sim.EntityID) bool { return true }), Progression: sim.Progression{Lookup: c.Ability}, Spells: c.CastProfile, Equipment: c.Equipment, Commerce: c.Commerce()})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.InstallPopulation(c.Mobs()); err != nil {
		t.Fatal(err)
	}
	if pop := e.Population(); pop.Waiting != 0 || pop.Active != 148 {
		t.Fatal(pop)
	}
}
