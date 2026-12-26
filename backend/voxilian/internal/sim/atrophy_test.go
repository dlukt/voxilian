package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestAdvancementExpiryWhileIdle(t *testing.T) {
	for _, on := range []bool{false, true} {
		now := int64(1000)
		var work []PlayerChange
		cfg := testTraining(func(c PlayerChange) bool { work = append(work, c); return true })
		cfg.Atrophy = on
		cfg.NowMS = func() int64 { return now }
		rng := &scriptRNG{vals: []uint64{0}}
		e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Progression: cfg})
		id := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{
			Advancement: []byte(`{"adv_points":9,"adv_timer_due":1001,"gain_chance":-10}`),
			Skills:      []PlayerAbilityState{{ID: 421, Ability: 50, AtrophyFlag: true}, {ID: 452, Ability: 17}},
			Spells:      []PlayerAbilityState{{ID: 2, Ability: 20, AtrophyFlag: true}},
		})
		before, _, _ := e.PlayerVitalsRuntimeOf(id)
		steps(t, e, 20)
		if len(work) > 0 || rng.at != 0 {
			t.Fatal("expired early")
		}
		now++
		steps(t, e, 20)
		if len(work) != 1 {
			t.Fatalf("expiry count %d", len(work))
		}
		v, err := e.FinishPlayerChange(work[0].Token, ChangeCommitted)
		if err != nil {
			t.Fatal(err)
		}
		current, _, _ := e.PlayerVitalsRuntimeOf(id)
		if current.ActedSinceEntry != before.ActedSinceEntry {
			t.Fatal("idle timer marked player as active")
		}
		s, err := DecodeAdvancement(v.Durable.Advancement)
		if err != nil || s.Points != 0 || s.DueMS != 0 || s.GainChance != -10 {
			t.Fatal(s, err)
		}
		wantSkill, wantSpell, draws := int16(50), int16(20), 0
		if on {
			wantSkill, wantSpell, draws = 49, 18, 2
		}
		if v.Entity.ID != id || v.Durable.Skills[0].Ability != wantSkill || v.Durable.Skills[1].Ability != 17 || v.Durable.Spells[0].Ability != wantSpell || !v.Durable.Skills[1].AtrophyFlag || rng.at != draws {
			t.Fatalf("on=%t %+v draws=%d", on, v.Durable, rng.at)
		}
		steps(t, e, 100)
		if len(work) != 1 {
			t.Fatal("repeated expiry")
		}
	}
}
