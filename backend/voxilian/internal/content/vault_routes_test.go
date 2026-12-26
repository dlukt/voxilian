package content_test

import (
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/world"
)

func TestClassicVaults(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	checkVaults(t, c, w)
}

func checkVaults(t *testing.T, c *content.Catalog, w world.WorldSource) {
	t.Helper()
	l := w.Landmarks()
	fromHome := walkMap(t, w, l.Home)
	in := world.Vec3{X: -86}
	out := world.Vec3{X: -216}
	landing, ok := w.PortalAt(in)
	if !ok || landing != (world.Vec3{X: -224}) || !fromHome(in) || !fromHome(landing) {
		t.Fatal("entry", in, landing, ok)
	}
	back, ok := w.PortalAt(out)
	if !ok || back != (world.Vec3{X: -80}) || !fromHome(out) || !walkMap(t, w, landing)(l.Home) {
		t.Fatal("return", out, back, ok)
	}
	var mobs, trainer, nodes int
	for _, m := range c.Mobs() {
		for _, s := range m.Spawns {
			if s.Center.X >= -192 {
				continue
			}
			if !m.Hostile() {
				if m.Key != "dead_lich" || !fromHome(s.Center) || w.VolumeFlagsAt(s.Center)&world.NoCombat == 0 {
					t.Fatal("unreachable or unsafe trainer", m.Key, s.Center)
				}
				trainer++
				continue
			}
			mobs++
			for dz := -s.Radius; dz <= s.Radius; dz++ {
				for dx := -s.Radius; dx <= s.Radius; dx++ {
					if dx*dx+dz*dz > s.Radius*s.Radius {
						continue
					}
					p := world.Vec3{X: s.Center.X + float64(dx), Z: s.Center.Z + float64(dz)}
					if !fromHome(p) || w.VolumeFlagsAt(p)&(world.NoCombat|world.NoMobCombat|world.Interior) != world.Interior {
						t.Fatalf("invalid encounter %s %v", m.Key, p)
					}
				}
			}
		}
	}
	for _, n := range l.Nodes {
		if !fromHome(n.Position) {
			t.Fatal("stranded node", n)
		}
		if n.Position.X < -192 {
			nodes++
		}
	}
	if trainer != 1 || mobs != 27 || nodes != 3 {
		t.Fatal(trainer, mobs, nodes)
	}
}
