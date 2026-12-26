package sim

import (
	"errors"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestForgetRecoveryAndExpiry(t *testing.T) {
	now := int64(1000)
	var updates []PlayerView
	profile := healingSpell()
	profile.Reagents = nil
	cfg := testTraining(func(PlayerChange) bool { return false })
	cfg.NowMS = func() int64 { return now }
	cfg.Changed = func(v PlayerView) { updates = append(updates, v) }
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Progression: cfg, Spells: func(id uint16) (SpellProfile, bool) { return profile, id == 2 }})
	d := PlayerDurableState{Karma: 30, Advancement: []byte(`{"forget":{"until_ms":1001,"abilities":[{"id":2,"spell":true},{"id":405,"spell":false}]},"unknown":10}`), Spells: []PlayerAbilityState{{ID: 2, Ability: 88}}, Skills: []PlayerAbilityState{{ID: 405, Ability: 53}}}
	id := fighter(t, e, 1, world.Vec3{}, 40, d)
	got, err := e.PlayerView(id)
	if err != nil || len(got.Suppressed) != 2 || got.Durable.Spells[0].Ability != 88 {
		t.Fatalf("suppression %+v %v", got, err)
	}
	got.Suppressed[0].ID = 0
	if _, err := e.BeginCast(id, 0, 2); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	e.Step()
	if len(updates) != 0 {
		t.Fatal("expired before deadline")
	}
	now++
	e.Step()
	if len(updates) != 1 || len(updates[0].Suppressed) != 0 || updates[0].Durable.Skills[0].Ability != 53 {
		t.Fatalf("expiry %+v", updates)
	}
	if _, err := e.BeginCast(id, 0, 2); err != nil {
		t.Fatal(err)
	}
	fresh := fighter(t, e, 2, world.Vec3{}, 40, d)
	other, err := e.PlayerView(fresh)
	if err != nil || len(other.Suppressed) != 0 {
		t.Fatal(err, other.Suppressed)
	}
}

func TestForgetRejectsInvalidRecovery(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Progression: testTraining(func(PlayerChange) bool { return false })})
	for _, s := range []string{"null", `{"until_ms":1001}`, `{"until_ms":1001,"abilities":[{"id":0}]}`, `{"until_ms":0,"abilities":[{"id":2}]}`} {
		boot := PlayerRecoveryBootstrap{CharacterID: 2, Vitals: testVitals(), RuntimeInputs: testRuntimeInputs(), Durable: PlayerDurableState{Advancement: []byte(`{"forget":` + s + "}")}}
		if _, err := e.AddPlayerEntityWithRecovery(boot); !errors.Is(err, ErrInvalidAdvancement) {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func TestForgetCastRequiresTargetCommit(t *testing.T) {
	for _, commit := range []bool{false, true} {
		var sent []PlayerChange
		var updates []PlayerView
		cfg := testTraining(func(c PlayerChange) bool { sent = append(sent, c); return true })
		cfg.Changed = func(v PlayerView) { updates = append(updates, v) }
		// This fixture isolates target persistence from caster advancement.
		cfg.Lookup = func(AbilityRef) (AbilityProfile, bool) { return AbilityProfile{}, false }
		now := int64(1000)
		cfg.NowMS = func() int64 { return now }
		prof := SpellProfile{ID: 99, School: 5, Level: 2, Range: 9, Effect: "forget", Harmful: true}
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return world.KillZone }}, Progression: cfg, Spells: func(id uint16) (SpellProfile, bool) { return prof, id == 99 }})
		caster := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Spells: []PlayerAbilityState{{ID: 99, Ability: 98}}})
		target := fighter(t, e, 2, world.Vec3{}, 40, PlayerDurableState{Advancement: []byte(`{"other":17}`), Spells: []PlayerAbilityState{{ID: 2, Ability: 90}}, Skills: []PlayerAbilityState{{ID: 2, Ability: 60}}})
		plan, err := e.BeginCast(caster, target, 99)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		steps(t, e, int(plan.TranceTicks)+1)
		if len(sent) != 1 || sent[0].Token.EntityID != target || len(updates) != 0 {
			t.Fatalf("held %+v events %+v", sent, updates)
		}
		decision := ChangeAborted
		if commit {
			decision = ChangeCommitted
		}
		result, err := e.FinishPlayerChange(sent[0].Token, decision)
		if err != nil {
			t.Fatal(err)
		}
		if !commit {
			if len(updates) != 0 || len(result.Suppressed) != 0 {
				t.Fatal("abort published suppression")
			}
			continue
		}
		if len(updates) != 1 || len(result.Suppressed) != 1 || result.Suppressed[0] != (AbilityRef{ID: 2, Spell: true}) || result.Durable.Spells[0].Ability != 90 {
			t.Fatalf("stored %+v", result)
		}
		steps(t, e, 45)
		if _, err := e.BeginCast(caster, target, 99); !errors.Is(err, ErrActionDenied) {
			t.Fatal("stacking", err)
		}
		now += int64(787 * plan.Power)
		e.Step()
		if len(updates) != 2 || len(updates[1].Suppressed) != 0 {
			t.Fatalf("expiry %+v", updates)
		}
	}
}
