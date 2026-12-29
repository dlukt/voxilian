package main

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"testing"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
	"github.com/pelletier/go-toml/v2"
)

// Exercise the real simulation against the layered atlas. Neither the
// Unreal boxes nor the Godot chunk decoder supplies the expected result.
func northGateCollision(t *testing.T) world.WorldSource {
	t.Helper()
	const manifest, dir = backend + "/world.toml", backend + "/seed/world"
	var layer bytes.Buffer
	if err := run(backend, "../../../../worldbuilding/north_gate.json", "layer", &layer); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(dir + "/atlas.toml")
	if err != nil {
		t.Fatal(err)
	}
	var a atlas
	if err := toml.Unmarshal(src, &a); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	if err := stage(dir, tmp, src, a, layer.Bytes()); err != nil {
		t.Fatal(err)
	}
	w, err := world.LoadClassic(manifest, tmp)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestNorthGateMovement(t *testing.T) {
	w := northGateCollision(t)
	data, err := os.ReadFile("../../../../testdata/world/north_gate_movement.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Name       string
		Start, End [2]float64
		Held, Run  uint8
		Allow      bool
		Yaw        uint16
		Ticks      int
		Speed      uint8
		Blocked    bool
		Cell       [2]int32
	}
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 20 {
		t.Fatalf("got %d movement cases", len(vectors))
	}
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			var last sim.MovementUpdate
			engine, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
				Clock: sim.NewSystemClock(), RNG: rand.NewPCG(1, 2), Collision: w,
				RunGate:  sim.RunGateFunc(func(sim.EntityID) bool { return v.Allow }),
				Movement: sim.MovementSinkFunc(func(u sim.MovementUpdate) { last = u }),
			})
			if err != nil {
				t.Fatal(err)
			}
			start := world.Vec3{X: v.Start[0], Z: v.Start[1]}
			if w.SolidAt(start) || v.Ticks <= 0 {
				t.Fatal("invalid start or duration")
			}
			entity, err := engine.AddEntity(start)
			if err != nil {
				t.Fatal(err)
			}
			intent := sim.MoveIntent{HeldDirs: v.Held, Yaw: v.Yaw, RunFlag: v.Run, InputSeq: 1}
			if _, err := engine.SubmitMove(entity.ID, intent); err != nil {
				t.Fatal(err)
			}
			for range v.Ticks {
				engine.Step()
			}
			got, err := engine.Entity(entity.ID)
			if err != nil {
				t.Fatal(err)
			}
			if last.LastProcessedInputSeq != 1 || got.Position != last.Position || last.Blocked != v.Blocked ||
				got.Speed != v.Speed || got.Yaw != v.Yaw || got.Cell != (world.CellCoord{X: v.Cell[0], Z: v.Cell[1]}) ||
				got.Position.Y != 0 || math.Hypot(got.Position.X-v.End[0], got.Position.Z-v.End[1]) > 1e-9 {
				t.Fatalf("got %+v in %v, want %+v", last, got.Cell, v)
			}
		})
	}
}
