package main

import (
	"fmt"
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/world"
)

// Four-neighbour walking at Y=0, including directed portal transfers. A
// trigger consumes the step. It cannot be used as an ordinary square.
func walk(w world.WorldSource, a atlas, start world.Vec3) func(world.Vec3) bool {
	lo, hi := a.Atlas.Min, a.Atlas.Max
	width := hi[0] - lo[0]
	seen := make([]bool, width*(hi[2]-lo[2]))
	index := func(p world.Vec3) int {
		if p.X < float64(lo[0]) || p.X >= float64(hi[0]) || p.Z < float64(lo[2]) || p.Z >= float64(hi[2]) || p.Y != 0 {
			return -1
		}
		return (int(p.Z)-lo[2])*width + int(p.X) - lo[0]
	}
	queue := make([]world.Vec3, 0, 4096)
	visit := func(p world.Vec3) {
		i := index(p)
		if i >= 0 && !seen[i] && !w.SolidAt(p) {
			seen[i] = true
			queue = append(queue, p)
		}
	}
	visit(start)
	for head := 0; head < len(queue); head++ {
		p := queue[head]
		if dest, ok := w.PortalAt(p); ok {
			visit(dest)
			continue
		}
		visit(world.Vec3{X: p.X - 1, Z: p.Z})
		visit(world.Vec3{X: p.X + 1, Z: p.Z})
		visit(world.Vec3{X: p.X, Z: p.Z - 1})
		visit(world.Vec3{X: p.X, Z: p.Z + 1})
	}
	return func(p world.Vec3) bool {
		i := index(p)
		return i >= 0 && seen[i]
	}
}

func checkRoutes(w world.WorldSource, a atlas, c *content.Catalog) error {
	if err := w.ValidateRelease(); err != nil {
		return err
	}
	l := w.Landmarks()
	reached := walk(w, a, l.Home)
	if reached(l.Underworld) {
		return fmt.Errorf("the Underworld can be reached from home")
	}
	for _, site := range l.Sites {
		if !reached(site.Position) {
			return fmt.Errorf("unreachable site %s at %v", site.Name, site.Position)
		}
	}
	for _, n := range l.Nodes {
		approach := n.Position
		approach.X--
		if !reached(n.Position) || !reached(approach) {
			return fmt.Errorf("unreachable mana node or west approach at %v", n.Position)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(a.Portal)) {
		gate := a.Portal[name]
		at := world.Vec3{X: float64(gate.Min[0]), Z: float64(gate.Min[2])}
		if w.VolumeFlagsAt(at)&world.Underworld != 0 {
			continue // ValidateRelease verifies this route from the death spawn.
		}
		accessible := false
		for x := gate.Min[0]; x < gate.Max[0]; x++ {
			for z := gate.Min[2]; z < gate.Max[2]; z++ {
				accessible = accessible || reached(world.Vec3{X: float64(x), Z: float64(z)})
			}
		}
		dest, ok := w.PortalAt(at)
		if !accessible || !ok || !walk(w, a, dest)(l.Home) {
			return fmt.Errorf("unreachable portal or missing return path at %s", name)
		}
	}
	var encounters []world.Encounter
	for _, m := range c.Mobs() {
		for _, s := range m.Spawns {
			if !reached(s.Center) {
				return fmt.Errorf("unreachable spawn %s at %v", m.Key, s.Center)
			}
			if !m.Hostile() {
				continue
			}
			encounters = append(encounters, world.Encounter{Center: s.Center, Radius: s.Radius})
			for x := -s.Radius; x <= s.Radius; x++ {
				for z := -s.Radius; z <= s.Radius; z++ {
					if x*x+z*z > s.Radius*s.Radius {
						continue
					}
					p := world.Vec3{X: s.Center.X + float64(x), Z: s.Center.Z + float64(z)}
					if !reached(p) && (!w.SolidAt(p) || w.VolumeFlagsAt(p)&world.Interior != 0) {
						return fmt.Errorf("stranded encounter %s at %v", m.Key, p)
					}
				}
			}
		}
	}
	return w.ValidateEncounters(encounters)
}
