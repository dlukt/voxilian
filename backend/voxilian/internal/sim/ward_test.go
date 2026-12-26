package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestWardsMitigateLiveSpellSignatures(t *testing.T) {
	// Power 42. A non-player attacker lands a 20 point spell-tagged hit.
	for _, tc := range []struct {
		effect string
		id     uint16
		tag    ResistanceTag
		want   int
	}{
		{"resist_acid", 149, ResistSpellAcid, 12},
		{"resist_cold", 36, ResistSpellCold, 14},
		{"resist_shock", 28, ResistSpellShock, 10},
		{"resist_fire", 29, ResistSpellFire, 10},
		{"holy_resolve", 62, ResistSpellUnholy, 12},
		{"unholy_resolve", 35, ResistSpellHoly, 12},
		{"resist_magic", 54, ResistSpellAcid, 15},
		{"resist_fire", 29, ResistSpellCold, 20},
	} {
		t.Run(tc.effect, func(t *testing.T) {
			s := restoreProfile(tc.effect, tc.id)
			e, a := casterFixture(t, 0, s)
			b := fighter(t, e, 2, world.Vec3{X: -2}, 100, PlayerDurableState{})
			payNow(t, e, a, b, s.ID)
			m := creature(1234, -3)
			m.Flags = MobAggressive | MobImmobile
			m.MinDamage, m.MaxDamage = 20, 20
			m.Attack = DamageSignature{Spell: uint32(ResistSpellAll | tc.tag)}
			if err := e.InstallPopulation([]MobProfile{m}); err != nil {
				t.Fatal(err)
			}
			steps(t, e, 5)
			v, _, _ := e.PlayerVitalsOf(b)
			if v.HP != 100-tc.want {
				t.Fatal(v, tc.want)
			}
		})
	}
}

func TestWardMergesWithGearThenExpires(t *testing.T) {
	s := restoreProfile("resist_fire", 29)
	s.Duration = 3
	e, a := casterFixture(t, 0, s, gearItem(3, "chest"))
	e.equipment = func(id int32) (Equipment, bool) {
		v, ok := testEquipment(id)
		v.Resists = []ResistanceEntry{
			{IsSpell: true, Tag: ResistSpellFire, Value: 10},
			{IsSpell: true, Tag: ResistSpellAll, Value: -5},
		}
		return v, ok
	}
	check := func(want int) {
		t.Helper()
		p, _ := e.combatPlayer(a)
		l, err := e.loadout(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := ResolveResistance(l.resists, DamageSignature{Spell: uint32(ResistSpellAll | ResistSpellFire)}); got != want {
			t.Fatalf("tick %d, resistance %d expected %d", e.CurrentTick(), got, want)
		}
	}
	check(5)
	payNow(t, e, a, 0, s.ID)
	check(51)
	steps(t, e, 40)
	if _, err := e.BeginCast(a, a, s.ID); !errors.Is(err, ErrActionDenied) {
		t.Fatal("stacking ward", err)
	}
	steps(t, e, 19)
	check(51)
	e.Step()
	check(5)
}

func TestMagicalArmorAgainstCreatureContact(t *testing.T) {
	weapon := DamageSignature{Weapon: uint32(ResistWeaponSlash)}
	spell := DamageSignature{Spell: uint32(ResistSpellFire | ResistSpellAll)}
	mixed := DamageSignature{Weapon: weapon.Weapon, Spell: spell.Spell}
	for _, tc := range []struct {
		effect    string
		sig       DamageSignature
		undead    bool
		raw, want int
	}{
		{"armor_of_gort", weapon, false, 6, 5},
		{"armor_of_gort", weapon, false, 30, 15},
		{"armor_of_gort", mixed, false, 30, 20},
		{"armor_of_gort", spell, false, 30, 25},
		{"umbrella", weapon, true, 25, 20},
		{"umbrella", spell, true, 25, 20},
		{"umbrella", weapon, false, 25, 25},
	} {
		t.Run(tc.effect, func(t *testing.T) {
			s := restoreProfile(tc.effect, 74)
			if tc.effect == "umbrella" {
				s.ID = 50
				s.Target = "self"
			}
			e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Spells: func(id uint16) (SpellProfile, bool) { return s, id == s.ID }})
			a := fighter(t, e, 1, world.Vec3{}, 100, PlayerDurableState{Karma: 20, Spells: []PlayerAbilityState{{ID: int32(s.ID), Ability: 80}}})
			payNow(t, e, a, a, s.ID)
			m := creature(101, 1)
			m.Flags = MobAggressive | MobImmobile
			if tc.undead {
				m.Flags |= MobUndead
			}
			m.MinDamage, m.MaxDamage, m.Attack = tc.raw, tc.raw, tc.sig
			if err := e.InstallPopulation([]MobProfile{m}); err != nil {
				t.Fatal(err)
			}
			steps(t, e, 3)
			v, _, _ := e.PlayerVitalsOf(a)
			if got := 100 - v.HP; got != tc.want {
				t.Fatal(tc, got)
			}
		})
	}
}

func TestDefenseSpellsAndExactExpiry(t *testing.T) {
	for _, tc := range []struct {
		effect         string
		id             uint16
		bonus, seconds int
	}{
		{"magic_shield", 12, 134, 300},
		{"umbrella", 50, 250, 146},
		{"shadow_form", 76, 30, 186},
	} {
		t.Run(tc.effect, func(t *testing.T) {
			s := restoreProfile(tc.effect, tc.id)
			e, a := casterFixture(t, 0, s)
			rating := func() int {
				p, _ := e.combatPlayer(a)
				l, err := e.loadout(p)
				if err != nil {
					t.Fatal(err)
				}
				d, err := l.defenseRating(p, true)
				if err != nil {
					t.Fatal(err)
				}
				return d
			}
			before := rating()
			payNow(t, e, a, 0, s.ID)
			steps(t, e, tc.seconds*20-1)
			if got := rating(); got != before+tc.bonus {
				t.Fatal(before, got, tc)
			}
			e.Step()
			if rating() != before {
				t.Fatal("defense survived expiry")
			}
		})
	}
}
