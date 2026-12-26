package content_test

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestProceduralRoutes(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	classic, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	for _, seed := range []uint64{0, 1, 1 << 63, 0x32754b968700042, math.MaxUint64} {
		t.Run(fmt.Sprintf("%016x", seed), func(t *testing.T) {
			w, err := world.Load("../../world.toml", "../../seed/world", world.Info{Mode: world.ModeProcedural, Version: 1, Seed: seed})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(w.Landmarks(), classic.Landmarks()) {
				t.Fatal("moved landmarks")
			}
			checkSurface(t, c, w)
			checkNodes(t, w)
			checkVaults(t, c, w)
			for _, m := range c.Mobs() {
				for _, s := range m.Spawns {
					for dz := -s.Radius; dz <= s.Radius; dz++ {
						for dx := -s.Radius; dx <= s.Radius; dx++ {
							p := world.Vec3{X: s.Center.X + float64(dx), Z: s.Center.Z + float64(dz)}
							cell, index, i, ok := world.VoxelAt(p)
							a, _ := classic.Chunk(cell, index)
							b, _ := w.Chunk(cell, index)
							if !ok || w.VolumeFlagsAt(p) != classic.VolumeFlagsAt(p) {
								t.Fatal(m.Key, p)
							}
							for j := i - 256; j < len(a); j += 256 {
								if a[j] != b[j] {
									t.Fatal("changed encounter footprint", m.Key, p, j)
								}
							}
						}
					}
				}
			}
		})
	}
}

func TestProceduralEncounterDriftFailsBeforeSpawning(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.Load("../../world.toml", "../../seed/world", world.Info{Mode: world.ModeProcedural, Version: 1, Seed: 99})
	if err != nil {
		t.Fatal(err)
	}
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: sim.NewSystemClock(), RNG: lootRoll(0), Collision: w, RunGate: sim.RunGateFunc(func(sim.EntityID) bool { return true }), Progression: sim.Progression{Lookup: c.Ability}, Spells: c.CastProfile, Equipment: c.Equipment, Commerce: c.Commerce()})
	if err != nil {
		t.Fatal(err)
	}
	mobs := c.Mobs()
	for i, m := range mobs {
		if m.Key == "giant_rat" {
			mobs[i].Spawns[0].Center.X++
		}
	}
	if err = e.InstallPopulation(mobs); !errors.Is(err, world.ErrInvalidWorld) || e.Population().Active != 0 {
		t.Fatal("catalog drift", err, e.Population())
	}
	if err = e.InstallPopulation(c.Mobs()); err != nil {
		t.Fatal(err)
	}
}
