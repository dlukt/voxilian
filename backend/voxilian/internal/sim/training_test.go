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

func TestWeaponMissUnlocksChecksAndFailedRollKeepsPractice(t *testing.T) {
	for _, safe := range []bool{false, true} {
		flags := world.KillZone
		if safe {
			flags |= world.SafeDeath
		}
		var proposal PlayerChange
		rng := &scriptRNG{vals: []uint64{
			99,              // 75 misses, no skill roll
			0, 0, 0, 0, 100, // 76 hits, Punch fails the second roll
			0, 0, 0, 0, 0, 0, // 77 hits and improves Punch
		}}
		e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(),
			Collision:   &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return flags }},
			Progression: testTraining(func(c PlayerChange) bool { proposal = c; return true })})
		a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Advancement: []byte(`{"weapon_swings":74,"weapon_prof":450}`), Skills: []PlayerAbilityState{{ID: 430, Ability: 3}}})
		b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{})
		for swing := 75; swing <= 77; swing++ {
			hit, err := e.PlayerAttack(a, b)
			if err != nil || hit.Hit.Landed != (swing > 75) {
				t.Fatalf("swing %d: %+v %v", swing, hit, err)
			}
			if !safe && swing == 77 {
				if proposal.Token.EntityID != a || proposal.After.Durable.Skills[0].Ability != 4 {
					t.Fatalf("no gain on next hit: %+v", proposal)
				}
				break
			}
			if proposal.Token.Epoch != 0 || (swing == 75 && rng.at != 1) {
				t.Fatalf("unexpected roll or gain at swing %d, safe=%v", swing, safe)
			}
			view, err := e.PlayerView(a)
			if err != nil {
				t.Fatal(err)
			}
			state, err := DecodeAdvancement(view.Durable.Advancement)
			want := swing
			if safe {
				want = 74
			}
			if err != nil || state.Swings != want || state.WeaponPractice().Swings != min(want, 75) {
				t.Fatalf("swing %d: saved %d, practice %+v, %v", swing, state.Swings, state.WeaponPractice(), err)
			}
			steps(t, e, 20)
		}
	}
}

func TestRejectedDamageCannotTrainAWeapon(t *testing.T) {
	training := testTraining(func(PlayerChange) bool { t.Fatal("unexpected gain"); return false })
	training.Practiced = func(_ EntityID, w WeaponPractice) { t.Fatal("unexpected practice", w) }
	// No death worker is available to accept this lethal hit.
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(),
		Collision: &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return world.KillZone }}, Progression: training})
	a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{
		Advancement: []byte(`{"weapon_swings":74,"weapon_prof":450}`), Skills: []PlayerAbilityState{{ID: 430, Ability: 10}}})
	b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{})
	if _, _, err := e.PlayerLoseHealth(b, 39, false); err != nil {
		t.Fatal(err)
	}
	if hit, err := e.PlayerAttack(a, b); !errors.Is(err, ErrPlayerBusy) || !hit.Hit.Landed {
		t.Fatal("expected a rejected lethal hit", hit, err)
	}
	view, err := e.PlayerView(a)
	if err != nil {
		t.Fatal(err)
	}
	if state, err := DecodeAdvancement(view.Durable.Advancement); err != nil || state.Swings != 74 {
		t.Fatal("counted rejected swing", state.Swings, err)
	}
}

