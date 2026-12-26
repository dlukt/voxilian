package sim

import (
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func liveWorld(t *testing.T) world.WorldSource {
	t.Helper()
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestAtlasDeathPlacements(t *testing.T) {
	w := liveWorld(t)
	l := w.Landmarks()
	for _, tc := range []struct {
		name           string
		start, landing world.Vec3
		pending        bool
	}{
		{"greenbank", world.Vec3{X: 44}, l.Home, false},
		{"cinder", world.Vec3{X: 143, Z: 120}, l.Underworld, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var r *fakeDeathReservation
			d := fatalTestRuntime(&r)
			d.Home, d.Underworld = world.Vec3{X: 100}, world.Vec3{X: 101}
			e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: w, DeathRuntime: d})
			if err := e.InstallLandmarks(); err != nil {
				t.Fatal(err)
			}
			id := fighter(t, e, 1, tc.start, 25, PlayerDurableState{})
			r = newFakeReservation(e, id)
			p, _ := e.registry.lookup(id)
			hit, err := e.lethal(p, DeathKillerIdentity{Kind: DeathKillerMob, MobID: 1})
			if err != nil || !hit.Killed || r.activateCalls != 1 {
				t.Fatal(hit, err)
			}
			c := r.gotCapture
			if c.Placement != tc.landing || c.Disposition.NewbieHomeRespawn == tc.pending {
				t.Fatal(c)
			}
			done := fatalTestCompletion(r)
			if tc.pending {
				done.Pending = &PendingDeathRuntime{EffectiveCost: c.Disposition.DeathCost, DeathTimeSeconds: 1000}
			}
			snap, disp, err := e.PlayerAcceptImmediateDeathCompletion(done)
			if err != nil || disp != DeathCompletionApplied || snap.Position != tc.landing {
				t.Fatal(snap, disp, err)
			}
			if _, ok, err := e.PlayerPendingDeathOf(id); err != nil || ok != tc.pending {
				t.Fatal(ok, err)
			}
		})
	}
}

func TestWalkFromUnderworldArrivalToGate(t *testing.T) {
	w := liveWorld(t)
	l := w.Landmarks()
	required := world.Underworld | world.NoCombat | world.NoPK | world.NoMagic | world.Interior
	p := l.Underworld
	for step := 0; step < 40; step++ {
		if w.SolidAt(p) || w.VolumeFlagsAt(p)&required != required {
			t.Fatal("unprotected or blocked", p)
		}
		if dest, ok := w.PortalAt(p); ok {
			if dest != l.Home || step < 10 {
				t.Fatal(dest, step)
			}
			return
		}
		p.Z--
	}
	t.Fatal("no gate")
}
