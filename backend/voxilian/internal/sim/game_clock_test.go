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

func TestGameplayClockControlAndTrance(t *testing.T) {
	t.Run("hold", func(t *testing.T) {
		var moves []MovementUpdate
		e, a, b := spellPair(t, EngineDeps{Movement: MovementSinkFunc(func(u MovementUpdate) { moves = append(moves, u) })})
		pauseGameplay(e, 1200)
		if _, err := e.SubmitMove(a, MoveIntent{InputSeq: 1, HeldDirs: MoveDirForward}); err != nil {
			t.Fatal(err)
		}
		e.Step()
		p := entOf(t, e, a)
		if !e.applyHold(p, b, 4, false) || len(moves) != 2 || moves[1].Speed != 0 || moves[1].Tick != e.CurrentTick() {
			t.Fatal("unobserved stop", moves)
		}
		pauseGameplay(e, 1200)
		steps(t, e, 3)
		if !p.heldAt(e.gameTick()) {
			t.Fatal("hold expired before 4 active ticks")
		}
		e.Step()
		if p.hold != nil {
			t.Fatal("hold did not expire")
		}
	})
	t.Run("room", func(t *testing.T) {
		e, a, _ := spellPair(t, EngineDeps{})
		src := entOf(t, e, a)
		area, err := e.startArea(src, areaCast("light", 50), 1000)
		if err != nil {
			t.Fatal(err)
		}
		steps(t, e, 19)
		pauseGameplay(e, 1200)
		if e.roomAt(src, "light") != area {
			t.Fatal("lost area during pause")
		}
		e.Step()
		if e.roomAt(src, "light") != nil {
			t.Fatal("missed area expiry")
		}
	})
	t.Run("paid spell", func(t *testing.T) {
		s := healingSpell()
		s.Reagents = nil
		e, id := casterFixture(t, 0, s)
		var events []CombatEvent
		e.combatEvents = func(ev CombatEvent) { events = append(events, ev) }
		target := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{})
		if _, _, err := e.PlayerLoseHealth(target, 10, false); err != nil {
			t.Fatal(err)
		}
		plan, err := e.BeginCast(id, target, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		pauseGameplay(e, 1200)
		if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		if len(events) != 1 || events[0].Tick != e.CurrentTick() {
			t.Fatal("activation time", events)
		}
		steps(t, e, 12)
		if len(events) != 1 {
			t.Fatal("early resolution", events)
		}
		pauseGameplay(e, 1200)
		e.Step()
		if len(events) != 2 || events[1].Effect != EffectHeal || events[1].Tick != e.CurrentTick() {
			t.Fatal("resolution time", events)
		}
	})
}

func TestGameplayClockPoison(t *testing.T) {
	t.Run("cure", func(t *testing.T) {
		e, b := exposedPlayer(t, nil, 0, Exposure{Kind: "poison", OneIn: 1, Amount: 2500, Seconds: 30})
		s := restoreProfile("cure_poison", 37)
		a := cureCaster(t, e, s, 41)
		steps(t, e, 110)
		pauseGameplay(e, 1200)
		payNow(t, e, a, b, s.ID)
		p := entOf(t, e, b)
		if p.condition("poison", e.gameTick()) != nil {
			t.Fatal("cure missed a still active condition")
		}
		steps(t, e, 90)
		if p.vitals.HP != 39 {
			t.Fatal("poison pulsed after cure", p.vitals)
		}
	})
	t.Run("resist", func(t *testing.T) {
		s := restoreProfile("resist_poison", 130)
		e, a := casterFixture(t, 0, s)
		payNow(t, e, a, a, s.ID)
		p := entOf(t, e, a)
		ward := p.condition("resist_poison", e.gameTick())
		if ward == nil || ward.duration == 0 {
			t.Fatal("missing ward")
		}
		steps(t, e, int(ward.duration)-1)
		pauseGameplay(e, 20)
		e.rng = &scriptRNG{vals: []uint64{0}}
		if !e.resistsPoison(p) {
			t.Fatal("ward stopped before its final tick")
		}
		e.Step()
		if e.resistsPoison(p) {
			t.Fatal("ward survived expiry")
		}
	})
}

