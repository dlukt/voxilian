package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func restoreProfile(effect string, id uint16) SpellProfile {
	return SpellProfile{ID: id, School: 1, Level: 1, Mana: 4, Target: "player", Range: 16, Effect: effect, Min: 1, Max: 5}
}

func TestRestorativeSpells(t *testing.T) {
	// Caster karma is +20 and power 42 in every case. The first RNG draw
	// is the success roll, followed by the heal and optional newbie bonus.
	for _, tc := range []struct {
		effect                         string
		id                             uint16
		hp, missing, karma, roll, want int
	}{
		{"heal", 2, 40, 25, 60, 0, 6},
		{"heal", 2, 40, 25, -100, 0, 1},
		{"heal", 2, 25, 15, 0, 0, 5},
		{"heal", 2, 25, 20, 100, 4, 12},
		{"hospice", 41, 40, 20, 50, 6, 16},
		{"hospice", 41, 40, 20, -90, 0, 0},
		{"major_heal", 42, 60, 50, 80, 6, 37},
		{"major_heal", 42, 40, 4, 80, 6, 4},
	} {
		t.Run(tc.effect, func(t *testing.T) {
			s := restoreProfile(tc.effect, tc.id)
			e, a := casterFixture(t, 0, s)
			rng := &scriptRNG{vals: []uint64{0, uint64(tc.roll), 0}}
			e.rng = rng
			b := fighter(t, e, 2, world.Vec3{X: -1}, tc.hp, PlayerDurableState{Karma: int32(tc.karma)})
			if _, _, err := e.PlayerLoseHealth(b, tc.missing, false); err != nil {
				t.Fatal(err)
			}
			var ev CombatEvent
			e.combatEvents = func(c CombatEvent) { ev = c }
			payNow(t, e, a, b, s.ID)
			v, _, _ := e.PlayerVitalsOf(b)
			if v.HP != tc.hp-tc.missing+tc.want || ev.Amount != tc.want || ev.Target != b || ev.Effect != EffectHeal {
				t.Fatalf("hp %d, event %+v, want gain %d", v.HP, ev, tc.want)
			}
		})
	}
}

func TestHealNeedsMissingHealthAtAdmissionAndRelease(t *testing.T) {
	for i, effect := range []string{"heal", "hospice", "major_heal"} {
		s := restoreProfile(effect, uint16(i+2))
		s.CastMS = 500
		e, a := casterFixture(t, 0, s)
		if _, err := e.BeginCast(a, a, s.ID); !errors.Is(err, ErrActionDenied) {
			t.Errorf("%s full health: %v", effect, err)
			continue
		}
		steps(t, e, 40)
		v, _, _ := e.PlayerVitalsOf(a)
		if v.Mana != 20 {
			t.Fatal("charged on denial")
		}
		b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{})
		_, _, _ = e.PlayerLoseHealth(b, 2, false)
		var ev CombatEvent
		e.combatEvents = func(c CombatEvent) { ev = c }
		plan, err := e.BeginCast(a, b, s.ID)
		if err != nil || !plan.Roll.Success {
			t.Fatal(plan, err)
		}
		if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		_, _, _ = e.PlayerGainHealthNormal(b, 2)
		steps(t, e, int(plan.TranceTicks))
		v, _, _ = e.PlayerVitalsOf(a)
		if ev.Effect != EffectInterrupted || v.Mana != 17 {
			t.Fatal(effect, ev, v)
		}
	}
}
