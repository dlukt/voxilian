package sim

import (
	"bytes"
	"errors"
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestTrialJourneysAndLessons(t *testing.T) {
	for _, tc := range []struct {
		name, unlock     string
		school           int
		giver, recipient uint16
		karma            int32
		hours            int64
	}{
		{"shalille", "shalille_disciple", 1, 2001, 2002, 30, 3},
		{"qor", "qor_disciple", 2, 2002, 2001, -30, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := int64(10000)
			cfg := testTraining(func(PlayerChange) bool { return false })
			cfg.NowMS = func() int64 { return now }
			cfg.Lookup = func(ref AbilityRef) (AbilityProfile, bool) {
				return AbilityProfile{School: tc.school, Level: int(ref.ID), Requisite: "might", Chance: 50}, ref.Spell && ref.ID >= 2 && ref.ID <= 3
			}
			cfg.Available = func(int, int) int { return 1 }
			e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Progression: cfg})
			d := PlayerDurableState{Karma: tc.karma, Spells: []PlayerAbilityState{{ID: 2, Ability: 80}}, Advancement: []byte(`{"other":9999999999999999999,"unlocks":["elsewhere"]}`)}
			a := fighter(t, e, 1, world.Vec3{}, 40, d)
			trainer := func(id uint16, x float64) EntityID {
				n, err := e.AddTrainer(id, world.Vec3{X: x}, []AbilityRef{{ID: 3, Spell: true}})
				if err != nil {
					t.Fatal(err)
				}
				return n.ID
			}
			source, target := trainer(tc.giver, 3), trainer(tc.recipient, 10)
			start := TrialVisit{a, source, tc.name}
			deliver := TrialVisit{a, target, tc.name}
			lesson := Lesson{a, source, 3, 1}
			reject := func(in TrialVisit) {
				t.Helper()
				if _, err := e.BeginTrial(in); !errors.Is(err, ErrActionDenied) {
					t.Fatal(in, err)
				}
			}
			noLesson := func() {
				t.Helper()
				if _, err := e.BeginLesson(lesson); !errors.Is(err, ErrActionDenied) {
					t.Fatal("lesson before return", err)
				}
			}
			travel := func(x float64) {
				t.Helper()
				if err := e.SetPosition(a, world.Vec3{X: x}); err != nil {
					t.Fatal(err)
				}
			}
			noLesson()
			reject(TrialVisit{a, source, "forged"})
			reject(TrialVisit{a, a, tc.name})
			reject(TrialVisit{a, trainer(2007, 1), tc.name})
			travel(8)
			reject(deliver)
			reject(start)
			travel(0)
			state := trialStep(t, e, start, ChangeAborted)
			if len(state.trials) != 0 {
				t.Fatal(state)
			}
			state = trialStep(t, e, start, ChangeCommitted)
			due := now + tc.hours*3600000
			if p := state.trials[tc.name]; p.Step != 1 || p.DeadlineMS != due || p.Credited {
				t.Fatal(p)
			}
			now++
			if reply, err := e.BeginTrial(start); err != nil || reply.Change != nil || reply.Text == "" {
				t.Fatal(reply, err)
			}
			travel(8)
			now = due
			reject(deliver)
			travel(0)
			trialStep(t, e, start, ChangeCommitted)
			travel(8)
			now += tc.hours*3600000 - 1
			state = trialStep(t, e, deliver, ChangeCommitted)
			if p := state.trials[tc.name]; p.Step != 2 || p.DeadlineMS != now+3*3600000 || p.Credited {
				t.Fatal(p)
			}
			reject(deliver)
			travel(0)
			noLesson()
			state = trialStep(t, e, start, ChangeAborted)
			if state.unlocked(tc.unlock) {
				t.Fatal("aborted unlock")
			}
			noLesson()
			state = trialStep(t, e, start, ChangeCommitted)
			if !state.unlocked(tc.unlock) || !state.unlocked("elsewhere") || len(state.trials) > 0 || state.Points != 0 || !bytes.Equal(state.extra["other"], []byte("9999999999999999999")) {
				t.Fatal(state)
			}
			if out, err := e.BeginTrial(start); err != nil || out.Change != nil || out.Text == "" {
				t.Fatal(out, err)
			}
			plan, err := e.BeginLesson(lesson)
			if err != nil {
				t.Fatal(err)
			}
			after, err := e.FinishPlayerChange(plan.Token, ChangeCommitted)
			if err != nil || len(after.Durable.Spells) != 2 || after.Durable.Spells[1].ID != 3 {
				t.Fatal(after, err)
			}
		})
	}
}

func trialStep(t *testing.T, e *Engine, in TrialVisit, result ChangeOutcome) Advancement {
	t.Helper()
	r, err := e.BeginTrial(in)
	if err != nil || r.Text == "" || r.Change == nil || len(r.Change.Debits) > 0 {
		t.Fatal("visit", in, r, err)
	}
	if _, err = e.BeginTrial(in); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal("overlap", err)
	}
	after, err := e.FinishPlayerChange(r.Change.Token, result)
	if err != nil {
		t.Fatal(err)
	}
	state, err := DecodeAdvancement(after.Durable.Advancement)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestTrialStateValidation(t *testing.T) {
	for _, bad := range []string{
		`{"unlocks":null}`, `{"unlocks":[15]}`, `{"lesson_trials":null}`,
		`{"lesson_trials":{"other":{"step":1,"deadline_ms":1}}}`,
		`{"lesson_trials":{"qor":{"step":1,"deadline_ms":1,"credited":true}}}`,
		`{"lesson_trials":{"shalille":{"step":3,"deadline_ms":1}}}`,
		`{"lesson_trials":{"scimitar":{"step":4,"deadline_ms":1}}}`,
		`{"lesson_trials":{"scimitar":{"step":0,"deadline_ms":1}}}`,
		`{"lesson_trials":{"scimitar":{"step":2,"deadline_ms":0}}}`,
		`{"lesson_trials":{"scimitar":{"step":2,"deadline_ms":123}},"unlocks":["scimitar"]}`,
	} {
		if _, err := DecodeAdvancement([]byte(bad)); !errors.Is(err, ErrInvalidAdvancement) {
			t.Fatal(bad, err)
		}
	}
	cfg := testTraining(func(PlayerChange) bool { return false })
	now := int64(0)
	cfg.NowMS = func() int64 { return now }
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Progression: cfg})
	a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{})
	npc, err := e.AddTrainer(2001, world.Vec3{}, []AbilityRef{{ID: 2, Spell: true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, ms := range []int64{-1, 0, math.MaxInt64} {
		now = ms
		if _, err := e.BeginTrial(TrialVisit{a, npc.ID, "shalille"}); !errors.Is(err, ErrActionDenied) {
			t.Fatal(ms, err)
		}
	}
}
