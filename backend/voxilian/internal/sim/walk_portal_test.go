package sim

import (
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestContinuousVaultJourney(t *testing.T) {
	w := liveWorld(t)
	for _, hz := range []int{20, 10} {
		out := &recordSink{}
		e := mustEngine(t, hz, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: w, Movement: out})
		start, err := e.AddPlayerEntity(4, w.Landmarks().Home, testVitals(), testRuntimeInputs())
		if err != nil {
			t.Fatal(err)
		}
		id := start.ID
		for i, leg := range []struct {
			dirs uint8
			exit world.Vec3
			dx   float64
		}{
			{MoveDirLeft, world.Vec3{X: -224}, -1},
			{MoveDirRight, world.Vec3{X: -80}, 1},
		} {
			seq := uint32(11 + i)
			submitMove(t, e, id, seq, leg.dirs, 1, 0)
			crossed := false
			for range 30 * hz {
				before, _ := e.Entity(id)
				e.Step()
				now, err := e.Entity(id)
				if err != nil || now.CharacterID != start.CharacterID || now.LastProcessedInputSeq != seq {
					t.Fatal(now, err)
				}
				if math.Abs(now.Position.X-before.Position.X) < 10 {
					continue
				}
				if now.Position != leg.exit || now.OwnershipGeneration != before.OwnershipGeneration+1 || now.Speed != RunSpeedWire || now.VolumeFlags != w.VolumeFlagsAt(leg.exit) {
					t.Fatal(before, now)
				}
				samples, _ := e.History(id)
				if len(samples) != 1 || samples[0].Position != leg.exit || samples[0].Tick != e.CurrentTick() {
					t.Fatal(samples)
				}
				rt, _, _ := e.PlayerVitalsRuntimeOf(id)
				if rt.ActedSinceEntry {
					t.Fatal("unsafe room must require fresh action")
				}
				moves := out.all()
				if len(moves) != int(e.CurrentTick()) || moves[len(moves)-1].Position != leg.exit || !moves[len(moves)-1].Remapped {
					t.Fatal("missing or duplicate arrival")
				}
				e.Step()
				next, _ := e.Entity(id)
				if math.Abs(next.Position.X-leg.exit.X-leg.dx*RunSpeedMetersPerSecond/float64(hz)) > 1e-8 || next.LastProcessedInputSeq != seq {
					t.Fatal("dropped held input", next)
				}
				crossed = true
				break
			}
			if !crossed {
				t.Fatal("never reached gate", hz, i)
			}
		}
		for range hz * 15 {
			e.Step()
			now, _ := e.Entity(id)
			if now.Position.X >= 0 {
				break
			}
		}
		pos, _ := e.Entity(id)
		if pos.Position.X < 0 || pos.VolumeFlags&world.Hometown == 0 {
			t.Fatal("never returned", pos)
		}
	}
}

func TestGateHalfOpenAndOrdinaryActors(t *testing.T) {
	w := liveWorld(t)
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: w})
	for i, tc := range []struct {
		p             world.Vec3
		generic, want bool
	}{
		{world.Vec3{X: -85, Z: -2}, false, true},
		{world.Vec3{X: -85, Z: 3}, false, false},
		{world.Vec3{X: -85}, true, false},
		{world.Vec3{X: -86}, false, false},
		{world.Vec3{X: 512.1, Z: -16}, false, false},
	} {
		var a EntitySnapshot
		var err error
		if tc.generic {
			a, err = e.AddEntity(tc.p)
		} else {
			a, err = e.AddPlayerEntity(CharacterID(i+1), tc.p, testVitals(), testRuntimeInputs())
		}
		if err != nil {
			t.Fatal(err)
		}
		e.Step()
		now, _ := e.Entity(a.ID)
		if now.Position != tc.p {
			t.Fatal("idle remap", now)
		}
		submitMove(t, e, a.ID, 3, MoveDirLeft, 0, 0)
		e.Step()
		now, _ = e.Entity(a.ID)
		if (now.Position.X == -224) != tc.want || (tc.p.X > 0 && now.Position.X < 500) {
			t.Fatal(tc, now)
		}
	}
}

func TestPortalFailureAndRiftAtLanding(t *testing.T) {
	w := liveWorld(t)
	for _, exhausted := range []bool{false, true} {
		moves := &recordSink{}
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: w, Movement: moves})
		s, err := e.AddPlayerEntity(1, world.Vec3{X: -85}, testVitals(), testRuntimeInputs())
		if err != nil {
			t.Fatal(err)
		}
		for _, pos := range []world.Vec3{w.Landmarks().Home, {X: -224}} {
			if err = e.openRift(GroundObject{ID: 1, Position: pos}, nil); err != nil {
				t.Fatal(err)
			}
		}
		p, _ := e.registry.lookup(s.ID)
		if exhausted {
			p.generation = math.MaxUint64
		}
		submitMove(t, e, s.ID, 1, MoveDirLeft, 1, 0)
		e.Step()
		all := moves.all()
		if len(all) != 1 {
			t.Fatal(all)
		}
		u := all[0]
		if exhausted {
			if u.Position != s.Position || u.Speed != 0 || !u.HandoffRequired || p.moveCost.samples != 0 || u.Remapped {
				t.Fatal("failed handoff", u)
			}
		} else if u.Position != (world.Vec3{X: -224}) || !u.Remapped || p.moveCost.samples != 1 {
			t.Fatal("chained transit", u)
		}
	}
}
