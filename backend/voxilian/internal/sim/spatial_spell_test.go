package sim

import (
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestBlinkForcedAndBounded(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		e, id := casterFixture(t, 99, SpellProfile{ID: 32, School: 5, Level: 1, Effect: "blink"})
		f := &fakeCollision{solid: func(p world.Vec3) bool { return blocked }}
		e.collision = f
		var moves []MovementUpdate
		e.movement = MovementSinkFunc(func(u MovementUpdate) { moves = append(moves, u) })
		payNow(t, e, id, 0, 32)
		snap, _ := e.Entity(id)
		if blocked {
			if snap.Position != (world.Vec3{}) || len(moves) != 0 || f.queryCount() > 16 {
				t.Fatalf("blocked %+v probes=%d", snap, f.queryCount())
			}
		} else if snap.Position.Z >= 0 || snap.Cell.Z != -1 || len(moves) != 1 || moves[0].Position != snap.Position {
			t.Fatalf("blink %+v %+v", snap, moves)
		}
	}
}

func TestEarthquakeFalloffAndSafety(t *testing.T) {
	s := SpellProfile{ID: 17, School: 1, Level: 1, Effect: "earthquake", Harmful: true}
	e, id := casterFixture(t, 0, s)
	ids := []EntityID{id}
	for i, x := range []float64{8, 12, 20, 21, 6} {
		d := PlayerDurableState{Flags: FlagOutlaw}
		if i == 4 {
			d.Flags = 0
		}
		ids = append(ids, fighter(t, e, CharacterID(i+2), world.Vec3{X: x}, 40, d))
	}
	payNow(t, e, id, 0, s.ID)
	for i, want := range []int{30, 30, 33, 40, 40, 40} {
		v, _, _ := e.PlayerVitalsOf(ids[i])
		if v.HP != want {
			t.Fatalf("%d: hp=%d want %d", i, v.HP, want)
		}
	}
}

func TestWallPeriodAndSuppression(t *testing.T) {
	s := SpellProfile{ID: 59, School: 1, Level: 1, Effect: "fire_wall", Harmful: true}
	e, id := casterFixture(t, 3, s)
	enemy := fighter(t, e, 2, world.Vec3{Z: -2}, 40, PlayerDurableState{Flags: FlagOutlaw})
	payNow(t, e, id, 0, s.ID)
	if len(e.walls[id]) != 9 {
		t.Fatal("expected 9 elements")
	}
	e.Step()
	if err := e.PlayerMarkActedSinceEntry(enemy); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 12)
	if v, _, _ := e.PlayerVitalsOf(enemy); v.HP != 40 {
		t.Fatal("suppressed target rehit")
	}
	steps(t, e, 16)
	if v, _, _ := e.PlayerVitalsOf(enemy); v.HP != 37 {
		t.Fatalf("first period %d", v.HP)
	}
	steps(t, e, 16)
	if v, _, _ := e.PlayerVitalsOf(enemy); v.HP != 37 {
		t.Fatal("repeated damage in one period")
	}
	if err := e.RemoveEntity(id); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if len(e.walls) != 0 {
		t.Fatal("wall retained after disconnect")
	}
}

func TestWallLifetimeAndPassiveElements(t *testing.T) {
	for _, effect := range []string{"fire_wall", "lightning_wall", "illusion_wall"} {
		t.Run(effect, func(t *testing.T) {
			s := SpellProfile{ID: 59, School: 1, Level: 1, Effect: effect, Harmful: true}
			e, id := casterFixture(t, 3, s)
			payNow(t, e, id, 0, s.ID)
			var active int
			for _, w := range e.walls[id] {
				if w.active {
					active++
				} else if w.affected != nil || w.period != 0 {
					t.Fatal("passive element armed")
				}
			}
			if active != 5 {
				t.Fatal(active)
			}
			steps(t, e, 200*20)
			if len(e.walls) > 0 {
				t.Fatal("expired elements still present")
			}
		})
	}
}
