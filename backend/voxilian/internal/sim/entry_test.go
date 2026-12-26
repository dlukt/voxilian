package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestEntryReservationOutsideGameplay(t *testing.T) {
	w := liveWorld(t)
	provider := &fakePenaltyProvider{}
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: w, DeathRuntime: DeathRuntime{Cost: 90, Penalties: provider}})
	if err := e.InstallLandmarks(); err != nil {
		t.Fatal(err)
	}
	v := testVitals()
	v.HP, v.Mana = 4, 2
	boot := PlayerRecoveryBootstrap{Name: "Traveller", CharacterID: 48, Position: world.Vec3{X: 512, Z: -17}, Vitals: v,
		RuntimeInputs: testRuntimeInputs(), Combat: CombatAttributes{Might: 15, Aim: 15, Agility: 15, Intellect: 15},
		Durable: PlayerDurableState{Karma: 10, Advancement: []byte("{}")}, Pending: &PendingDeathRuntime{EffectiveCost: 90}}
	staged, err := e.StagePlayerEntry(boot)
	if err != nil {
		t.Fatal(err)
	}
	id := staged.View.Entity.ID
	if id == 0 || staged.View.Entity.Position != boot.Position || staged.Appearance.Karma != 10 {
		t.Fatal(staged)
	}
	if _, err = e.PlayerView(id); !errors.Is(err, ErrEntityNotFound) {
		t.Fatal("revealed preview", err)
	}
	if _, err = e.SubmitMove(id, MoveIntent{InputSeq: 1, HeldDirs: MoveDirForward}); !errors.Is(err, ErrEntityNotFound) {
		t.Fatal("accepted input", err)
	}
	if _, err = e.AddPlayerEntityWithRecovery(boot); !errors.Is(err, ErrCharacterAlreadyActive) {
		t.Fatal("duplicate", err)
	}
	if _, err = e.StagePlayerEntry(boot); !errors.Is(err, ErrCharacterAlreadyActive) {
		t.Fatal("duplicate stage", err)
	}
	if entities := e.EntitiesInCell(staged.View.Entity.Cell); len(entities) != 0 {
		t.Fatal(entities)
	}
	if _, err = e.CheckPlayerTarget(TargetCheck{Source: id, Target: id}); !errors.Is(err, ErrEntityNotFound) {
		t.Fatal("targetable", err)
	}
	staged.View.Durable.Advancement[0] = '!'
	steps(t, e, 1800)
	if provider.reserves != 0 {
		t.Fatal("ran release while loading")
	}
	boot.Pending.EffectiveCost = 30
	if err = e.ActivatePlayerEntry(id); err != nil {
		t.Fatal(err)
	}
	seen, err := e.PlayerView(id)
	if err != nil || seen.Status.Vitals != v || string(seen.Durable.Advancement) != "{}" {
		t.Fatal(seen, err)
	}
	rt, ok, err := e.PlayerVitalsRuntimeOf(id)
	if err != nil || !ok || rt.StomachAnchorTick != e.CurrentTick() || rt.HealthDue <= e.CurrentTick() || rt.ManaDue <= e.CurrentTick() || rt.ActedSinceEntry {
		t.Fatal(rt, err)
	}
	if err = e.ActivatePlayerEntry(id); !errors.Is(err, ErrEntityNotFound) {
		t.Fatal("duplicate activation", err)
	}
	e.Step()
	if provider.reserves != 1 || provider.last().prepares[0].PendingBefore.EffectiveCost != 90 {
		t.Fatal("failed to resume pending death", provider.reserves)
	}
}

func TestAbortEntryFreesCharacterAndRetiresEntity(t *testing.T) {
	e := newPlayerEngine(t, nil)
	b := PlayerRecoveryBootstrap{CharacterID: 50, Vitals: testVitals(), RuntimeInputs: testRuntimeInputs(), Durable: PlayerDurableState{Advancement: []byte("{}")}}
	entry, err := e.StagePlayerEntry(b)
	if err != nil {
		t.Fatal(err)
	}
	id := entry.View.Entity.ID
	if err = e.RemoveEntity(id); err != nil {
		t.Fatal(err)
	}
	next, err := e.StagePlayerEntry(b)
	if err != nil || next.View.Entity.ID <= id {
		t.Fatal(next, err)
	}
	if err = e.ActivatePlayerEntry(id); !errors.Is(err, ErrEntityNotFound) {
		t.Fatal("late activation", err)
	}
	if err = e.ActivatePlayerEntry(next.View.Entity.ID); err != nil {
		t.Fatal(err)
	}
}
