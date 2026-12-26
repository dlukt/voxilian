package sim

import (
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func payNow(t *testing.T, e *Engine, id, target EntityID, spell uint16) PlayerView {
	t.Helper()
	plan, err := e.BeginCast(id, target, spell)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Roll.Success || plan.TranceTicks != 0 {
		t.Fatal("expected instant success")
	}
	view, err := e.FinishPlayerChange(plan.Change.Token, ChangeCommitted)
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func TestLiveSpellDamageAndDrain(t *testing.T) {
	for _, effect := range []string{"attack", "drain", "illusion"} {
		t.Run(effect, func(t *testing.T) {
			s := SpellProfile{ID: 33, School: 1, Level: 1, Harmful: true, Effect: effect, Min: 12, Max: 18, Range: 10, Damage: ResistSpellFire}
			e, a := casterFixture(t, 0, s)
			b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{Flags: FlagOutlaw, Items: []PlayerInventoryItemState{gearItem(3, "chest")}})
			v := payNow(t, e, a, b, s.ID)
			victim, _, _ := e.PlayerVitalsOf(b)
			// Power 42. A 12 roll scales to 8. Pure spells bypass armor.
			if victim.HP != 32 {
				t.Fatalf("victim HP %d", victim.HP)
			}
			if effect == "drain" && v.Status.Vitals.HP != 44 {
				t.Fatalf("drain %+v", v.Status)
			}
			if effect != "drain" && v.Status.Vitals.HP != 40 {
				t.Fatal("unexpected healing")
			}
			if effect == "illusion" {
				steps(t, e, 1029)
				victim, _, _ = e.PlayerVitalsOf(b)
				if victim.HP != 32 {
					t.Fatal("early refund")
				}
				steps(t, e, 1)
				victim, _, _ = e.PlayerVitalsOf(b)
				if victim.HP != 40 {
					t.Fatalf("missing refund: %d", victim.HP)
				}
			}
		})
	}
}

func TestLiveTouchReplacesWeaponAndExpires(t *testing.T) {
	s := SpellProfile{ID: 16, School: 1, Level: 1, Effect: "touch", Min: 8, Max: 8, Damage: ResistSpellHoly, Mana: 12, Exertion: 2}
	e, a := casterFixture(t, 0, s, gearItem(1, "hand"))
	b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{Flags: FlagOutlaw, Karma: -100})
	paid := payNow(t, e, a, 0, s.ID)
	attack, err := e.PlayerAttack(a, b)
	// 80*3 + floor(25*3/2)*2 + 25*4 + 40*3/2. 4+1+1 plus 50%.
	if err != nil || attack.Offense != 474 || attack.Applied != 9 {
		t.Fatalf("touch %+v %v", attack, err)
	}
	after, _, _ := e.PlayerVitalsOf(a)
	if after.Mana != paid.Status.Vitals.Mana || after.Exertion != paid.Status.Vitals.Exertion {
		t.Fatal("per-hit charge")
	}
	steps(t, e, 84*20)
	attack, err = e.PlayerAttack(a, b)
	if err != nil || attack.Stroke != 421 || attack.Offense != 235 {
		t.Fatalf("weapon not restored %+v %v", attack, err)
	}
}
