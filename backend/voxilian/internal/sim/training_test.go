package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func testTraining(send func(PlayerChange) bool) Progression {
	return Progression{
		NowMS: func() int64 { return 1000 }, Submit: send,
		Lookup: func(ref AbilityRef) (AbilityProfile, bool) {
			if ref.Spell {
				return AbilityProfile{School: 1, Level: 1, Chance: 100, Requisite: "mysticism"}, ref.ID == 2
			}
			return AbilityProfile{School: 7, Level: 1, Chance: 100, Requisite: "might"}, ref.ID >= 401
		},
	}
}

func TestTrainingStagesGainThroughOwner(t *testing.T) {
	for _, outcome := range []ChangeOutcome{ChangeCommitted, ChangeAborted, ChangeUncertain} {
		var proposal PlayerChange
		offers := 0
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Progression: testTraining(func(c PlayerChange) bool { offers++; proposal = c; return offers > 1 })})
		v := testVitals()
		v.Vigor = 20
		snap, err := e.AddPlayerEntityWithRecovery(PlayerRecoveryBootstrap{CharacterID: 1, Vitals: v, RuntimeInputs: testRuntimeInputs(), Combat: CombatAttributes{Might: 30, Aim: 25, Agility: 20, Intellect: 10}, Durable: PlayerDurableState{Advancement: []byte("{}"), Skills: []PlayerAbilityState{{ID: 405, Ability: 7, AtrophyFlag: true}}}})
		if err != nil {
			t.Fatal(err)
		}
		id := snap.ID
		if _, err := e.PlayerPersonalAction(id, PersonalAction{Kind: UseSkill, SkillID: 405}); err != nil {
			t.Fatal(err)
		}
		if offers != 1 || proposal.After.Durable.Skills[0].Ability != 8 || proposal.After.Durable.Skills[0].AtrophyFlag {
			t.Fatalf("proposal %+v %d", proposal, offers)
		}
		if _, err := e.PlayerView(id); !errors.Is(err, ErrPlayerBusy) {
			t.Fatal(err)
		}
		// A full worker queue retries admission only and cannot reroll.
		token := proposal.Token
		steps(t, e, 5)
		if offers != 2 || proposal.Token != token {
			t.Fatalf("offers %d %+v", offers, proposal)
		}
		proposal.After.Durable.Skills[0].Ability = 99
		view, err := e.FinishPlayerChange(token, outcome)
		if outcome == ChangeUncertain {
			if !errors.Is(err, ErrPlayerRecoveryRequired) {
				t.Fatal(err)
			}
			continue
		}
		want := int16(7)
		if outcome == ChangeCommitted {
			want = 8
		}
		if err != nil || view.Durable.Skills[0].Ability != want {
			t.Fatalf("outcome %d, %+v %v", outcome, view, err)
		}
	}
}
func TestTrainingCountsOnlyResolvedCasts(t *testing.T) {
	for _, interrupt := range []bool{false, true} {
		var sent []PlayerChange
		p := healingSpell()
		p.Reagents = nil
		e, id := casterFixture(t, 0, p)
		e.progression = testTraining(func(c PlayerChange) bool { sent = append(sent, c); return true })
		plan, err := e.BeginCast(id, 0, 2)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		if len(sent) != 0 {
			t.Fatal("counted payment")
		}
		if interrupt {
			if _, _, err := e.PlayerLoseHealth(id, 2, false); err != nil {
				t.Fatal(err)
			}
		}
		steps(t, e, 30)
		if interrupt {
			if len(sent) != 0 {
				t.Fatal("counted interruption")
			}
		} else if len(sent) != 1 || sent[0].After.Durable.Spells[0].Ability != 81 {
			t.Fatal(sent)
		}
	}
}
func TestTrainingMissSwingAndSafeArea(t *testing.T) {
	for _, safe := range []bool{false, true} {
		flags := world.KillZone
		if safe {
			flags |= world.SafeDeath
		}
		var proposal PlayerChange
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{vals: []uint64{99, 0, 0, 0, 0}}, Clock: newManualClock(), Collision: &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return flags }}, Progression: testTraining(func(c PlayerChange) bool { proposal = c; return true })})
		a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Advancement: []byte(`{"weapon_swings":74,"weapon_prof":450}`), Skills: []PlayerAbilityState{{ID: 430, Ability: 3}}})
		b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{})
		hit, err := e.PlayerAttack(a, b)
		if err != nil || hit.Hit.Landed {
			t.Fatalf("attack %+v %v", hit, err)
		}
		if safe {
			if proposal.Token.Epoch != 0 {
				t.Fatal("safe death awarded")
			}
		} else if proposal.Token.EntityID != a || proposal.After.Durable.Skills[0].Ability != 4 {
			t.Fatalf("missing award %+v", proposal)
		}
	}
}
