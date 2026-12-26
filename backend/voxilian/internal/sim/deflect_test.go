package sim

import (
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func spellPair(t *testing.T, deps EngineDeps, profiles ...SpellProfile) (*Engine, EntityID, EntityID) {
	t.Helper()
	deps.Clock = newManualClock()
	if deps.RNG == nil {
		deps.RNG = &scriptRNG{}
	}
	var known []PlayerAbilityState
	for _, s := range profiles {
		known = append(known, PlayerAbilityState{ID: int32(s.ID), Ability: 80})
	}
	deps.Spells = func(id uint16) (SpellProfile, bool) {
		for _, s := range profiles {
			if s.ID == id {
				return s, true
			}
		}
		return SpellProfile{}, false
	}
	e := mustEngine(t, 20, deps)
	d := PlayerDurableState{Karma: 20, Flags: FlagOutlaw, Spells: known}
	a := fighter(t, e, 1, world.Vec3{}, 40, d)
	b := fighter(t, e, 2, world.Vec3{X: -1}, 40, d)
	return e, a, b
}

func TestDeflectOnceOnRelease(t *testing.T) {
	for _, tc := range []struct {
		effect             string
		draw               uint64
		casterHP, targetHP int
	}{
		{"attack", 30, 33, 40},
		{"attack", 31, 40, 32},
		{"drain", 30, 36, 40},
	} {
		t.Run(tc.effect, func(t *testing.T) {
			var events []CombatEvent
			ward := restoreProfile("deflect", 138)
			strike := SpellProfile{ID: 5, School: 1, Level: 1, Mana: 12, CastMS: 500, Range: 10, Effect: tc.effect, Min: 12, Max: 18, Harmful: true}
			e, a, b := spellPair(t, EngineDeps{CombatEvents: func(ev CombatEvent) { events = append(events, ev) }}, ward, strike)
			// Both targets have a ward. Only the original victim rolls.
			payNow(t, e, a, a, 138)
			payNow(t, e, b, b, 138)
			steps(t, e, 40)
			events = nil
			rng := &scriptRNG{vals: []uint64{0, tc.draw, 0}}
			e.rng = rng
			before, _, _ := e.PlayerVitalsOf(a)
			plan, err := e.BeginCast(a, b, 5)
			if err != nil || !plan.Roll.Success || plan.Power != 42 {
				t.Fatal(plan, err)
			}
			if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
				t.Fatal(err)
			}
			if rng.at != 1 || len(events) != 1 || events[0].Effect != EffectCastStarted {
				t.Fatal(rng.at, events)
			}
			steps(t, e, int(plan.TranceTicks))
			va, _, _ := e.PlayerVitalsOf(a)
			vb, _, _ := e.PlayerVitalsOf(b)
			if rng.at != 3 || va.HP != tc.casterHP || vb.HP != tc.targetHP || va.Mana != before.Mana-plan.Payment.ManaCharge {
				t.Fatal(va, vb, rng.at, events)
			}
			src, dst := a, b
			if tc.draw < 31 {
				src, dst = b, a
			}
			if len(events) < 2 || events[1].Effect != EffectHit || events[1].Source != src || events[1].Target != dst || events[1].Spell != 5 {
				t.Fatal(events)
			}
		})
	}
}

func TestLethalDeflectCreditsDefenderAndNeverHeals(t *testing.T) {
	var r *fakeDeathReservation
	var events []CombatEvent
	deps := EngineDeps{DeathRuntime: DeathRuntime{Cost: 90, NowSeconds: func() int64 { return 1000 }, Underworld: world.Vec3{X: 512}, Reserve: func() (ImmediateDeathWorkReservation, error) { return r, nil }}, CombatEvents: func(ev CombatEvent) { events = append(events, ev) }}
	strike := SpellProfile{ID: 5, School: 1, Level: 1, Range: 10, Effect: "drain", Min: 12, Max: 18, Harmful: true}
	e, a, b := spellPair(t, deps, restoreProfile("deflect", 138), strike)
	r = newFakeReservation(e, a)
	payNow(t, e, b, b, 138)
	if _, _, err := e.PlayerLoseHealth(a, 39, false); err != nil {
		t.Fatal(err)
	}
	events = nil
	payNow(t, e, a, b, 5)
	if len(events) != 2 || events[1].Effect != EffectLethal || r.activateCalls != 1 || r.gotCapture.Killer != (DeathKillerIdentity{Kind: DeathKillerCharacter, CharacterID: 2}) {
		t.Fatal(events, r.activateCalls, r.gotCapture.Killer)
	}
}

func TestDeflectKeepsMonsterOrigin(t *testing.T) {
	var events []CombatEvent
	e, id := mobCaster(t, &events, &scriptRNG{}, 100, 0)
	b, _ := e.registry.lookup(id)
	b.conditions = map[string]*timedSpell{"deflect": {amount: 10, duration: 40}}
	e.Step()
	if len(events) != 2 || events[1].Effect != EffectHit || events[1].Source != id || events[1].Target != 1 || events[1].Amount != 9 {
		t.Fatal(events)
	}
}

func TestDeflectDoesNotRollWhenVictimMovesAway(t *testing.T) {
	var events []CombatEvent
	strike := SpellProfile{ID: 5, School: 1, Level: 1, Mana: 12, CastMS: 500, Range: 10, Effect: "attack", Min: 12, Max: 18, Harmful: true}
	e, a, b := spellPair(t, EngineDeps{CombatEvents: func(ev CombatEvent) { events = append(events, ev) }}, restoreProfile("deflect", 138), strike)
	payNow(t, e, b, b, 138)
	rng := &scriptRNG{vals: []uint64{0}}
	e.rng = rng
	plan, err := e.BeginCast(a, b, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	victim, _ := e.registry.lookup(b)
	if err = e.relocate(victim, world.Vec3{X: 18}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, int(plan.TranceTicks))
	if rng.at != 1 || events[len(events)-1].Effect != EffectInterrupted {
		t.Fatal(rng.at, events)
	}
}
