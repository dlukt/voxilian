package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestKillHighmarkAndStrictRoll(t *testing.T) {
	v := testVitals()
	v.BaseMaxHP, v.MaxHP, v.HP, v.Vigor = 40, 47, 18, 70
	credit := KillCredit{DidDamage: true, Level: 55, TookDamage: true, KillingBlow: true}
	// Initial chance 2, +3 for a contested kill, +3 opponent bonus.
	for _, tc := range []struct {
		draw uint64
		gain bool
	}{{6, true}, {7, false}, {929, false}, {930, true}} {
		r := &scriptRNG{vals: []uint64{tc.draw}}
		next, err := PlanHPGain(r, v, 25, 2, credit)
		if err != nil || next.Highmark != 930 || r.at != 1 || next.Gained != tc.gain {
			t.Fatalf("draw %d: %+v %v", tc.draw, next, err)
		}
		if tc.gain {
			if next.Vitals.BaseMaxHP != 41 || next.Vitals.HP != 48 || next.Vitals.MaxHP != 48 || next.Vitals.Vigor != 200 || next.GainChance != -32 {
				t.Fatalf("gain: %+v", next)
			}
		} else if next.Vitals != v || next.GainChance != 5 {
			t.Fatal(next)
		}
	}
}

func TestKillEligibility(t *testing.T) {
	for _, tc := range []struct {
		name                                  string
		base, hp, stam, level                 int
		monster, took, blow, damaged, blocked bool
		want, draws                           int
	}{
		{"newbie", 20, 20, 20, 22, true, false, true, true, false, 3, 1},
		{"assist", 40, 40, 50, 45, false, true, false, true, false, 2, 1},
		{"near level", 40, 40, 50, 36, true, true, true, true, false, 1, 0},
		{"too low", 40, 40, 50, 35, true, true, true, true, false, 0, 0},
		{"near player", 40, 40, 50, 40, false, true, true, true, false, 0, 0},
		{"buff", 40, 81, 35, 55, true, true, true, true, false, 1, 0},
		{"twice", 40, 80, 35, 55, true, true, true, true, false, 3, 1},
		{"stronger than buff", 40, 81, 35, 81, true, true, true, true, false, 3, 1},
		{"no damage", 20, 20, 50, 80, true, true, true, false, false, 0, 0},
		{"excluded", 20, 20, 50, 80, true, true, true, true, true, 0, 0},
		{"stam cap", 110, 110, 10, 140, true, true, true, true, false, 3, 0},
		{"hard cap", 150, 150, 70, 200, true, true, true, true, false, 3, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := testVitals()
			v.BaseMaxHP, v.MaxHP, v.HP = tc.base, tc.hp, tc.hp
			r := &scriptRNG{vals: []uint64{60}}
			out, err := PlanHPGain(r, v, tc.stam, 0, KillCredit{Level: tc.level, Monster: tc.monster, DidDamage: tc.damaged, TookDamage: tc.took, KillingBlow: tc.blow, Ineligible: tc.blocked})
			if err != nil || out.GainChance != tc.want || r.at != tc.draws || out.Vitals != v {
				t.Fatalf("%+v, draws=%d %v", out, r.at, err)
			}
		})
	}
}

func TestEligibleKillWaitsForCommitAndCreditsAssists(t *testing.T) {
	r := new(fakeDeathReservation)
	var awards []PlayerChange
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return world.KillZone }}, Progression: testTraining(func(c PlayerChange) bool { awards = append(awards, c); return true }), DeathRuntime: DeathRuntime{Cost: 90, NowSeconds: func() int64 { return 1000 }, Underworld: world.Vec3{X: 512}, Reserve: func() (ImmediateDeathWorkReservation, error) { return r, nil }}})
	a := fighter(t, e, 1, world.Vec3{}, 20, PlayerDurableState{})
	partner := fighter(t, e, 2, world.Vec3{}, 20, PlayerDurableState{})
	victim := fighter(t, e, 3, world.Vec3{}, 50, PlayerDurableState{})
	r = newFakeReservation(e, victim)
	if _, _, err := e.PlayerLoseHealth(victim, 48, false); err != nil {
		t.Fatal(err)
	}
	if res, err := e.PlayerAttack(partner, victim); err != nil || res.Killed || res.Applied != 1 {
		t.Fatalf("assist %+v %v", res, err)
	}
	res, err := e.PlayerAttack(a, victim)
	if err != nil || !res.Killed || len(awards) != 0 {
		t.Fatalf("premature %+v %v", res, err)
	}
	c := r.gotCapture
	done := ImmediateDeathCompletion{Token: c.Token, Placement: c.Placement, Vitals: c.Vitals, Durable: c.Durable, RuntimeInputs: r.gotInputs}
	invalid := done
	invalid.Token.EntityID = a
	if _, _, err := e.PlayerAcceptImmediateDeathCompletion(invalid); err == nil || len(awards) != 0 {
		t.Fatal("unconfirmed kill")
	}
	for range 2 {
		if _, _, err := e.PlayerAcceptImmediateDeathCompletion(done); err != nil {
			t.Fatal(err)
		}
		if len(awards) != 2 {
			t.Fatalf("awards %+v", awards)
		}
	}
	for i, id := range []EntityID{a, partner} {
		if awards[i].Token.EntityID != id || awards[i].After.Status.Vitals.BaseMaxHP != 21 {
			t.Fatal(awards[i])
		}
		v, err := e.FinishPlayerChange(awards[i].Token, ChangeCommitted)
		if err != nil || v.Status.Vitals.HP != 21 {
			t.Fatalf("milestone %+v %v", v, err)
		}
	}
}
