package sim

import (
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestRingOfFlamesUsesReleasePositionAndOneTile(t *testing.T) {
	s := harmfulProfile("ring_of_flames", 160, "combatant")
	s.Range, s.CastMS = 16, 1000
	var events []WorldEvent
	e, a, b := spellPair(t, EngineDeps{WorldEvents: func(v WorldEvent) { events = append(events, v) }}, s)
	plan, err := e.BeginCast(a, b, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if err = e.SetPosition(b, world.Vec3{X: -4}); err != nil {
		t.Fatal(err)
	}
	if err = e.PlayerMarkActedSinceEntry(b); err != nil {
		t.Fatal(err)
	}
	steps(t, e, int(plan.TranceTicks)-1)
	if len(events) != 0 {
		t.Fatal("premature placement")
	}
	e.Step()
	seen := map[world.Vec3]bool{}
	for _, v := range events {
		if v.Kind != 8 || v.Proto != 160 || v.Removed || seen[v.Position] || v.Position.X < -5 || v.Position.X > -3 || v.Position.Z < -1 || v.Position.Z > 1 {
			t.Fatal(v)
		}
		seen[v.Position] = true
	}
	if len(seen) != 8 || seen[world.Vec3{X: -4}] {
		t.Fatal(seen)
	}
	p, _ := e.registry.lookup(b)
	if p.vitals.HP != 40 {
		t.Fatal(p.vitals)
	}
	e.rng = &scriptRNG{vals: []uint64{8}}
	// On both tile boundaries, only the (+1,+1) tile contains the target.
	if err = e.SetPosition(b, world.Vec3{X: -3.5, Z: 0.5}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 3)
	if p.vitals.HP != 32 {
		t.Fatal(p.vitals)
	}
}

func TestFormationPublishReplaceAbortAndRetire(t *testing.T) {
	s := harmfulProfile("fire_wall", 59, "wall")
	var events []WorldEvent
	collision := &fakeCollision{}
	e, a, _ := spellPair(t, EngineDeps{Collision: collision, WorldEvents: func(v WorldEvent) { events = append(events, v) }}, s)
	payNow(t, e, a, 0, s.ID)
	if len(events) != 9 {
		t.Fatal(events)
	}
	steps(t, e, 40)
	collision.solid = func(p world.Vec3) bool { return p.Z < 0 }
	payNow(t, e, a, 0, s.ID)
	if len(events) != 9 || len(e.walls[a]) != 9 {
		t.Fatal(events)
	}
	collision.solid = nil
	steps(t, e, 40)
	payNow(t, e, a, 0, s.ID)
	if len(events) != 27 {
		t.Fatal(events)
	}
	if err := e.RemoveEntity(a); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 60)
	if len(events) != 36 {
		t.Fatal(events)
	}
	seen := map[EntityID]bool{}
	for i, v := range events {
		if v.Entity == 0 || v.Proto != 59 || v.Kind != 8 || v.Removed != (i/9%2 == 1) {
			t.Fatal(v)
		}
		if !v.Removed {
			if seen[v.Entity] {
				t.Fatal("handle reused", v)
			}
			seen[v.Entity] = true
		} else if v.Entity != events[i-9].Entity || v.Position != events[i-9].Position {
			t.Fatal(v)
		}
	}
}

func TestRingRequiresSightThroughRelease(t *testing.T) {
	s := harmfulProfile("ring_of_flames", 160, "combatant")
	s.Range, s.CastMS = 16, 1000
	collision := &fakeCollision{}
	e, a, b := spellPair(t, EngineDeps{Collision: collision}, s)
	plan, err := e.BeginCast(a, b, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	collision.solid = func(p world.Vec3) bool { return p.X < 0 }
	steps(t, e, 40)
	if len(e.walls) != 0 {
		t.Fatal("cast through obstruction")
	}
	if _, err = e.BeginCast(a, b, s.ID); err == nil {
		t.Fatal("obstructed payment")
	}
}
