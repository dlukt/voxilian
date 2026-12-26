package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestMysticTouchPaysOnlyActualManaGiven(t *testing.T) {
	for _, test := range []struct{ mana, to, maxTo, gain int }{
		{8, 0, 20, 0}, {9, 0, 20, 1}, {20, 20, 20, 3}, {20, 29, 20, 1}, {20, 30, 20, 0},
		{20, 74, 90, 1}, {20, 75, 90, 0},
	} {
		s := SpellProfile{ID: 157, School: 4, Level: 1, Effect: "mystic_touch", Mana: 3, Target: "player", Range: 16}
		e, a, b := spellPair(t, EngineDeps{}, s)
		src, _ := e.registry.lookup(a)
		dst, _ := e.registry.lookup(b)
		src.vitals.Mana = test.mana
		dst.vitals.Mana, dst.vitals.MaxMana = test.to, test.maxTo
		if test.gain == 0 {
			if _, err := e.BeginCast(a, b, s.ID); err == nil || src.change != nil {
				t.Fatal(test, err)
			}
			continue
		}
		payNow(t, e, a, b, s.ID)
		if src.vitals.Mana != test.mana-2-test.gain || dst.vitals.Mana != test.to+test.gain {
			t.Fatal(test, src.vitals, dst.vitals)
		}
	}
}

func TestSporeBurstHasOneCenterAndHoldsOnlyMovement(t *testing.T) {
	s := harmfulProfile("spore_burst", 87, "wall")
	for _, free := range []bool{false, true} {
		e, a, b := spellPair(t, EngineDeps{}, s, restoreProfile("free_action", 75))
		target, _ := e.registry.lookup(b)
		if err := e.SetPosition(b, world.Vec3{X: -0.6}); err != nil {
			t.Fatal(err)
		}
		if err := e.PlayerMarkActedSinceEntry(b); err != nil {
			t.Fatal(err)
		}
		if free {
			payNow(t, e, b, b, 75)
		}
		payNow(t, e, a, 0, s.ID)
		if len(e.walls[a]) != 5 {
			t.Fatal(e.walls[a])
		}
		for _, w := range e.walls[a] {
			if w.active != (w.center == world.Vec3{}) || w.lifetime != 84*20 {
				t.Fatal(w)
			}
		}
		steps(t, e, 32)
		if target.heldAt(e.CurrentTick()) {
			t.Fatal("stationary paralysis")
		}
		if _, err := e.SubmitMove(b, MoveIntent{InputSeq: 1, SampleTick: e.CurrentTick(), HeldDirs: MoveDirForward}); err != nil {
			t.Fatal(err)
		}
		e.Step()
		if target.heldAt(e.CurrentTick()) == free || !free && target.hold.duration != 120 {
			t.Fatal(free, target.hold)
		}
		steps(t, e, 120)
		if target.heldAt(e.CurrentTick()) {
			t.Fatal("paralysis refreshed without movement")
		}
	}
}
