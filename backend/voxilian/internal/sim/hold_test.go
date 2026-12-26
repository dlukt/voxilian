package sim

import (
	"errors"
	"math"
	"testing"
)

func TestHoldStopsMovementActionsAndNotTargeting(t *testing.T) {
	var moves []MovementUpdate
	e, a, b := spellPair(t, EngineDeps{Movement: MovementSinkFunc(func(m MovementUpdate) { moves = append(moves, m) })}, restoreProfile("deflect", 138))
	e.tick.Store(math.MaxUint32 - 2)
	p, _ := e.registry.lookup(a)
	move := func(seq uint32) {
		t.Helper()
		if _, err := e.SubmitMove(a, MoveIntent{InputSeq: seq, SampleTick: e.CurrentTick(), HeldDirs: MoveDirForward, RunFlag: 1, Yaw: 123}); err != nil {
			t.Fatal(err)
		}
	}
	move(1)
	e.Step()
	start := p.position
	move(2)
	if !e.applyHold(p, b, 4, false) || e.applyHold(p, b, 50, false) {
		t.Fatal("hold refreshed")
	}
	if len(moves) != 2 || moves[0].Speed == 0 || moves[1].Speed != 0 {
		t.Fatal(moves)
	}
	if _, err := e.PlayerAttack(a, b); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	if _, err := e.BeginCast(a, a, 138); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	if p.hasCast || p.hasSwung {
		t.Fatal("held action consumed cooldown")
	}
	if _, err := e.PlayerAttack(b, a); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 3)
	if p.position != start || p.lastProcessedSeq != 2 || !p.heldAt(e.CurrentTick()) {
		t.Fatal(p.position, p.lastProcessedSeq)
	}
	move(3)
	e.Step()
	if p.position != start || p.lastProcessedSeq != 3 || p.heldAt(e.CurrentTick()) || p.hold != nil || p.activeRun || p.yaw != 123 {
		t.Fatal(p.position, p.lastProcessedSeq, p.hold)
	}
	if _, err := e.PlayerAttack(a, b); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, a, 138)
	move(4)
	e.Step()
	if p.position == start {
		t.Fatal("still frozen")
	}
}

func TestHoldInterruptsTrance(t *testing.T) {
	s := restoreProfile("deflect", 138)
	s.CastMS = 5000
	var events []CombatEvent
	e, a, b := spellPair(t, EngineDeps{CombatEvents: func(ev CombatEvent) { events = append(events, ev) }}, s)
	p, _ := e.registry.lookup(a)
	plan, err := e.BeginCast(a, a, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if !e.applyHold(p, b, 10, false) || p.trance != nil || events[1].Effect != EffectInterrupted {
		t.Fatal(events)
	}
	if !e.applyHold(p, b, 50, true) || p.hold.duration != 50 {
		t.Fatal(p.hold)
	}
	steps(t, e, int(plan.TranceTicks))
	if p.condition("deflect", e.CurrentTick()) != nil {
		t.Fatal("interrupted spell resolved")
	}
}
