package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func cureCaster(t *testing.T, e *Engine, s SpellProfile, roll uint64) EntityID {
	t.Helper()
	e.rng = &scriptRNG{vals: []uint64{0, roll - 1}}
	e.spells = func(id uint16) (SpellProfile, bool) { return s, id == s.ID }
	return fighter(t, e, 3, world.Vec3{Z: -1}, 40, PlayerDurableState{Karma: 20, Spells: []PlayerAbilityState{{ID: int32(s.ID), Ability: 80}}})
}

func TestCurePoisonPreservesCadence(t *testing.T) {
	for _, roll := range []uint64{41, 42} {
		e, b := exposedPlayer(t, nil, 0, Exposure{Kind: "poison", OneIn: 1, Amount: 2500, Seconds: 30})
		s := restoreProfile("cure_poison", 37)
		a := cureCaster(t, e, s, roll)
		steps(t, e, 110)
		payNow(t, e, a, b, s.ID)
		steps(t, e, 90)
		v, _, _ := e.PlayerVitalsOf(b)
		want := 39
		if roll == 42 {
			want = 38
		}
		if v.HP != want || v.Vigor != 80 {
			t.Fatal(roll, v)
		}
		steps(t, e, 400)
		p, _ := e.registry.lookup(b)
		if p.condition("poison", e.CurrentTick()) != nil {
			t.Fatal("extended original expiry")
		}
	}
}

func TestCureDiseaseAndPoisonIsolation(t *testing.T) {
	for _, roll := range []uint64{41, 42} {
		e, b := exposedPlayer(t, nil, 0, Exposure{Kind: "poison", OneIn: 1, Amount: 2500, Seconds: 30}, Exposure{Kind: "palsy", OneIn: 1, Amount: 15, Seconds: 25}, Exposure{Kind: "dementia", OneIn: 1, Amount: 15, Seconds: 25})
		s := restoreProfile("cure_disease", 40)
		a := cureCaster(t, e, s, roll)
		payNow(t, e, a, b, s.ID)
		p, _ := e.registry.lookup(b)
		might, intellect := 30, 10
		if roll == 42 {
			might, intellect = 21, 4
		}
		if p.combat.Might != might || p.combat.Intellect != intellect {
			t.Fatal(roll, p.combat)
		}
		steps(t, e, 200)
		v, _, _ := e.PlayerVitalsOf(b)
		if v.HP != 37 {
			t.Fatal("poison cleared by disease cure", v)
		}
		steps(t, e, 300)
		if p.combat.Might != 30 || p.combat.Intellect != 10 {
			t.Fatal(p.combat)
		}
	}
}

func TestNoPaymentForUnnecessaryCures(t *testing.T) {
	for _, s := range []SpellProfile{restoreProfile("cure_poison", 37), restoreProfile("cure_disease", 40)} {
		e, a := casterFixture(t, 0, s)
		if _, err := e.BeginCast(a, a, s.ID); !errors.Is(err, ErrActionDenied) {
			t.Fatal(err)
		}
		v, _, _ := e.PlayerVitalsOf(a)
		if v.Mana != 20 {
			t.Fatal(v)
		}
	}
}

func TestResistPoisonOnContact(t *testing.T) {
	for _, roll := range []uint64{41, 42} {
		s := restoreProfile("resist_poison", 130)
		e, a := casterFixture(t, 0, s)
		payNow(t, e, a, a, s.ID)
		m := creature(1001, 1)
		m.Flags = MobAggressive | MobImmobile
		m.MinDamage, m.MaxDamage, m.Spawns[0].Respawn = 1, 1, 86400
		m.Exposures = []Exposure{{Kind: "poison", OneIn: 1, Amount: 2500, Seconds: 180}}
		e.rng = &scriptRNG{vals: []uint64{0, 0, 0, 0, roll - 1}}
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		steps(t, e, 3)
		v, _, _ := e.PlayerVitalsOf(a)
		if v.HP != 39 || (v.Vigor == 100) != (roll == 41) {
			t.Fatal(roll, v)
		}
		steps(t, e, 40)
		if _, err := e.BeginCast(a, a, s.ID); !errors.Is(err, ErrActionDenied) {
			t.Fatal("stacking poison resistance", err)
		}
	}
}
