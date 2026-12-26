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
