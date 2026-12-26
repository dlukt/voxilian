package sim

import (
	"errors"
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func focusSpell(seconds int) SpellProfile {
	return SpellProfile{ID: 67, Effect: "mana_focus", Target: "self", Duration: seconds, School: 4, Level: 3, Mana: 1}
}
func focusOf(t *testing.T, e *Engine, id EntityID) int {
	t.Helper()
	v, ok, err := e.PlayerVitalsRuntimeOf(id)
	if !ok || err != nil {
		t.Fatal(v, err)
	}
	return v.Inputs.ManaFocusPower
}
func TestFocusCommitAndEnd(t *testing.T) {
	for _, mode := range []string{"abort", "movement", "damage", "rest", "death", "expiry", "duplicate", "handoff", "initial inputs"} {
		t.Run(mode, func(t *testing.T) {
			s := focusSpell(0)
			if mode == "expiry" {
				s.Duration = 2
			}
			e, a := casterFixture(t, 0, s)
			e.tick.Store(math.MaxUint32 - 10)
			if mode == "initial inputs" {
				in := testRuntimeInputs()
				in.ManaFocusPower = 9
				if err := e.PlayerSetVitalsRuntimeInputs(a, in); err != nil {
					t.Fatal(err)
				}
			}
			plan, err := e.BeginCast(a, 0, s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode != "initial inputs" && focusOf(t, e, a) != 0 {
				t.Fatal("uncommitted enchantment")
			}
			outcome := ChangeCommitted
			if mode == "abort" {
				outcome = ChangeAborted
			}
			if _, err = e.FinishPlayerChange(plan.Change.Token, outcome); err != nil {
				t.Fatal(err)
			}
			if mode == "abort" {
				if focusOf(t, e, a) != 0 {
					t.Fatal("aborted focus")
				}
				return
			}
			if focusOf(t, e, a) != plan.Power {
				t.Fatal("missing focus power")
			}
			expected := 0
			switch mode {
			case "movement":
				submitMove(t, e, a, 1, MoveDirForward, 0, 0)
				e.Step()
			case "damage", "initial inputs":
				_, _, err = e.PlayerLoseHealth(a, 1, false)
				if mode == "initial inputs" {
					expected = 9
				}
			case "rest":
				err = e.PlayerStartResting(a)
			case "death":
				err = e.PlayerQuiesceForDeath(a)
			case "expiry":
				steps(t, e, 39)
				if focusOf(t, e, a) != plan.Power {
					t.Fatal("early expiry")
				}
				e.Step()
			case "duplicate":
				steps(t, e, 40)
				if _, err = e.BeginCast(a, a, s.ID); !errors.Is(err, ErrActionDenied) {
					t.Fatal("duplicate focus", err)
				}
				err = nil
				expected = plan.Power
			case "handoff":
				ent, _ := e.registry.lookup(a)
				err = e.relocate(ent, world.Vec3{X: -1})
				expected = plan.Power
			}
			if err != nil || focusOf(t, e, a) != expected {
				t.Fatal(mode, err, focusOf(t, e, a), expected)
			}
		})
	}
}

func TestManaFocusKeepsArmedDeadlineAndAppliesToNext(t *testing.T) {
	e, a := casterFixture(t, 0, focusSpell(0))
	if _, _, err := e.PlayerLoseMana(a, 4); err != nil {
		t.Fatal(err)
	}
	before, _, _ := e.PlayerVitalsRuntimeOf(a)
	payNow(t, e, a, 0, 67)
	active, _, _ := e.PlayerVitalsRuntimeOf(a)
	if !active.ManaArmed || before.ManaDue != active.ManaDue {
		t.Fatal(before, active)
	}
	steps(t, e, int(before.ManaDue))
	next, _, _ := e.PlayerVitalsRuntimeOf(a)
	v, _, _ := e.PlayerVitalsOf(a)
	ms, err := ManaRegenIntervalMs(v.Mana, v.MaxMana, v.Vigor, 25, 0, 0, 45)
	delay, _ := CastTicks(ms, 20)
	if err != nil || next.ManaDue != e.CurrentTick()+uint32(delay) {
		t.Fatal(err, delay, next)
	}
}

func TestLiveFocusAttackThenOtherSpell(t *testing.T) {
	spells := map[uint16]SpellProfile{
		67: focusSpell(0),
		5:  {ID: 5, School: 4, Level: 4, Target: "combatant", Effect: "attack", Harmful: true, Damage: ResistSpellFire, Min: 12, Max: 12, Range: 10},
		2:  restoreProfile("heal", 2),
	}
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Spells: func(id uint16) (SpellProfile, bool) { s, ok := spells[id]; return s, ok }})
	a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Karma: 20, Spells: []PlayerAbilityState{{ID: 2, Ability: 80}, {ID: 5, Ability: 80}, {ID: 67, Ability: 80}}})
	b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{Flags: FlagOutlaw})
	payNow(t, e, a, 0, 67)
	steps(t, e, 40)
	payNow(t, e, a, b, 5)
	v, _, _ := e.PlayerVitalsOf(b)
	base, err := ScaleAttackSpellDamage(12, 45, OriginPlayer)
	if err != nil || v.HP != 40-(base+3) || focusOf(t, e, a) != 45 {
		t.Fatal(err, v.HP, base, focusOf(t, e, a))
	}
	steps(t, e, 40)
	payNow(t, e, a, b, 2)
	if focusOf(t, e, a) != 0 {
		t.Fatal("non-attack cast retained focus")
	}
}
