package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestTrialHuntConfirmedStages(t *testing.T) {
	now := int64(10000000)
	var awards []PlayerChange
	var kills []MobDefeat
	var notices []EntityID
	cfg := testTraining(func(c PlayerChange) bool { awards = append(awards, c); return true })
	cfg.NowMS = func() int64 { return now }
	var seq byte
	ids := map[uint16][]EntityID{}
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Progression: cfg, WorldEvents: func(ev WorldEvent) {
		if !ev.Removed && ev.Kind == KindHostile {
			ids[ev.Proto] = append(ids[ev.Proto], ev.Entity)
		}
	}, Notice: func(id EntityID, text string) { notices = append(notices, id) }, DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now / 1000 }}, MobKills: func() (MobPermit, bool) {
		seq++
		return MobPermit{Operation: [16]byte{seq}, Submit: func(d MobDefeat) { kills = append(kills, d) }}, true
	}})
	orc, yeti := creature(1007, 0), creature(1069, 0)
	orc.Spawns[0].Count, yeti.Spawns[0].Count = 6, 5
	if err := e.InstallPopulation([]MobProfile{orc, yeti}); err != nil {
		t.Fatal(err)
	}
	trainer, err := e.AddTrainer(2007, world.Vec3{}, []AbilityRef{{ID: 453}})
	if err != nil {
		t.Fatal(err)
	}
	id := fighter(t, e, 1, world.Vec3{}, 70, PlayerDurableState{})
	partner := fighter(t, e, 2, world.Vec3{}, 70, PlayerDurableState{})
	visit := TrialVisit{id, trainer.ID, "scimitar"}
	a, _ := e.registry.lookup(id)
	b, _ := e.registry.lookup(partner)
	strike := func(proto uint16, assist bool) func() {
		t.Helper()
		target := ids[proto][0]
		ids[proto] = ids[proto][1:]
		v, _ := e.registry.lookup(target)
		first := a
		if assist {
			if _, err := e.damageMob(a, v, 1, 0); err != nil {
				t.Fatal(err)
			}
			first = b
		}
		n := len(kills)
		if hit, err := e.damageMob(first, v, 200, 0); err != nil || !hit.Killed || len(kills) != n+1 {
			t.Fatal(hit, err)
		}
		k := kills[n]
		return func() {
			t.Helper()
			objects := []GroundObject{{Kind: KindMobCorpse, Mob: proto, ID: int64(1 + n), Position: k.Position, ExpiresAt: k.At + 180}}
			if err := e.FinishMobDefeat(k.Token, objects); err != nil {
				t.Fatal(err)
			}
			if err := e.FinishMobDefeat(k.Token, objects); err == nil {
				t.Fatal("duplicate completion accepted")
			}
		}
	}
	old := strike(1007, false)
	state := trialStep(t, e, visit, ChangeCommitted)
	if state.trials["scimitar"].Step != 1 {
		t.Fatal(state)
	}
	old()
	strike(1069, false)()
	strike(1007, true)()
	delayed := strike(1007, false)
	now = state.trials["scimitar"].DeadlineMS
	state = trialStep(t, e, visit, ChangeCommitted)
	delayed()
	if len(awards) > 0 || len(notices) > 0 {
		t.Fatal("retroactive credit", awards, notices)
	}
	if r, err := e.BeginTrial(visit); err != nil || r.Change != nil {
		t.Fatal(r, err)
	}
	strike(1007, false)()
	if len(awards) != 1 {
		t.Fatal(awards)
	}
	if _, err := e.FinishPlayerChange(awards[0].Token, ChangeAborted); err != nil || len(notices) > 0 {
		t.Fatal(err, notices)
	}
	awards = nil
	lesson := Lesson{id, trainer.ID, 32768 + 453, 1}
	for i, proto := range []uint16{1007, 1069, 1069} {
		if _, err := e.BeginLesson(lesson); !errors.Is(err, ErrActionDenied) {
			t.Fatal("early lesson", err)
		}
		accept := strike(proto, false)
		if len(awards) != i {
			t.Fatal("speculative grant")
		}
		accept()
		if len(awards) != i+1 || len(notices) != i {
			t.Fatal(awards, notices)
		}
		if _, err := e.BeginTrial(visit); !errors.Is(err, ErrPlayerBusy) {
			t.Fatal("unfenced", err)
		}
		view, err := e.FinishPlayerChange(awards[i].Token, ChangeCommitted)
		if err != nil || len(notices) != i+1 || notices[i] != id {
			t.Fatal(err, notices)
		}
		state, err = DecodeAdvancement(view.Durable.Advancement)
		if err != nil || !state.trials["scimitar"].Credited || state.trials["scimitar"].Step != i+1 {
			t.Fatal(err, state)
		}
		if i == 1 {
			strike(1069, false)()
			if len(awards) != 2 {
				t.Fatal("second kill counted before return")
			}
		}
		now += 20000
		state = trialStep(t, e, visit, ChangeCommitted)
		if i != 2 {
			p := state.trials["scimitar"]
			if p.Step != i+2 || p.Credited || p.DeadlineMS != now+12*3600000 {
				t.Fatal(p)
			}
		}
	}
	if !state.unlocked("scimitar") || len(state.trials) > 0 {
		t.Fatal(state)
	}
	l, err := e.BeginLesson(lesson)
	if err != nil {
		t.Fatal(err)
	}
	if view, err := e.FinishPlayerChange(l.Token, ChangeCommitted); err != nil || len(view.Durable.Skills) != 1 || view.Durable.Skills[0].ID != 453 {
		t.Fatal(view, err)
	}
}

