package sim

import (
	"errors"
	"reflect"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestUnderworldExitCommitsBeforeRemap(t *testing.T) {
	w := liveWorld(t)
	rng := &scriptRNG{vals: []uint64{30, 7, 0, 9}}
	provider := &fakePenaltyProvider{}
	moves := &recordSink{}
	var refresh []PlayerView
	e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Collision: w,
		DeathRuntime: DeathRuntime{Cost: 90, Penalties: provider}, Movement: moves, Refresh: func(v PlayerView) { refresh = append(refresh, v) }})
	if err := e.InstallLandmarks(); err != nil {
		t.Fatal(err)
	}
	spells, skills := penaltyAbilities()
	pending := &PendingDeathRuntime{EffectiveCost: 90, DeathTimeSeconds: 1000}
	id := penaltyHighPlayer(t, e, 3, w.Landmarks().Underworld, 65, pending, penaltyDurable(deathPenaltyFlagTutorial|deathPenaltyFlagOutlaw, spells, skills))
	steps(t, e, 4)
	if provider.reserves != 0 {
		t.Fatal("ordinary tick triggered exit")
	}
	submitMove(t, e, id, 73, MoveDirForward, 0, 0)
	for n := 0; n < 100 && provider.reserves == 0; n++ {
		e.Step()
	}
	if provider.reserves != 1 || rng.at == 0 {
		t.Fatal("gate not activated", provider.reserves, rng.at)
	}
	draws := rng.at
	cap := provider.last().prepares[0]
	if cap.Position != w.Landmarks().Home || cap.PendingBefore.EffectiveCost != 90 || cap.Durable.Flags&deathPenaltyFlagOutlaw != 0 {
		t.Fatal(cap)
	}
	old, _ := e.Entity(id)
	if _, ok := w.PortalAt(old.Position); !ok {
		t.Fatal(old)
	}
	steps(t, e, 60)
	locked, _ := e.Entity(id)
	if old != locked || provider.reserves != 1 || len(refresh) != 0 {
		t.Fatal("speculative remap or retry", old, locked)
	}
	stale := cap.Token
	stale.Epoch++
	if _, err := e.PlayerAcceptDeathPenaltyCompletion(DeathPenaltyCompletion{Token: stale}); !errors.Is(err, ErrDeathPenaltyAttemptMismatch) {
		t.Fatal(err)
	}
	if _, ok, err := e.PlayerPendingDeathOf(id); !ok || err != nil {
		t.Fatal(ok, err)
	}
	done := DeathPenaltyCompletion{Token: cap.Token}
	if d, err := e.PlayerAcceptDeathPenaltyCompletion(done); err != nil || d != DeathPenaltyCompletionApplied {
		t.Fatal(d, err)
	}
	if d, err := e.PlayerAcceptDeathPenaltyCompletion(done); err != nil || d != DeathPenaltyCompletionDuplicate {
		t.Fatal(d, err)
	}
	now, _ := e.Entity(id)
	if now.Position != cap.Position || now.VolumeFlags&world.Hometown == 0 || now.LastProcessedInputSeq != 73 || now.OwnershipGeneration != old.OwnershipGeneration+1 || now.Speed != 0 {
		t.Fatal(old, now)
	}
	samples, _ := e.History(id)
	if len(samples) != 0 || len(refresh) != 1 || refresh[0].Entity != now || refresh[0].Durable.Flags != cap.Durable.Flags || refresh[0].Status.Vitals != cap.Vitals {
		t.Fatal(samples, refresh)
	}
	if _, ok, err := e.PlayerPendingDeathOf(id); ok || err != nil {
		t.Fatal(ok, err)
	}
	tail := moves.all()
	if len(tail) == 0 || tail[len(tail)-1].Position != now.Position || tail[len(tail)-1].Speed != 0 {
		t.Fatal("missing stopped remap")
	}
	steps(t, e, 20)
	final, _ := e.Entity(id)
	if final != now || rng.at != draws || provider.reserves != 1 {
		t.Fatal("replayed input, roll or exit", final, rng.at)
	}
}

