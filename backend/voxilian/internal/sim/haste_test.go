package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestMovementCostIndependentOfTickRateAndInputCadence(t *testing.T) {
	for _, hz := range []int{minTickHz, 20, 37, maxTickHz} {
		for _, fresh := range []bool{false, true} {
			e := mustEngine(t, hz, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
			a := fighter(t, e, 1, world.Vec3{X: 31}, 40, PlayerDurableState{})
			for i := 0; i < 6*hz; i++ {
				if fresh || i == 0 {
					if _, err := e.SubmitMove(a, MoveIntent{InputSeq: uint32(i + 1), HeldDirs: MoveDirRight, RunFlag: 1, SampleTick: e.CurrentTick()}); err != nil {
						t.Fatal(err)
					}
				}
				e.Step()
			}
			p, _ := e.registry.lookup(a)
			if p.vitals.Vigor != 96 || p.vitals.Exertion != 368 || p.cell.X != 2 {
				t.Fatal(hz, fresh, p.position, p.cell, p.vitals)
			}
		}
	}
}
func TestHasteAffectsCostAndNotSpeed(t *testing.T) {
	s := restoreProfile("haste", 116)
	e, a, b := spellPair(t, EngineDeps{}, s)
	payNow(t, e, a, b, 116)
	p, _ := e.registry.lookup(b)
	c := p.condition("haste", 0)
	if c == nil || c.duration != 330*20 || c.amount != 42 {
		t.Fatal(c)
	}
	if _, err := e.SubmitMove(b, MoveIntent{InputSeq: 1, HeldDirs: MoveDirForward, RunFlag: 1}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 20)
	if p.speed != 70 || p.vitals.Exertion != 3902 {
		t.Fatal(p.speed, p.vitals)
	}
	if _, err := e.SubmitMove(b, MoveIntent{InputSeq: 2, HeldDirs: MoveDirForward}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 20)
	if p.speed != 35 || p.vitals.Exertion != 3902+975 {
		t.Fatal(p.speed, p.vitals)
	}
}
func TestPartialMovementBlockAndIdleCarry(t *testing.T) {
	c := &fakeCollision{solid: func(pos world.Vec3) bool { return pos.X > 0.25 }}
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: c})
	a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{})
	if _, err := e.SubmitMove(a, MoveIntent{InputSeq: 1, HeldDirs: MoveDirRight, RunFlag: 1}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 60)
	p, _ := e.registry.lookup(a)
	if p.vitals.Exertion != 0 || p.position.X <= 0 || p.speed != 0 {
		t.Fatal(p.vitals, p.position, p.speed)
	}
	if _, err := e.SubmitMove(a, MoveIntent{InputSeq: 2, Yaw: 128}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 20)
	c.solid = nil
	if err := e.SetPosition(a, world.Vec3{X: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SubmitMove(a, MoveIntent{InputSeq: 3, HeldDirs: MoveDirRight}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 19)
	if p.vitals.Exertion != (6728+19*1682)/20 {
		t.Fatal(p.vitals)
	}
}

func TestMovementCostResetsOnDeathAndUsesActualWalkGate(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
	a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{})
	if _, err := e.PlayerApplyExertion(a, 910000, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SubmitMove(a, MoveIntent{InputSeq: 1, HeldDirs: MoveDirForward, RunFlag: 1}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 39)
	p, _ := e.registry.lookup(a)
	if p.moveCost.samples != 19 || p.speed != 35 || p.vitals.Exertion != 1682 {
		t.Fatal(p.moveCost, p.vitals, p.speed)
	}
	if err := e.PlayerQuiesceForDeath(a); err != nil {
		t.Fatal(err)
	}
	if p.moveCost != (movementCost{}) {
		t.Fatal(p.moveCost)
	}
}
