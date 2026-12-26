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

func TestSpellTransfersAtCellBoundary(t *testing.T) {
	for _, tc := range []struct {
		effect string
		id     uint16
	}{{"breath_of_life", 148}, {"relay", 158}} {
		for _, mode := range []string{"commit", "aborted", "no route", "changed target", "self"} {
			t.Run(tc.effect+"/"+mode, func(t *testing.T) {
				s := restoreProfile(tc.effect, tc.id)
				e, a := casterFixture(t, 0, s)
				b := fighter(t, e, 2, world.Vec3{X: -1}, 40, PlayerDurableState{Karma: 80})
				if mode == "self" {
					if _, err := e.BeginCast(a, a, s.ID); !errors.Is(err, ErrActionDenied) {
						t.Fatal(err)
					}
					return
				}
				if mode == "no route" {
					e.operations, _ = NewOpIDGenerator(1, func() int64 { return OpIDEpochUnixMillis - 1 })
				}
				plan, err := e.BeginCast(a, b, s.ID)
				if err != nil || !plan.Roll.Success || plan.Power != 42 {
					t.Fatal(plan, err)
				}
				outcome := ChangeCommitted
				if mode == "aborted" {
					outcome = ChangeAborted
				}
				if mode == "changed target" {
					if s.ID == 148 {
						_, _, _ = e.PlayerGainHealthOvercap(b, 20)
					} else {
						_, _ = e.PlayerApplyExertion(b, -500000, false)
					}
				}
				before, _, _ := e.PlayerVitalsOf(b)
				if _, err = e.FinishPlayerChange(plan.Change.Token, outcome); err != nil {
					t.Fatal(err)
				}
				av, _, _ := e.PlayerVitalsOf(a)
				bv, _, _ := e.PlayerVitalsOf(b)
				if mode != "commit" {
					if av.HP != 40 || av.Vigor != 100 || bv != before {
						t.Fatalf("unexpected transfer %+v %+v", av, bv)
					}
				} else if s.ID == 148 {
					if av.HP != 10 || bv.HP != 60 {
						t.Fatalf("breath %d/%d", av.HP, bv.HP)
					}
				} else if av.Vigor != 58 || bv.Vigor != 152 || bv.Exertion != -5000 {
					t.Fatalf("relay %+v %+v", av, bv)
				}
				if _, err = e.FinishPlayerChange(plan.Change.Token, outcome); !errors.Is(err, ErrStaleChange) {
					t.Fatal("transfer replay", err)
				}
			})
		}
	}
}

func TestSpellTransferBoundaries(t *testing.T) {
	for _, tc := range []struct {
		effect  string
		id      uint16
		prepare func(*Engine, EntityID, EntityID)
	}{
		{"breath_of_life", 148, func(e *Engine, a, b EntityID) { _, _, _ = e.PlayerLoseHealth(a, 30, false) }},
		{"breath_of_life", 148, func(e *Engine, a, b EntityID) { _, _, _ = e.PlayerGainHealthOvercap(b, 20) }},
		{"relay", 158, func(e *Engine, a, b EntityID) { _, _ = e.PlayerApplyExertion(a, 850000, false) }},
		{"relay", 158, func(e *Engine, a, b EntityID) { _, _ = e.PlayerApplyExertion(b, -500000, false) }},
		{"relay", 158, func(e *Engine, a, b EntityID) {
			p, _ := e.registry.lookup(b)
			p.vitals.RestThreshold = 10
			p.vitals.WindSeconds = 300
		}},
	} {
		s := restoreProfile(tc.effect, tc.id)
		e, a := casterFixture(t, 0, s)
		b := fighter(t, e, 2, world.Vec3{Z: 1}, 40, PlayerDurableState{Karma: 35})
		tc.prepare(e, a, b)
		if plan, err := e.BeginCast(a, b, s.ID); !errors.Is(err, ErrActionDenied) || plan.Payment.BeginTrance {
			t.Fatal(tc.effect, plan, err)
		}
	}
}

func TestBreathOfLifeRecipientCap(t *testing.T) {
	for _, tc := range []struct {
		hp, missing, karma int
		mark               bool
		give, receive      int
	}{
		{100, 0, 80, false, 30, 28},
		{126, 0, 80, false, 30, 4},
		{100, 5, 80, true, 30, 5},
		{100, 0, 80, true, 0, 0},
		{100, 0, -80, false, 4, 3},
	} {
		s := restoreProfile("breath_of_life", 148)
		e, a := casterFixture(t, 0, s)
		b := fighter(t, e, 2, world.Vec3{Z: 1}, tc.hp, PlayerDurableState{Karma: int32(tc.karma)})
		if tc.missing > 0 {
			_, _, _ = e.PlayerLoseHealth(b, tc.missing, false)
		}
		if tc.mark {
			p, _ := e.registry.lookup(b)
			p.conditions = map[string]*timedSpell{"mark_of_dishonor": {duration: 20}}
		}
		if tc.give == 0 {
			if _, err := e.BeginCast(a, b, s.ID); !errors.Is(err, ErrActionDenied) {
				t.Fatal(err)
			}
		} else {
			payNow(t, e, a, b, s.ID)
		}
		sender, _, _ := e.PlayerVitalsOf(a)
		recipient, _, _ := e.PlayerVitalsOf(b)
		if sender.HP != 40-tc.give || recipient.HP != tc.hp-tc.missing+tc.receive {
			t.Fatal(tc, sender, recipient)
		}
	}
}
