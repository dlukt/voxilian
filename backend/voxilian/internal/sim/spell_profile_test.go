package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestNoPaymentForInactiveEffect(t *testing.T) {
	for _, effect := range []string{"truth", "bogus_effect"} {
		p := healingSpell()
		p.Effect = effect
		e, id := casterFixture(t, 0, p, reagentStack(1, 4, 3), reagentStack(2, 5, 1))
		plan, err := e.BeginCast(id, 0, 2)
		if !errors.Is(err, ErrActionDenied) || plan.Payment.BeginTrance || len(plan.Change.Debits) != 0 {
			t.Errorf("%s accepted: %v", effect, err)
			continue
		}
		e.spells = func(id uint16) (SpellProfile, bool) { return healingSpell(), true }
		if _, err = e.BeginCast(id, 0, 2); err != nil {
			t.Fatalf("%s created a hold or armed cooldown: %v", effect, err)
		}
	}
}

func TestSpellFocusOverride(t *testing.T) {
	for _, bonus := range []int{0, 5, 10} {
		s := SpellProfile{ID: 33, School: 1, Level: 1, Harmful: true, Effect: "attack", Min: 12, Max: 18, Range: 10, Damage: ResistSpellFire, FocusBonus: &bonus}
		e, a := casterFixture(t, 0, s)
		p, err := e.combatPlayer(a)
		if err != nil {
			t.Fatal(err)
		}
		p.runtimeInputs.ManaFocusPower = 99
		b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{Flags: FlagOutlaw})
		payNow(t, e, a, b, s.ID)
		victim, _, _ := e.PlayerVitalsOf(b)
		if victim.HP != 40-(8+bonus+1) {
			t.Errorf("bonus %d: hp %d", bonus, victim.HP)
		}
	}
}

func TestSwapRequiresAdvancedRiija(t *testing.T) {
	cfg := Progression{Lookup: func(ref AbilityRef) (AbilityProfile, bool) {
		switch ref.ID {
		case 51, 55:
			return AbilityProfile{School: 2, Level: 5}, true
		case 32:
			return AbilityProfile{School: 5, Level: 1, Excluded: true}, true
		case 99:
			return AbilityProfile{School: 5, Level: 3}, true
		case 101:
			return AbilityProfile{School: 5, Level: 4}, true
		}
		return AbilityProfile{}, false
	}}
	for _, id := range []int32{32, 99, 101} {
		p := &entity{durable: &PlayerDurableState{Karma: -100, Spells: []PlayerAbilityState{{ID: 51, Ability: 60}, {ID: id, Ability: 10}}}}
		ref := AbilityRef{55, true}
		profile, _ := cfg.Lookup(ref)
		if got := cfg.checkLesson(p, ref, profile) == nil; got != (id == 101) {
			t.Errorf("known %d: eligible %v", id, got)
		}
	}
}
