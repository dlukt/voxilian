package sim

import (
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestRestReadsWalkedVolumeAtPulse(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name          string
		z             float64
		before, after int
	}{
		{"sanctuary_to_shrine", 9.05, 2, 3},
		{"shrine_to_sanctuary", 5.05, 3, 2},
		{"sanctuary_to_street", 3.05, 2, 1},
		{"street_to_sanctuary", 11.05, 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := mustEngine(t, 20, EngineDeps{Clock: newManualClock(), RNG: newTestRNG(1), Collision: w})
			v := testVitals()
			v.Vigor = 10
			input := testRuntimeInputs()
			input.RestRecoveryMultiplier = tc.before
			s, err := e.AddPlayerEntity(testCharacterID(), world.Vec3{X: -3, Z: tc.z}, v, input)
			if err != nil {
				t.Fatal(err)
			}
			if err = e.PlayerStartResting(s.ID); err != nil {
				t.Fatal(err)
			}
			rt, _, _ := e.PlayerVitalsRuntimeOf(s.ID)
			if rt.Inputs.RestRecoveryMultiplier != tc.before {
				t.Fatal(rt)
			}
			steps(t, e, int(rt.RestDue-e.CurrentTick())-1)
			submitMove(t, e, s.ID, 1, MoveDirForward, 0, 0)
			e.Step()
			want, err := ApplyRestExertion(v, -10000, tc.after)
			if err != nil {
				t.Fatal(err)
			}
			got, _, _ := e.PlayerVitalsOf(s.ID)
			rt, _, _ = e.PlayerVitalsRuntimeOf(s.ID)
			if rt.Inputs.RestRecoveryMultiplier != tc.after || got.Exertion != want.Exertion || got.Vigor != want.Vigor || !rt.RestArmed {
				t.Fatal(rt, got, want)
			}
		})
	}
}
