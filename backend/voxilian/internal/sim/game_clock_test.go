package sim

import (
	"errors"
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

// Advance just the public clock. Focused rules tests do not need a
// terrain or gateway fixture for every timer. The walking phase uses
// the same clock operation.
func pauseGameplay(e *Engine, n int) {
	for range n {
		e.advanceTick(true)
	}
}

func TestGameplayClockWrap(t *testing.T) {
	var movement MovementUpdate
	e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(9), Clock: newManualClock(), Movement: MovementSinkFunc(func(u MovementUpdate) { movement = u })})
	const initial = uint32(math.MaxUint32 - 2)
	e.tick.Store(initial)
	v := testVitals()
	v.HP = 10
	v.Stomach = 50
	snap, err := e.AddPlayerEntity(78, world.Vec3{}, v, testRuntimeInputs())
	if err != nil {
		t.Fatal(err)
	}
	id := snap.ID
	if err = e.PlayerMarkActedSinceEntry(id); err != nil {
		t.Fatal(err)
	}
	due := e.CurrentTick() + 6
	forceHealthDue(t, e, id, due)
	pauseGameplay(e, 1200)
	public := e.CurrentTick()
	if public != 1197 || e.gameTick() != initial || e.elapsedTicks != 0 {
		t.Fatal(public, e.gameTick(), e.elapsedTicks)
	}
	if _, err = e.SubmitMove(id, MoveIntent{InputSeq: 1, SampleTick: public + 101}); !errors.Is(err, ErrFutureInputTick) {
		t.Fatal(err)
	}
	if _, err = e.SubmitMove(id, MoveIntent{InputSeq: 1, SampleTick: public, HeldDirs: MoveDirRight}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 5)
	now, err := e.PlayerUpdateStomach(id)
	if err != nil || now.HP != 10 || now.Stomach != 50 {
		t.Fatal("gameplay aged during pause", now, err)
	}
	rt, _, _ := e.PlayerVitalsRuntimeOf(id)
	if rt.StomachAnchorTick != initial || rt.HealthDue != due || !rt.HealthArmed {
		t.Fatal(rt)
	}
	history, err := e.History(id)
	if err != nil || len(history) != 5 || history[0].Tick != public+1 || history[4].Tick != public+5 || movement.Tick != public+5 || movement.LastProcessedInputSeq != 1 {
		t.Fatal("wrong public time", history, movement, err)
	}
	e.Step()
	now, _, _ = e.PlayerVitalsOf(id)
	if now.HP != 11 || e.gameTick() != due || e.elapsedTicks != 6 {
		t.Fatal(now, e.gameTick(), e.elapsedTicks)
	}
}

func TestDeathReceiptStaysOnGameplayClock(t *testing.T) {
	apply := func(n int) PlayerVitalsRuntimeSnapshot {
		e := newPlayerEngine(t, nil)
		e.tick.Store(math.MaxUint32 - 2)
		tok, completion := prepareIngressDeath(t, e)
		pauseGameplay(e, n)
		if _, disp, err := e.PlayerAcceptImmediateDeathCompletion(completion); err != nil || disp != DeathCompletionApplied {
			t.Fatal(disp, err)
		}
		rt, ok, err := e.PlayerVitalsRuntimeOf(tok.EntityID)
		if err != nil || !ok {
			t.Fatal(err)
		}
		return rt
	}
	if expected, got := apply(0), apply(1200); expected != got {
		t.Fatal("different post-death deadlines", expected, got)
	}
}
