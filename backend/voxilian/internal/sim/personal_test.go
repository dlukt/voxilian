package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func personalPlayer(t *testing.T, e *Engine, vigor int, skills ...PlayerAbilityState) EntityID {
	t.Helper()
	v := testVitals()
	v.Vigor = vigor
	snap, err := e.AddPlayerEntityWithDurableState(7, world.Vec3{Z: 0.1}, v, testRuntimeInputs(), PlayerDurableState{Flags: 32, Advancement: []byte("{}"), Skills: skills})
	if err != nil {
		t.Fatal(err)
	}
	return snap.ID
}

func TestPersonalRestSafetyAndLifeGate(t *testing.T) {
	e := newPlayerEngine(t, nil)
	id := personalPlayer(t, e, 60)
	apply := func(k PersonalActionKind) PlayerStatus {
		t.Helper()
		out, err := e.PlayerPersonalAction(id, PersonalAction{Kind: k})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if s := apply(StartRest); !s.Safety || !s.Resting {
		t.Fatalf("start = %+v", s)
	}
	e.Step()
	apply(StartRest)
	state, _, _ := e.PlayerVitalsRuntimeOf(id)
	if state.RestDue != 36 || !state.ActedSinceEntry {
		t.Fatalf("repeated start changed timer or missed action: %+v", state)
	}
	if s := apply(StopRest); s.Resting {
		t.Fatal("did not stop")
	}
	if s := apply(ToggleSafety); s.Safety {
		t.Fatal("did not toggle")
	}
	d, _, _ := e.PlayerDurableStateOf(id)
	if d.Flags != 33 {
		t.Fatalf("other flags overwritten: %d", d.Flags)
	}
	if !apply(ToggleSafety).Safety {
		t.Fatal("did not restore safety")
	}
	if _, err := e.PlayerPersonalAction(id, PersonalAction{Kind: UseSkill, SkillID: 405}); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("unlearned use: %v", err)
	}
	if _, _, err := e.PlayerLoseHealth(id, 20, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PlayerBeginDeathPersistence(id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PlayerPersonalAction(id, PersonalAction{Kind: StartRest}); !errors.Is(err, ErrPlayerNotAlive) {
		t.Fatalf("rest during death = %v", err)
	}
}

func TestSecondWindUseAndRecovery(t *testing.T) {
	e := newPlayerEngine(t, nil)
	id := personalPlayer(t, e, 24, PlayerAbilityState{ID: 405, Ability: 50})
	use := PersonalAction{Kind: UseSkill, SkillID: 405}
	s, err := e.PlayerPersonalAction(id, use)
	// S=25, A=50. Gain 40+12+50. Duration 600 - 3*(25+37).
	if err != nil || s.Vitals.Vigor != 126 || s.Vitals.RestThreshold != 10 || s.Vitals.WindSeconds != 414 {
		t.Fatalf("explicit use: %+v, %v", s, err)
	}
	if _, err = e.PlayerPersonalAction(id, use); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("repeat use: %v", err)
	}
	if _, err = e.PlayerApplyExertion(id, 1220000, false); err != nil {
		t.Fatal(err)
	}
	if err = e.PlayerStartResting(id); err != nil {
		t.Fatal(err)
	}
	if _, err = e.PlayerSetRestThreshold(id, 70); err != nil {
		t.Fatal(err)
	}
	if _, err = e.PlayerApplyExertion(id, -50000, false); err != nil {
		t.Fatal(err)
	}
	if _, err = e.PlayerApplyRestExertion(id, -30000, 3); err != nil {
		t.Fatal(err)
	}
	submitMove(t, e, id, 1, MoveDirForward, 0, 0)
	e.Step()
	submitMove(t, e, id, 2, 0, 0, 0)
	steps(t, e, 414*20-2)
	v, _, _ := e.PlayerVitalsOf(id)
	if v.Vigor != 4 || v.Exertion != 0 || v.RestThreshold != 10 || v.WindSeconds != 1 {
		t.Fatalf("before expiration: %+v", v)
	}
	e.Step()
	v, _, _ = e.PlayerVitalsOf(id)
	if v.WindSeconds != 0 || v.RestThreshold != 90 {
		t.Fatalf("expiry: %+v", v)
	}
}
func TestSecondWindAutomaticStrictThreshold(t *testing.T) {
	for _, test := range []struct{ vigor, after, seconds int }{{28, 25, 0}, {27, 126, 414}} {
		e := newPlayerEngine(t, nil)
		id := personalPlayer(t, e, test.vigor, PlayerAbilityState{ID: 405, Ability: 50})
		got, err := e.PlayerApplyExertion(id, 30000, false)
		if err != nil || got.Vigor != test.after || got.WindSeconds != test.seconds {
			t.Fatalf("before=%d: %+v %v", test.vigor, got, err)
		}
	}
}

func TestFoodCapacityDecayAndWind(t *testing.T) {
	v := testVitals()
	v.Stomach = 77
	apple := Food{Nutrition: 10, Filling: 24}
	if got, err := PlanFood(v, 8, apple); !errors.Is(err, ErrActionDenied) || got != v {
		t.Fatalf("101: %+v %v", got, err)
	}
	if got, err := PlanFood(v, 9, apple); err != nil || got.Stomach != 100 || got.Vigor != 110 {
		t.Fatalf("100: %+v %v", got, err)
	}
	v.WindSeconds = 1
	v.RestThreshold = 10
	if got, err := PlanFood(v, 9, apple); !errors.Is(err, ErrActionDenied) || got != v {
		t.Fatalf("wind: %+v %v", got, err)
	}
	v.Mana = 1
	if got, err := PlanFood(v, 9, Food{Mana: 5}); err != nil || got.Mana != 6 || got.Vigor != 100 {
		t.Fatalf("mint: %+v %v", got, err)
	}
}

func TestSecondWindReconnect(t *testing.T) {
	e := newPlayerEngine(t, nil)
	v := testVitals()
	v.WindSeconds = 1
	v.RestThreshold = 10
	v.Vigor = 17
	snap, err := e.AddPlayerEntityWithRecovery(PlayerRecoveryBootstrap{CharacterID: 2, Vitals: v, RuntimeInputs: testRuntimeInputs(), Durable: PlayerDurableState{Advancement: []byte("{}"), Skills: []PlayerAbilityState{{ID: 405, Ability: 99}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.PlayerPersonalAction(snap.ID, PersonalAction{Kind: UseSkill, SkillID: 405}); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("relog reactivation: %v", err)
	}
	steps(t, e, 20)
	if got, _, _ := e.PlayerVitalsOf(snap.ID); got.WindSeconds != 0 || got.RestThreshold != 100 {
		t.Fatalf("recovery: %+v", got)
	}
}