func TestWeaponPracticeReportsCountedSwingsAndCommittedReset(t *testing.T) {
	for _, outcome := range []ChangeOutcome{ChangeCommitted, ChangeAborted, ChangeUncertain} {
		var proposal PlayerChange
		var updates []WeaponPractice
		var owner EntityID
		training := testTraining(func(c PlayerChange) bool { proposal = c; return true })
		training.Practiced = func(id EntityID, progress WeaponPractice) {
			owner = id
			updates = append(updates, progress)
		}
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{vals: []uint64{99, 0, 0, 0, 0, 0, 0}}, Clock: newManualClock(),
			Collision: &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return world.KillZone }}, Progression: training})
		a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{
			Advancement: []byte(`{"weapon_swings":73,"weapon_prof":450}`), Skills: []PlayerAbilityState{{ID: 430, Ability: 10}}})
		b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{})
		if hit, err := e.PlayerAttack(a, b); err != nil || hit.Hit.Landed {
			t.Fatal("wanted a legal miss", hit, err)
		}
		if _, err := e.PlayerAttack(a, b); !errors.Is(err, ErrCombatCooldown) {
			t.Fatal("expected cooldown", err)
		}
		if len(updates) != 1 || owner != a || updates[0] != (WeaponPractice{Proficiency: 450, Swings: 74, Threshold: 75}) {
			t.Fatal("practice must exclude the rejected swing", updates)
		}
		steps(t, e, 20)
		if hit, err := e.PlayerAttack(a, b); err != nil || !hit.Hit.Landed || proposal.Token.EntityID != a || len(updates) != 1 {
			t.Fatal("published held improvement", err, updates)
		}
		_, err := e.FinishPlayerChange(proposal.Token, outcome)
		if outcome == ChangeCommitted {
			if err != nil || len(updates) != 2 || updates[1] != (WeaponPractice{Proficiency: 450, Threshold: 75}) {
				t.Fatal("missing reset after gain", err, updates)
			}
		} else if len(updates) != 1 {
			t.Fatal("published a rejected improvement", updates)
		}
	}
}

func TestWeaponPracticeStartsAt75RegardlessOfHP(t *testing.T) {
	for _, tc := range []struct {
		base, current, maxHP, saved int
	}{
		{20, 20, 20, 0},
		{20, 15, 20, 25},
		{20, 20, 20, 75},
		{29, 34, 34, 100},
		{30, 2, 30, 25},
	} {
		var proposal PlayerChange
		var last WeaponPractice
		training := testTraining(func(c PlayerChange) bool { proposal = c; return true })
		training.Practiced = func(_ EntityID, w WeaponPractice) { last = w }
		rng := &scriptRNG{vals: []uint64{0, 0, 0, 0}}
		e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Progression: training})
		saved, err := (Advancement{Proficiency: 450, Swings: tc.saved}).Encode()
		if err != nil {
			t.Fatal(err)
		}
		id := fighter(t, e, 1, world.Vec3{}, tc.base, PlayerDurableState{
			Advancement: saved, Skills: []PlayerAbilityState{{ID: 430, Ability: 10}}})
		p := entOf(t, e, id)
		p.vitals.HP, p.vitals.MaxHP = tc.current, tc.maxHP
		attempt := practiceUse{ref: AbilityRef{ID: 430}, proficiency: 450, landed: true, targetLevel: 23}
		until := max(1, 75-tc.saved)
		for i := 1; i < until; i++ {
			e.train(p, attempt)
			if rng.at != 0 || last.Threshold != 75 || last.Swings != tc.saved+i {
				t.Fatalf("base %d, swing %d: premature check or wrong count %+v", tc.base, tc.saved+i, last)
			}
		}
		e.train(p, attempt)
		if proposal.Token.EntityID != id || proposal.After.Durable.Skills[0].Ability != 11 {
			t.Fatalf("base %d: no Punch gain proposed after %d more swings", tc.base, until)
		}
		if _, err := e.FinishPlayerChange(proposal.Token, ChangeCommitted); err != nil || last.Swings != 0 || last.Threshold != 75 {
			t.Fatal("committed count", last, err)
		}
	}
}

func TestBaseHPChangesDoNotTriggerWeaponPractice(t *testing.T) {
	training := testTraining(func(PlayerChange) bool { t.Fatal("unexpected award"); return false })
	training.Practiced = func(_ EntityID, w WeaponPractice) { t.Fatal("unexpected practice update", w) }
	rng := &scriptRNG{vals: []uint64{1}}
	e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Progression: training})
	id := fighter(t, e, 1, world.Vec3{}, 29, PlayerDurableState{Advancement: []byte(`{"weapon_swings":25,"weapon_prof":450}`)})
	for _, amount := range []int{1, 1, -2} {
		if _, _, err := e.PlayerAdjustBaseMaxHP(id, amount, 50); err != nil {
			t.Fatal(err)
		}
	}
	a, err := DecodeAdvancement(entOf(t, e, id).durable.Advancement)
	if err != nil || rng.at != 0 || a.Swings != 25 || a.Proficiency != 450 {
		t.Fatal("base HP changed practice", rng.at, a, err)
	}
}
