package persist

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

type grindClock struct{ captureTestTicker }

func (c *grindClock) NewTicker(time.Duration) sim.Ticker { return &c.captureTestTicker }

type grindRolls []uint64

func (r *grindRolls) Uint64() uint64 {
	if len(*r) == 0 {
		return 99
	}
	n := (*r)[0]
	*r = (*r)[1:]
	return n
}

// The partner takes one hit per 75 seconds and heals between hits.
// The first hit comes on swing 75 or, after one extra miss, on 76.
// Both paths exercise the ten-point limit and the next open window.
func TestTrainingGrindPG(t *testing.T) {
	t.Run("20HP", func(t *testing.T) { trainingGrindPG(t, 20) })
	t.Run("30HP", func(t *testing.T) { trainingGrindPG(t, 30) })
}

func trainingGrindPG(t *testing.T, baseHP int) {
	const spacing = 75
	firstHit := spacing
	if baseHP == 20 {
		firstHit++
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	pool, q := openPG(t)
	st, err := store.New(pool, newPGRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	cid := pgAccountChar(t, q, "trainee", "Trainee")
	target := pgAccountChar(t, q, "partner", "Partner")
	v, err := sim.NewPlayerVitals(25)
	if err != nil {
		t.Fatal(err)
	}
	v.HP, v.MaxHP, v.BaseMaxHP = baseHP, baseHP, baseHP
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE characters SET vitals=$1`, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO skill_protos (id,division,level,exertion,params,version) VALUES(430,1,1,1,'{}',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO character_skills (character_id,skill_id,ability,atrophy_flag) VALUES ($1,430,1,true)`, cid); err != nil {
		t.Fatal(err)
	}
	var rolls grindRolls
	checks := 900 / spacing
	groups := 9*checks + 8
	deadline := func(group int) int64 { return int64((group/checks+1)*900000 + (firstHit+1)*1000) }
	swings := func(group int) int {
		if group == 0 {
			return firstHit
		}
		return spacing
	}
	for group := range groups {
		for i := 1; i < swings(group); i++ {
			rolls = append(rolls, 99)
		}
		rolls = append(rolls, 0, 0, 0) // hit, minimum damage, select Punch
		if group%checks < 10 {
			rolls = append(rolls, 0, 0)
		}
		if group%checks == 0 {
			rolls = append(rolls, 0)
		}
	}
	var e *sim.Engine
	var service *Players
	clk := &grindClock{captureTestTicker{ch: make(chan time.Time)}}
	confirmed := make(chan sim.PlayerView, 1)
	failed := make(chan error, 1)
	e, err = sim.NewEngine(sim.EngineConfig{TickHz: 1}, sim.EngineDeps{
		Clock: clk, RNG: &rolls, Collision: liveDeathCollision{}, RunGate: captureTestRunGate{},
		Progression: sim.Progression{
			Lookup: func(ref sim.AbilityRef) (sim.AbilityProfile, bool) {
				return sim.AbilityProfile{School: 7, Level: 1, Chance: 50, Requisite: "might"}, ref.ID == 430 && !ref.Spell
			},
			NowMS:   func() int64 { return 1000 + int64(e.CurrentTick())*1000 },
			Submit:  func(c sim.PlayerChange) bool { return service.SubmitGain(c) },
			Changed: func(v sim.PlayerView) { confirmed <- v },
		}})
	if err != nil {
		t.Fatal(err)
	}
	service, err = NewPlayers(st, e, mustSaverForPersist(t), 2)
	if err != nil {
		t.Fatal(err)
	}
	service.Failed = func(_ sim.ChangeToken, err error) { failed <- err }
	attach := func(cid int64) sim.EntityID {
		boot, err := service.LoadPlayerBootstrap(ctx, cid)
		if err != nil {
			t.Fatal(err)
		}
		s, err := e.AddPlayerEntityWithRecovery(boot)
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	a, b := attach(cid), attach(target)
	if err := e.PlayerMarkActedSinceEntry(b); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() { cancel(); <-done; service.WaitGains() }()
	pct := int16(1)
	for group := range groups {
		for swing := 1; swing <= swings(group); swing++ {
			select {
			case clk.ch <- time.Time{}:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			r, err := e.EnqueuePlayerAttack(ctx, a, b)
			// Each window expiry takes an independent
			// character hold. Retry only a refused, uncharged admission.
			for errors.Is(err, sim.ErrPlayerBusy) {
				runtime.Gosched()
				r, err = e.EnqueuePlayerAttack(ctx, a, b)
			}
			if err != nil || r.Hit.Landed != (swing == swings(group)) {
				t.Fatalf("group %d swing %d: %+v %v", group, swing, r, err)
			}
		}
		if group%checks < 10 {
			pct++
			select {
			case v := <-confirmed:
				if v.Entity.ID != a || v.Durable.Skills[0].Ability != pct {
					t.Fatalf("published %+v", v)
				}
			case err := <-failed:
				t.Fatal(err)
			case <-ctx.Done():
				t.Fatal(group, ctx.Err())
			}
		}
		if _, err := e.EnqueuePlayerView(ctx, a); err != nil {
			t.Fatal(err)
		}
		// Once the window is full, even a landed hit must preserve
		// practice. Exercise the normal counter-only save path too.
		waiting := max(0, group%checks-9) * spacing
		if waiting > 0 {
			if err := service.SaveNow(ctx); err != nil {
				t.Fatal(err)
			}
		}
		rec, err := st.LoadPlayerBootstrapRecovery(ctx, cid)
		if err != nil || len(rec.Skills) != 1 || rec.Skills[0].Ability != pct {
			t.Fatalf("group %d wanted %d: %+v %v", group, pct, rec, err)
		}
		state, err := sim.DecodeAdvancement(rec.Advancement)
		if err != nil || state.Points != min(10, group%checks+1) || state.DueMS != deadline(group) || state.Swings != waiting {
			t.Fatalf("group %d advancement %+v %v", group, state, err)
		}
	}
	// Replaying a full live image after all the automatic writes must
	// preserve both the completed skill and the final practice window.
	if err := service.DrainChanges(ctx); err != nil {
		t.Fatal(err)
	}
	if service.SubmitGain(sim.PlayerChange{}) || len(service.permits) != 0 {
		t.Fatal("automatic changes admitted or leaked capacity after drain")
	}
	if err := service.SaveNow(ctx); err != nil {
		t.Fatal(err)
	}
	saved, err := st.LoadPlayerBootstrapRecovery(ctx, cid)
	if err != nil || len(saved.Skills) != 1 || saved.Skills[0].Ability != 99 {
		t.Fatal(saved, err)
	}
	window, err := sim.DecodeAdvancement(saved.Advancement)
	if err != nil || window.Points != 8 || window.DueMS != deadline(groups-1) {
		t.Fatal(window, err)
	}
	if pct != 99 || e.CurrentTick() != uint32(firstHit+(groups-1)*spacing) || len(rolls) != 0 {
		t.Fatal(pct, e.CurrentTick(), len(rolls))
	}
}

// Compare an ensemble to the sum of survival probabilities for the
// next improvement at each ability. Only stroke is learned. Space hits
// two seconds apart so the ten-point cap cannot affect this model.
func TestSeededWeaponCurve(t *testing.T) {
	var expected float64
	for pct := 1; pct < 99; pct++ {
		survival := 1.0
		for hit := 75; survival > 1e-10; hit++ {
			expected += survival
			gate := 75*max(50, min(100, 130-pct))/100 + hit/75
			if pct >= 50 {
				gate /= 5
			}
			survival *= 1 - 0.60*0.25*float64(min(99, gate))/101
		}
	}
	const samples = 96
	total := 0
	for seed := range samples {
		rng := simtest.NewRNG(uint64(seed))
		a := sim.Advancement{}
		pct := 1
		for swings := 1; pct < 99; swings++ {
			if swings > 1000000 {
				t.Fatalf("seed %d stalled at %d", seed, pct)
			}
			id, bonus, err := a.Swing(rng, 421, 452, true)
			if err != nil {
				t.Fatal(err)
			}
			if id == 0 {
				continue
			}
			total++
			if id != 421 {
				continue
			}
			now := int64(swings) * 2000
			a.Expire(now)
			pct, err = a.Practice(rng, now, 7, sim.Improvement{Ability: pct, Requisite: 25, Intellect: 25, Level: 1, Base: 20, Rate: 100, SwingBonus: bonus})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	actual := float64(total) / samples
	t.Logf("mean training checks %.1f, model %.1f", actual, expected)
	if actual < expected*.96 || actual > expected*1.04 {
		t.Fatalf("mean checks %.1f outside 4%% of %.1f", actual, expected)
	}
}
