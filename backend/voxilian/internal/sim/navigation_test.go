package sim

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/world"
)

func TestMobHandoffOnceAndFineCollision(t *testing.T) {
	r := new(recordSink)
	wall := false
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Movement: r, Collision: &fakeCollision{solid: func(p world.Vec3) bool { return wall && p.X >= 33 && p.X < 33.26 && math.Abs(p.Z) < 1.5 }}})
	m := creature(1, 31.9)
	m.Flags = MobAggressive
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	fighter(t, e, 1, world.Vec3{X: 38}, 80, PlayerDurableState{})
	e.Step()
	seen, err := e.Mob(1)
	if err != nil || seen.Entity.Cell.X != 1 || seen.Entity.OwnershipGeneration != 2 || seen.Entity.Position.X != 32.5 || seen.Entity.Yaw != 1024 || seen.Entity.Speed != 40 || len(r.all()) != 1 {
		t.Fatalf("crossing %+v %v %v", seen, err, r.all())
	}
	hist, err := e.History(1)
	if err != nil || len(hist) != 1 {
		t.Fatal("double sampling", hist, err)
	}
	wall = true
	steps(t, e, 70)
	seen, err = e.Mob(1)
	if err != nil || seen.Activity != MobFighting || seen.Entity.Position.X < 36 || seen.Entity.Speed != 0 {
		t.Fatalf("detour failed %+v %v", seen, err)
	}
	previous := world.Vec3{X: 31.9}
	for _, u := range r.all() {
		if u.Position.X > 33 && previous.X <= 33 && math.Abs(u.Position.Z) < 1.5 {
			t.Fatal("tunneled", u)
		}
		if distanceSquared(previous, u.Position) > 0.360001 {
			t.Fatal("overspeed", previous, u)
		}
		previous = u.Position
	}
}

func TestMobSealedRouteAbandonsTarget(t *testing.T) {
	sealed := false
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: &fakeCollision{flags: func(p world.Vec3) world.VolumeFlags {
		if sealed && p.X > 1 && p.X < 2 {
			return world.NoCombat
		}
		return 0
	}}})
	m := creature(1, 0)
	m.Flags = MobAggressive
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	fighter(t, e, 1, world.Vec3{X: 6}, 100, PlayerDurableState{})
	e.Step()
	sealed = true
	steps(t, e, 330)
	v, _ := e.Mob(1)
	if v.Target != 0 || v.Entity.Position.X > 1 || e.Population().Abandoned != 1 || e.Population().PathExpansions > 96*110 {
		t.Fatal(v, e.Population())
	}
}
func TestMobMigrationGate(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
	if err := e.InstallPopulation([]MobProfile{creature(1, 31)}); err != nil {
		t.Fatal(err)
	}
	dest := world.CellCoord{X: 1}
	tok, err := e.registry.beginHandoff(1, OwnerRef{Generation: 1}, dest, world.Vec3{X: 33})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.SubmitMove(1, MoveIntent{}); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	if err = e.RemoveEntity(1); err != nil {
		t.Fatal(err)
	}
	if disposition, err := e.registry.commitHandoff(tok); err == nil && disposition == HandoffInstalled {
		t.Fatal("stale handoff reinstalled mob")
	}
	if e.Population().Active != 0 || e.Population().Waiting != 1 {
		t.Fatal(e.Population())
	}
}

func TestMobCrossingConcurrentIngress(t *testing.T) {
	clk := newManualClock()
	started, release := make(chan struct{}), make(chan struct{})
	crossed := false
	obstacle := &fakeCollision{solid: func(pos world.Vec3) bool {
		if !crossed && pos.X > 32 {
			crossed = true
			close(started)
			<-release
		}
		return false
	}}
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: clk, Collision: obstacle})
	m := creature(1, 31.9)
	m.Flags = MobAggressive
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	fighter(t, e, 1, world.Vec3{X: 39}, 40, PlayerDurableState{})
	stop, done := runOwner(t, e, clk)
	defer stopOwner(t, stop, done)
	clk.firstTicker().pulse(time.Time{})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("no crossing")
	}
	ctx := t.Context()
	moved, removed := make(chan error, 1), make(chan error, 1)
	go func() { _, err := e.EnqueueMove(ctx, 1, MoveIntent{}); moved <- err }()
	go func() { removed <- e.EnqueueRemoveEntity(ctx, 1) }()
	waitMailboxLen(t, e, 2)
	close(release)
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	if err := <-moved; !errors.Is(err, ErrActionDenied) && !errors.Is(err, ErrEntityNotFound) {
		t.Fatal(err)
	}
	if stats, err := e.EnqueuePopulation(ctx); err != nil || stats.Active != 0 || stats.Waiting != 1 {
		t.Fatal(stats, err)
	}
}