func TestGameplayClockForm(t *testing.T) {
	for _, effect := range []string{"morph", "illusionary_form"} {
		t.Run(effect, func(t *testing.T) {
			s := formProfile(effect, 104)
			s.Duration = 3
			e, a, _ := spellPair(t, EngineDeps{}, s)
			if err := e.InstallPopulation([]MobProfile{formBeast(7, "rat", 10)}); err != nil {
				t.Fatal(err)
			}
			p := entOf(t, e, a)
			startForm(t, e, a, s.ID)
			pauseGameplay(e, 1200)
			if !e.answerSpell(p, "Rat") || p.trance != nil {
				t.Fatal("steering failed after grace")
			}
			steps(t, e, 59)
			if p.look(e.gameTick()).Override.Proto != 7 {
				t.Fatal("form expired too early")
			}
			e.Step()
			if p.look(e.gameTick()).Override != (VisualState{}) || p.vitals.MaxHP != 40 {
				t.Fatal(p.look(e.gameTick()), p.vitals)
			}
		})
	}
}
func TestGameplayClockSeance(t *testing.T) {
	var confused bool
	s, cloak := fieldProfile("seance", 154), restoreProfile("cloak", 152)
	cloak.Duration = 3
	e, a, b := spellPair(t, EngineDeps{Notice: func(id EntityID, text string) {
		if text == "Your cloak confused a seance." {
			confused = true
		}
	}}, s, cloak)
	p := entOf(t, e, b)
	p.name = "Lyra"
	e.lastMurderer = p.characterID
	payNow(t, e, b, b, cloak.ID)
	pauseGameplay(e, 1200)
	steps(t, e, 59)
	payNow(t, e, a, a, s.ID)
	if !confused {
		t.Fatal("seance ignored a live cloak")
	}
	e.Step()
	if e.misdirect(p) {
		t.Fatal("expired cloak still active")
	}
}

func TestGameplayClockMob(t *testing.T) {
	var events []WorldEvent
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), WorldEvents: func(ev WorldEvent) { events = append(events, ev) }})
	e.tick.Store(math.MaxUint32 - 10)
	m := creature(1, 1)
	m.Flags = MobAggressive | MobImmobile
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	pauseGameplay(e, 1200)
	if err := e.RemoveEntity(events[0].Entity); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || !events[1].Removed || events[1].Tick != e.CurrentTick() {
		t.Fatal(events)
	}
	steps(t, e, 59)
	if len(events) != 2 {
		t.Fatal("early respawn", events)
	}
	pauseGameplay(e, 1200)
	e.Step()
	if len(events) != 3 || events[2].Removed || events[2].Tick != e.CurrentTick() {
		t.Fatal("missing or mistimed respawn", events)
	}
	fighter(t, e, 9, world.Vec3{X: 2}, 150, PlayerDurableState{})
	e.Step()
	if e.Population().AttackDecisions != 0 {
		t.Fatal("lost stagger", e.Population())
	}
	pauseGameplay(e, 1000)
	e.Step()
	if e.Population().AttackDecisions != 1 {
		t.Fatal("delayed AI", e.Population())
	}
}

func TestGameplayClockPresentation(t *testing.T) {
	fade, vision := restoreProfile("invisibility", 51), restoreProfile("night_vision", 4)
	fade.Duration, vision.Duration = 3, 3
	e, a, b := spellPair(t, EngineDeps{}, fade, vision)
	payNow(t, e, a, a, fade.ID)
	payNow(t, e, b, b, vision.ID)
	p, q := entOf(t, e, a), entOf(t, e, b)
	pauseGameplay(e, 1200)
	steps(t, e, 59)
	if !p.appearance.Hidden || q.perception.LightDelta != 91 {
		t.Fatal("lost presentation before expiry", p.appearance, q.perception)
	}
	e.Step()
	if p.appearance.Hidden || q.perception.LightDelta != 0 {
		t.Fatal("stale presentation", p.appearance, q.perception)
	}
}
func TestGameplayClockWeather(t *testing.T) {
	sand := hazardProfile("sandstorm", 75)
	e, a, b := spellPair(t, EngineDeps{}, sand)
	payNow(t, e, a, a, sand.ID)
	q := entOf(t, e, b)
	q.healthArmed = false
	steps(t, e, 190)
	pauseGameplay(e, 5)
	steps(t, e, 9)
	if q.vitals.HP != 39 {
		t.Fatal("early sandstorm hit", q.vitals)
	}
	e.Step()
	if q.vitals.HP != 37 {
		t.Fatal("missed sandstorm hit", q.vitals)
	}
}
