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

func TestGameplayClockSwingAndFood(t *testing.T) {
	t.Run("swing", func(t *testing.T) {
		rng := &scriptRNG{vals: []uint64{99}}
		e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Equipment: testEquipment})
		a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{gearItem(1, "hand")}})
		b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{})
		if _, err := e.prepareSwing(a, b); !errors.Is(err, ErrActionDenied) {
			t.Fatal(err)
		}
		if _, err := e.PlayerPersonalAction(a, PersonalAction{Kind: ToggleSafety}); err != nil {
			t.Fatal(err)
		}
		steps(t, e, 19)
		pauseGameplay(e, 1200)
		if _, err := e.prepareSwing(a, b); !errors.Is(err, ErrCombatCooldown) || rng.at != 0 {
			t.Fatal("swing unlocked early", err, rng.at)
		}
		e.Step()
		if _, err := e.prepareSwing(a, b); err != nil || rng.at == 0 {
			t.Fatal("swing stayed locked", err)
		}
	})
	t.Run("food", func(t *testing.T) {
		e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(9), Clock: newManualClock(), Food: func(id int32) (Food, bool) { return Food{Nutrition: 10, Filling: 24}, id == 42 }})
		item := PlayerInventoryItemState{ID: 91, ProtoID: 42, Qty: 1, Enchants: []byte("{}")}
		v := testVitals()
		v.Stomach = 77
		p, err := e.AddPlayerEntityWithDurableState(7, world.Vec3{}, v, testRuntimeInputs(), PlayerDurableState{Advancement: []byte("{}"), Items: []PlayerInventoryItemState{item}})
		if err != nil {
			t.Fatal(err)
		}
		pauseGameplay(e, 1200)
		if _, err = e.BeginItemUse(p.ID, 91, true); !errors.Is(err, ErrActionDenied) {
			t.Fatal("digested during grace", err)
		}
		steps(t, e, 9*20)
		change, err := e.BeginItemUse(p.ID, 91, true)
		if err != nil || change.After.Status.Vitals.Stomach != 100 || len(change.Debits) != 1 {
			t.Fatal("wrong food cost", change, err)
		}
	})
}

func TestGameplayClockCastAndRelocation(t *testing.T) {
	t.Run("casting", func(t *testing.T) {
		s := healingSpell()
		e, id := casterFixture(t, 0, s, reagentStack(8, 4, 3), reagentStack(3, 5, 1))
		e.tick.Store(math.MaxUint32 - 12)
		first, err := e.BeginCast(id, 0, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.FinishPlayerChange(first.Change.Token, ChangeAborted); err != nil {
			t.Fatal(err)
		}
		pauseGameplay(e, 1200)
		steps(t, e, 39)
		if _, err = e.BeginCast(id, 0, s.ID); !errors.Is(err, ErrCombatCooldown) {
			t.Fatal("cast unlocked early", err)
		}
		e.Step()
		next, err := e.BeginCast(id, 0, s.ID)
		if err != nil || next.TranceTicks != first.TranceTicks || next.Payment.ManaCharge != first.Payment.ManaCharge {
			t.Fatal("wrong postcast deadline or cost", err)
		}
	})
	t.Run("travel", func(t *testing.T) {
		var movement MovementUpdate
		e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(9), Clock: newManualClock(), Movement: MovementSinkFunc(func(u MovementUpdate) { movement = u })})
		e.tick.Store(math.MaxUint32 - 10)
		id := personalPlayer(t, e, 60)
		pauseGameplay(e, 1200)
		dest := world.Vec3{X: 35}
		if err := e.relocate(entOf(t, e, id), dest); err != nil {
			t.Fatal(err)
		}
		if movement.Tick != e.CurrentTick() || !movement.Remapped || movement.Position != dest {
			t.Fatal("relocation used a gameplay timestamp", movement, e.CurrentTick())
		}
	})
}