func TestTrialHuntCreditAndMilestoneAreAtomic(t *testing.T) {
	for _, tc := range []string{"confirmed", "late", "uncertain"} {
		t.Run(tc, func(t *testing.T) {
			var proposed []PlayerChange
			var d MobDefeat
			var notices int
			now := int64(10000000)
			cfg := testTraining(func(c PlayerChange) bool { proposed = append(proposed, c); return true })
			cfg.NowMS = func() int64 { return now }
			e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Progression: cfg,
				DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now / 1000 }},
				Notice:       func(EntityID, string) { notices++ }, MobKills: func() (MobPermit, bool) {
					return MobPermit{Operation: [16]byte{22}, Submit: func(k MobDefeat) { d = k }}, true
				}})
			m := creature(1007, 0)
			m.Karma = -100
			if err := e.InstallPopulation([]MobProfile{m}); err != nil {
				t.Fatal(err)
			}
			trainer, err := e.AddTrainer(2007, world.Vec3{}, []AbilityRef{{ID: 453}})
			if err != nil {
				t.Fatal(err)
			}
			id := fighter(t, e, 1, world.Vec3{}, 20, PlayerDurableState{})
			active := trialStep(t, e, TrialVisit{id, trainer.ID, "scimitar"}, ChangeCommitted)
			a, _ := e.registry.lookup(id)
			b, _ := e.registry.lookup(1)
			if hit, err := e.damageMob(a, b, 100, 0); err != nil || !hit.Killed {
				t.Fatal(hit, err)
			}
			if tc == "late" {
				now = active.trials["scimitar"].DeadlineMS
			}
			if err := e.FinishMobDefeat(d.Token, []GroundObject{{Kind: KindMobCorpse, Mob: d.Mob, ID: 77, ExpiresAt: d.At + 180}}); err != nil {
				t.Fatal(err)
			}
			if len(proposed) != 1 || notices != 0 {
				t.Fatal(proposed, notices)
			}
			prop := proposed[0]
			st, err := DecodeAdvancement(prop.After.Durable.Advancement)
			if err != nil || prop.After.Status.Vitals.BaseMaxHP != 21 || prop.After.Durable.Karma != 1 || st.KarmaRemainder != 50 || st.trials["scimitar"].Credited != (tc != "late") {
				t.Fatal(err, st, prop.After)
			}
			if tc == "uncertain" {
				if _, err := e.FinishPlayerChange(prop.Token, ChangeUncertain); !errors.Is(err, ErrPlayerRecoveryRequired) || notices != 0 {
					t.Fatal(err, notices)
				}
				return
			}
			if _, err := e.FinishPlayerChange(prop.Token, ChangeCommitted); err != nil || (notices == 1) != (tc == "confirmed") {
				t.Fatal(err, notices)
			}
		})
	}
}
