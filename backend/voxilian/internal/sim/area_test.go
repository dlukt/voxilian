package sim

import (
	"errors"
	"fmt"
	"github.com/dlukt/voxilian/internal/world"
	"math"
	"testing"
)

func areaCast(key string, power int) *pendingCast {
	return &pendingCast{spell: SpellProfile{ID: 30, Effect: key, Target: "room", Range: 20, School: 4}, power: power}
}

func TestAreaBoundariesExpiryAndHandoff(t *testing.T) {
	e, a, b := spellPair(t, EngineDeps{})
	e.tick.Store(math.MaxUint32 - 10)
	src, _ := e.registry.lookup(a)
	other, _ := e.registry.lookup(b)
	if err := e.relocate(src, world.Vec3{X: 31}); err != nil {
		t.Fatal(err)
	}
	area, err := e.startArea(src, areaCast("light", 50), 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		pos    world.Vec3
		inside bool
	}{
		{world.Vec3{X: 51}, true}, {world.Vec3{X: 51.001}, false},
		{world.Vec3{X: 47, Y: 12}, true}, {world.Vec3{X: 47, Y: 12.001}, false},
		{world.Vec3{X: 31, Z: -19}, true},
	} {
		if err := e.relocate(other, tc.pos); err != nil {
			t.Fatal(err)
		}
		if (e.roomAt(other, "light") == area) != tc.inside {
			t.Fatal(tc)
		}
	}
	if err = e.relocate(src, world.Vec3{X: -30}); err != nil {
		t.Fatal(err)
	}
	if e.roomAt(src, "light") != nil || e.roomAt(other, "light") != area {
		t.Fatal("moved center")
	}
	steps(t, e, 19)
	if e.roomAt(other, "light") != area {
		t.Fatal("early expiry")
	}
	e.Step()
	if e.roomAt(other, "light") != nil || len(e.areas.cells) != 0 || len(e.areas.order) != 0 {
		t.Fatal("stale area")
	}
}

func TestAreaOverlapAndSourceCleanup(t *testing.T) {
	for _, power := range []int{40, 50, 60} {
		e, a, b := spellPair(t, EngineDeps{})
		src, _ := e.registry.lookup(a)
		other, _ := e.registry.lookup(b)
		resident := fighter(t, e, 3, world.Vec3{X: 15}, 40, PlayerDurableState{})
		mid, _ := e.registry.lookup(resident)
		first, err := e.startArea(src, areaCast("light", 50), 10000)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.startArea(other, areaCast("light", power), 10000); !errors.Is(err, ErrActionDenied) {
			t.Fatal("duplicate", err)
		}
		if err = e.relocate(other, world.Vec3{X: 30}); err != nil {
			t.Fatal(err)
		}
		second, err := e.startArea(other, areaCast("light", power), 10000)
		if err != nil {
			t.Fatal(err)
		}
		expected := first
		if power > 50 {
			expected = second
		}
		if e.roomAt(mid, "light") != expected {
			t.Fatal("priority", power)
		}
		if err = e.RemoveEntity(a); err != nil || e.roomAt(mid, "light") != second {
			t.Fatal(err)
		}
		if err = e.PlayerQuiesceForDeath(b); err != nil || e.roomAt(mid, "light") != nil || len(e.areas.cells) != 0 {
			t.Fatal(err)
		}
	}
}
func TestAreaProtectionAndPerCasterBound(t *testing.T) {
	e, a, b := spellPair(t, EngineDeps{})
	src, _ := e.registry.lookup(a)
	p, _ := e.registry.lookup(b)
	for i := range 8 {
		if _, err := e.startArea(src, areaCast(fmt.Sprint(i), 42), 5000); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.startArea(src, areaCast("9", 42), 5000); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	e.collision = conditionGround(world.NoMagic)
	if e.roomAt(p, "0") != nil {
		t.Fatal("no magic")
	}
	e.collision = &fakeCollision{solid: func(pos world.Vec3) bool { return pos.X < -0.3 && pos.X > -0.8 }}
	if e.roomAt(p, "0") != nil {
		t.Fatal("through solid")
	}
}

func TestAreaCapacityReleasedOnExit(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
	var first EntityID
	for i := range maxAreas / maxCasterAreas {
		id := fighter(t, e, CharacterID(i+1), world.Vec3{X: 64 * float64(i)}, 40, PlayerDurableState{})
		if i == 0 {
			first = id
		}
		p, _ := e.registry.lookup(id)
		for n := range maxCasterAreas {
			if _, err := e.startArea(p, areaCast(fmt.Sprint(n), 50), 1000); err != nil {
				t.Fatal(i, n, err)
			}
		}
	}
	id := fighter(t, e, 9999, world.Vec3{X: -1}, 40, PlayerDurableState{})
	p, _ := e.registry.lookup(id)
	if _, err := e.startArea(p, areaCast("light", 50), 1000); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	if err := e.RemoveEntity(first); err != nil {
		t.Fatal(err)
	}
	if _, err := e.startArea(p, areaCast("light", 50), 1000); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 20)
	if len(e.areas.order)+len(e.areas.sources)+len(e.areas.cells) != 0 {
		t.Fatal("leaked area indexes")
	}
}
