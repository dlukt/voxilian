package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestEntryChecksPendingAndSolidRoundingBeforeBinding(t *testing.T) {
	w := liveWorld(t)
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: w})
	boot := PlayerRecoveryBootstrap{CharacterID: 1, Vitals: testVitals(), RuntimeInputs: testRuntimeInputs(), Durable: PlayerDurableState{Advancement: []byte("{}")}}
	pending := &PendingDeathRuntime{EffectiveCost: 90, DeathTimeSeconds: 1000}
	for _, tc := range []struct {
		label   string
		p       world.Vec3
		pending *PendingDeathRuntime
	}{
		{"enter_without_pending", w.Landmarks().Underworld, nil},
		{"gate_without_pending", world.Vec3{X: 512, Z: -17}, nil},
		{"leave_with_pending", w.Landmarks().Home, pending},
		{"solid_interior", world.Vec3{X: 20.001, Z: -10.25}, nil},
		{"off_plane", world.Vec3{Y: 1}, nil},
		{"buried", world.Vec3{X: 21, Z: 9}, nil},
		{"exterior", world.Vec3{X: -600}, nil},
	} {
		boot.Position, boot.Pending = tc.p, tc.pending
		if _, err := e.AddPlayerEntityWithRecovery(boot); !errors.Is(err, world.ErrInvalidPosition) {
			t.Fatal(tc.label, err)
		}
	}
	for _, tc := range []struct {
		p, want world.Vec3
		pending *PendingDeathRuntime
	}{
		{world.Vec3{X: 20, Z: -10.25}, world.Vec3{X: 19.999, Z: -10.25}, nil},
		{world.Vec3{X: 9.5, Z: 20}, world.Vec3{X: 9.5, Z: 19.999}, nil},
		{world.Vec3{X: -22, Z: -11.5}, world.Vec3{X: -22.001, Z: -11.5}, nil},
		{world.Vec3{X: 20, Z: 18}, world.Vec3{X: 19.999, Z: 17.999}, nil},
		{world.Vec3{X: 512, Z: -17}, world.Vec3{X: 512, Z: -17}, pending},
		{world.Vec3{}, world.Vec3{}, nil},
	} {
		boot.Position, boot.Pending = tc.p, tc.pending
		s, err := e.AddPlayerEntityWithRecovery(boot)
		if err != nil || s.Position != tc.want || w.SolidAt(s.Position) {
			t.Fatal(tc, s, err)
		}
		boot.CharacterID++
	}
}
