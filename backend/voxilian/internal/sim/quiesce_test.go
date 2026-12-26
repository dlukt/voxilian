package sim

import (
	"errors"
	"reflect"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestQuiescenceCompletesFrozenPenalty(t *testing.T) {
	ctx := t.Context()
	clk := newManualClock()
	rng := &scriptRNG{vals: []uint64{1, 2, 3, 4}}
	provider := &fakePenaltyProvider{prepareErr: errPenaltyPrepareBoom}
	e := mustEngine(t, 20, EngineDeps{Clock: clk, RNG: rng, Collision: liveWorld(t), DeathRuntime: DeathRuntime{Cost: 90, Penalties: provider}})
	if err := e.InstallLandmarks(); err != nil {
		t.Fatal(err)
	}
	penaltyHighPlayer(t, e, 9, world.Vec3{X: 512, Z: -17}, 60, &PendingDeathRuntime{EffectiveCost: 90}, penaltyDurable(deathPenaltyFlagTutorial, nil, nil))
	e.Step()
	frozen := provider.last().prepares[0]
	draws, tick := rng.at, e.CurrentTick()
	provider.prepareErr = nil
	cancel, done := runOwner(t, e, clk)
	defer stopOwner(t, cancel, done)
	if _, err := e.EnqueueResolvePending(ctx); !errors.Is(err, ErrEngineActive) {
		t.Fatal(err)
	}
	if err := e.EnqueueQuiesce(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if pending, err := e.EnqueueResolvePending(ctx); err != nil || !pending {
			t.Fatal(pending, err)
		}
		if provider.reserves != 2 || provider.last().activates != 1 || !reflect.DeepEqual(provider.last().prepares[0], frozen) {
			t.Fatal("retried or changed an admitted plan")
		}
	}
	if _, err := e.EnqueueDeathPenaltyCompletion(ctx, DeathPenaltyCompletion{Token: frozen.Token}); err != nil {
		t.Fatal(err)
	}
	if pending, err := e.EnqueueResolvePending(ctx); err != nil || pending || rng.at != draws || e.CurrentTick() != tick {
		t.Fatal(pending, err, rng.at, e.CurrentTick())
	}
}

func TestQuiescenceWaitsForDependentKillReward(t *testing.T) {
	ctx := t.Context()
	clk := newManualClock()
	var r *fakeDeathReservation
	var rewards []PlayerChange
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: clk, Collision: &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return world.KillZone }}, Progression: testTraining(func(c PlayerChange) bool { rewards = append(rewards, c); return len(rewards) > 1 }), DeathRuntime: DeathRuntime{Cost: 90, NowSeconds: func() int64 { return 1000 }, Underworld: world.Vec3{X: 512}, Reserve: func() (ImmediateDeathWorkReservation, error) { return r, nil }}})
	a := fighter(t, e, 1, world.Vec3{}, 20, PlayerDurableState{})
	victim := fighter(t, e, 2, world.Vec3{}, 50, PlayerDurableState{})
	r = newFakeReservation(e, victim)
	if _, _, err := e.PlayerLoseHealth(victim, 49, false); err != nil {
		t.Fatal(err)
	}
	if result, err := e.PlayerAttack(a, victim); err != nil || !result.Killed {
		t.Fatal(result, err)
	}
	cancel, done := runOwner(t, e, clk)
	defer stopOwner(t, cancel, done)
	if err := e.EnqueueQuiesce(ctx); err != nil {
		t.Fatal(err)
	}
	if pending, err := e.EnqueueResolvePending(ctx); err != nil || !pending || len(rewards) != 0 {
		t.Fatal(pending, err, rewards)
	}
	c := r.gotCapture
	completion := ImmediateDeathCompletion{Token: c.Token, Placement: c.Placement, Vitals: c.Vitals, Durable: c.Durable, RuntimeInputs: r.gotInputs}
	if _, _, err := e.EnqueueImmediateDeathCompletion(ctx, completion); err != nil {
		t.Fatal(err)
	}
	if pending, err := e.EnqueueResolvePending(ctx); err != nil || !pending || len(rewards) != 2 || !reflect.DeepEqual(rewards[0], rewards[1]) {
		t.Fatal(pending, err, rewards)
	}
	v, err := e.EnqueueFinishPlayerChange(ctx, rewards[1].Token, ChangeCommitted)
	if err != nil || v.Status.Vitals.HP != 21 {
		t.Fatal(v, err)
	}
	if pending, err := e.EnqueueResolvePending(ctx); err != nil || pending || len(rewards) != 2 || e.CurrentTick() != 0 {
		t.Fatal(pending, err, rewards)
	}
}
