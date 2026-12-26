package sim

import (
	"errors"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestLearnPointRequirement(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		points, intellect, available int
		known                        []int
		wantHave, wantNeed           int
		allow                        bool
	}{
		{"exact", 5, 25, 4, []int{49, 50, 51, 10}, 150, 150, true},
		{"short", 5, 25, 4, []int{48, 50, 51, 10}, 149, 150, false},
		{"one available", 5, 25, 1, []int{50}, 50, 50, true},
		{"two available", 5, 25, 2, []int{51, 48}, 99, 100, false},
		{"floor first", 1, 70, 2, []int{24, 26}, 50, 50, true},
		{"insufficient", 36, 10, 3, []int{99, 99, 99}, 297, 409, false},
		{"level one", 1, 10, 0, nil, 297, 164, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := LearnPoints(tc.points, tc.intellect, tc.available, tc.known)
			if err != nil || out.Have != tc.wantHave || out.Need != tc.wantNeed || out.Allowed != tc.allow {
				t.Fatalf("%+v %v", out, err)
			}
		})
	}
}

func TestTrainerAdmissionAndGateOrdering(t *testing.T) {
	for _, tc := range []struct {
		name    string
		x       float64
		karma   int32
		prereq  string
		known   int16
		allowed bool
	}{
		{"edge", 3, 30, `{"unlocks":["shalille_disciple"]}`, 70, true},
		{"no unlock", 2, 30, "{}", 70, false},
		{"karma", 2, 29, `{"unlocks":["shalille_disciple"]}`, 70, false},
		{"no foundation", 2, 30, `{"unlocks":["shalille_disciple"]}`, 0, false},
		{"insufficient", 2, 30, `{"unlocks":["shalille_disciple"]}`, 30, false},
		{"too far", 3.001, 30, `{"unlocks":["shalille_disciple"]}`, 70, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testTraining(func(PlayerChange) bool { return false })
			cfg.Available = func(school, level int) int { return 1 }
			cfg.Lookup = func(ref AbilityRef) (AbilityProfile, bool) {
				return AbilityProfile{School: 1, Level: int(ref.ID), Requisite: "might", Chance: 50}, ref.Spell && ref.ID >= 2 && ref.ID <= 3
			}
			rng := &scriptRNG{vals: []uint64{15, 0}}
			e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Progression: cfg})
			d := PlayerDurableState{Karma: tc.karma, Advancement: []byte(tc.prereq)}
			if tc.known > 0 {
				d.Spells = []PlayerAbilityState{{ID: 2, Ability: tc.known}}
			}
			id := fighter(t, e, 1, world.Vec3{}, 40, d)
			roster := []AbilityRef{{ID: 3, Spell: true}}
			npc, err := e.AddTrainer(1, world.Vec3{X: tc.x}, roster)
			if err != nil {
				t.Fatal(err)
			}
			roster[0].ID = 2
			for _, bad := range []Lesson{{id, npc.ID, 3, 2}, {id, npc.ID, 2, 1}, {id, npc.ID, 32771, 1}} {
				if _, err := e.BeginLesson(bad); !errors.Is(err, ErrActionDenied) {
					t.Fatal(bad, err)
				}
			}
			msg := Lesson{id, npc.ID, 3, 1}
			proposal, err := e.BeginLesson(msg)
			if !tc.allowed {
				if !errors.Is(err, ErrActionDenied) || rng.at != 0 {
					t.Fatalf("denied %v draws %d", err, rng.at)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			after, err := e.FinishPlayerChange(proposal.Token, ChangeCommitted)
			if err != nil || len(after.Durable.Spells) != 2 || after.Durable.Spells[1].Ability != 15 {
				t.Fatalf("lesson %+v %v", after, err)
			}
			state, err := DecodeAdvancement(after.Durable.Advancement)
			if err != nil || state.Points != 2 || state.DueMS != 901000 {
				t.Fatal(state, err)
			}
			if _, err := e.BeginLesson(msg); !errors.Is(err, ErrActionDenied) || rng.at != 2 {
				t.Fatal("repeat", err, rng.at)
			}
		})
	}
}
func TestLessonRosterAndSkillNamespace(t *testing.T) {
	cfg := testTraining(func(PlayerChange) bool { return true })
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Progression: cfg})
	id := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{})
	ref := AbilityRef{ID: 421}
	if _, err := e.AddTrainer(3, world.Vec3{}, []AbilityRef{ref, ref}); err == nil {
		t.Fatal("duplicate roster")
	}
	npc, err := e.AddTrainer(3, world.Vec3{}, []AbilityRef{ref})
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.BeginLesson(Lesson{id, npc.ID, 32768 + 421, 1})
	if err != nil {
		t.Fatal(err)
	}
	a, err := DecodeAdvancement(c.After.Durable.Advancement)
	if err != nil || a.Points != 4 || len(c.After.Durable.Spells) != 0 || len(c.After.Durable.Skills) != 1 || c.After.Durable.Skills[0].Ability != 7 {
		t.Fatalf("%+v %v", c, err)
	}
}