func TestRecoveredGateWaitsForWritesAndRetriesOneFrozenPlan(t *testing.T) {
	w := liveWorld(t)
	rng := &scriptRNG{vals: []uint64{1, 2, 3, 4}}
	provider := &fakePenaltyProvider{reserveErr: errPenaltyReserveBoom}
	e := mustEngine(t, 20, EngineDeps{Clock: newManualClock(), RNG: rng, Collision: w, DeathRuntime: DeathRuntime{Cost: 90, Penalties: provider}})
	if err := e.InstallLandmarks(); err != nil {
		t.Fatal(err)
	}
	gate := world.Vec3{X: 512, Z: -17}
	id := penaltyHighPlayer(t, e, 9, gate, 60, &PendingDeathRuntime{EffectiveCost: 90}, penaltyDurable(deathPenaltyFlagTutorial, nil, nil))
	p, _ := e.registry.lookup(id)
	p.portalInFlight = true
	steps(t, e, 25)
	p.portalInFlight = false
	change, err := p.holdChange(p.view(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	steps(t, e, 25)
	if _, err := e.FinishPlayerChange(change.Token, ChangeAborted); err != nil {
		t.Fatal(err)
	}
	if provider.reserves != 0 {
		t.Fatal("overlapped write")
	}
	steps(t, e, 20)
	if provider.reserves != 1 || rng.at != 0 {
		t.Fatal(provider.reserves, rng.at)
	}
	provider.reserveErr = nil
	provider.prepareErr = errPenaltyPrepareBoom
	e.Step()
	if provider.reserves != 2 || provider.last().cancels != 1 || rng.at == 0 {
		t.Fatal(provider.reserves, rng.at)
	}
	cap := provider.last().prepares[0]
	draws := rng.at
	provider.prepareErr = nil
	provider.activateErr = errPenaltyActivateBoom
	steps(t, e, 20)
	if provider.reserves != 3 || provider.last().activates != 1 || !reflect.DeepEqual(provider.last().prepares[0], cap) {
		t.Fatal("prepare retry changed plan")
	}
	provider.activateErr = nil
	steps(t, e, 20)
	if provider.reserves != 4 || !reflect.DeepEqual(provider.last().prepares[0], cap) {
		t.Fatal("activation retry changed plan")
	}
	if _, err = e.PlayerMarkDeathPenaltyPersistenceRetryable(cap.Token); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 19)
	if provider.reserves != 4 {
		t.Fatal("early retry")
	}
	e.Step()
	if provider.reserves != 5 || rng.at != draws || !reflect.DeepEqual(provider.last().prepares[0], cap) {
		t.Fatal("pre-store retry changed plan", provider.reserves, rng.at)
	}
	if _, err = e.PlayerAcceptDeathPenaltyCompletion(DeathPenaltyCompletion{Token: cap.Token}); err != nil {
		t.Fatal(err)
	}
	if p.position != w.Landmarks().Home {
		t.Fatal("stuck", p.position)
	}
}

func TestLeavingGateBeforeReservationCancelsExit(t *testing.T) {
	w := liveWorld(t)
	provider := &fakePenaltyProvider{reserveErr: errPenaltyReserveBoom}
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: w, DeathRuntime: DeathRuntime{Cost: 90, Penalties: provider}})
	if err := e.InstallLandmarks(); err != nil {
		t.Fatal(err)
	}
	id := penaltyAlivePlayer(t, e, 3, world.Vec3{X: 512, Z: -15.25}, &PendingDeathRuntime{EffectiveCost: 90}, penaltyDurable(0, nil, nil))
	e.Step()
	provider.reserveErr = nil
	submitMove(t, e, id, 1, MoveDirBackward, 0, 0)
	steps(t, e, 30)
	s, _ := e.Entity(id)
	if provider.reserves != 1 || s.Position.Z <= -15 {
		t.Fatal(provider.reserves, s)
	}
	if _, ok, _ := e.PlayerPendingDeathOf(id); !ok {
		t.Fatal("lost pending")
	}
}
