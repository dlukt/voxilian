package sim

import (
	"errors"
	"testing"
)

func harmfulProfile(effect string, id uint16, target string) SpellProfile {
	s := restoreProfile(effect, id)
	s.Target, s.Harmful = target, true
	return s
}

func TestSpellAilmentsShareDiseaseAndExpiry(t *testing.T) {
	for _, tc := range []struct {
		effect, key string
		id          uint16
		ticks       uint32
		stats       CombatAttributes
	}{
		{"enfeeble", "palsy", 53, 972, CombatAttributes{Might: 15, Aim: 25, Agility: 20, Intellect: 10}},
		{"dement", "dementia", 64, 972, CombatAttributes{Might: 30, Aim: 25, Agility: 20, Intellect: 1}},
		{"vertigo", "vertigo", 107, 78, CombatAttributes{Might: 11, Aim: 6, Agility: 1, Intellect: 10}},
	} {
		t.Run(tc.effect, func(t *testing.T) {
			s := harmfulProfile(tc.effect, tc.id, "player")
			if tc.id == 53 {
				s.Target = "combatant"
			}
			e, a, b := spellPair(t, EngineDeps{}, s, restoreProfile("super_strength", 17))
			if tc.id == 53 {
				payNow(t, e, b, b, 17)
			}
			payNow(t, e, a, b, s.ID)
			p, _ := e.registry.lookup(b)
			if p.combat != tc.stats || p.condition("super_strength", 0) != nil {
				t.Fatal(p.combat, p.conditions)
			}
			x := p.condition(tc.key, 0)
			if x == nil || x.duration != tc.ticks || p.needsCure("cure_disease", 0) != (tc.key != "vertigo") {
				t.Fatal(x)
			}
			steps(t, e, 40)
			if _, err := e.BeginCast(a, b, s.ID); !errors.Is(err, ErrActionDenied) {
				t.Fatal(err)
			}
			steps(t, e, int(tc.ticks)-40)
			if p.combat != p.naturalCombat || len(p.conditions) != 0 {
				t.Fatal(p.combat, p.conditions)
			}
		})
	}
}

func TestEnfeebleMobOffenseAndContact(t *testing.T) {
	s := harmfulProfile("enfeeble", 53, "combatant")
	s.Duration = 1
	e, a := casterFixture(t, 0, s)
	m := creature(1234, 1)
	m.Flags = MobAggressive | MobImmobile
	m.MinDamage, m.MaxDamage = 8, 8
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, 2, 53)
	steps(t, e, 3)
	mob, err := e.Mob(2)
	v, _, _ := e.PlayerVitalsOf(a)
	if err != nil || mob.Offense != 270 || mob.Defense != 360 || v.HP != 34 {
		t.Fatal(mob, v, err)
	}
	steps(t, e, 17)
	mob, _ = e.Mob(2)
	if mob.Offense != 360 {
		t.Fatal(mob)
	}
}

func TestMonsterAilmentChecksSharedDiseaseBeforePayment(t *testing.T) {
	s := harmfulProfile("enfeeble", 53, "combatant")
	e, a := casterFixture(t, 0, s)
	m := creature(1234, 1)
	m.Flags = MobAggressive | MobImmobile
	m.Spells = []MobSpell{{53, 100}}
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 2)
	p, _ := e.registry.lookup(a)
	monster, _ := e.registry.lookup(2)
	if p.combat.Might != 4 || p.condition("palsy", 2) == nil || e.mobSpellAllowed(monster, p, s) {
		t.Fatal(p.combat, p.conditions)
	}
}
