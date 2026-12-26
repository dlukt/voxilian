package sim

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestOwnerRechecksQueuedAdmissions(t *testing.T) {
	clk := newManualClock()
	collision := newBlockingCollision()
	var outage, hold atomic.Bool
	e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(9), Clock: clk, Collision: collision,
		Policy: func() (bool, bool, uint64) { return !outage.Load(), !hold.Load(), 0 },
	})
	id := personalPlayer(t, e, 60)
	ctx := t.Context()
	cancel, done := runOwner(t, e, clk)
	defer stopOwner(t, cancel, done)
	blocked := world.Vec3{X: 4}
	release := collision.block(blocked)
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	started := make(chan ingressAddResult, 1)
	go func() {
		snap, err := e.EnqueueAddEntity(ctx, blocked)
		started <- ingressAddResult{snap, err}
	}()
	waitEntered(t, collision, blocked)
	queued := make(chan error, 2)
	go func() { _, err := e.EnqueuePersonalAction(ctx, id, PersonalAction{Kind: ToggleSafety}); queued <- err }()
	go func() {
		_, err := e.EnqueueMove(ctx, id, MoveIntent{InputSeq: 7, HeldDirs: MoveDirRight})
		queued <- err
	}()
	waitMailboxLen(t, e, 2)
	outage.Store(true)
	hold.Store(true)
	resume()
	running := <-started
	if running.err != nil || running.snap.Position != blocked {
		t.Fatal("already executing", running)
	}
	for range 2 {
		if err := <-queued; !errors.Is(err, ErrPersistenceUnavailable) {
			t.Fatal("accepted after cutoff", err)
		}
	}
	if v, err := e.EnqueuePlayerView(ctx, id); err != nil || !v.Status.Safety {
		t.Fatal("changed safety", err)
	}
	if err := e.EnqueueRemoveEntity(ctx, running.snap.ID); err != nil {
		t.Fatal("cleanup", err)
	}
	hold.Store(false)
	if how, err := e.EnqueueMove(ctx, id, MoveIntent{InputSeq: 7}); err != nil || how != MoveAccepted {
		t.Fatal("sequence consumed", how, err)
	}
	if _, err := e.EnqueuePersonalAction(ctx, id, PersonalAction{Kind: ToggleSafety}); !errors.Is(err, ErrPersistenceUnavailable) {
		t.Fatal(err)
	}
	outage.Store(false)
	if v, err := e.EnqueuePersonalAction(ctx, id, PersonalAction{Kind: ToggleSafety}); err != nil || v.Safety {
		t.Fatal("failed recovery", v.Safety, err)
	}
}

func TestOwnerOutageAdmitsReceiptsAndRetirement(t *testing.T) {
	clk := newManualClock()
	e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(7), Clock: clk, Policy: func() (bool, bool, uint64) { return false, false, 0 }})
	tok, completion := prepareIngressDeath(t, e)
	id := fighter(t, e, 4739, world.Vec3{}, 40, PlayerDurableState{})
	p, err := e.registry.lookup(id)
	if err != nil {
		t.Fatal(err)
	}
	image := p.view()
	image.Durable.Karma = 53
	change, err := p.holdChange(image, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	cancel, done := runOwner(t, e, clk)
	defer stopOwner(t, cancel, done)
	ctx := t.Context()
	denied := func(err error) {
		t.Helper()
		if !errors.Is(err, ErrPersistenceUnavailable) {
			t.Fatal("gameplay or policy bypass", err)
		}
	}
	_, err = e.EnqueueOperatorSpawn(ctx, 1, world.Vec3{})
	denied(err)
	denied(e.EnqueueOperatorTeleport(ctx, 4739, world.Vec3{X: 2}))
	_, err = e.EnqueueStagePlayerEntry(ctx, PlayerRecoveryBootstrap{})
	denied(err)
	denied(e.EnqueueActivatePlayerEntry(ctx, id))
	_, err = e.EnqueueAddPlayerEntityWithRecovery(ctx, PlayerRecoveryBootstrap{})
	denied(err)
	_, err = e.EnqueuePlayerAttack(ctx, id, id)
	denied(err)
	_, err = e.EnqueueBeginCast(ctx, id, id, 1)
	denied(err)
	_, err = e.EnqueueChat(ctx, ChatRequest{})
	denied(err)
	_, err = e.EnqueueQuote(ctx, ServiceRequest{})
	denied(err)
	_, err = e.EnqueueTrade(ctx, TradeRequest{})
	denied(err)
	_, err = e.EnqueueBeginItemAction(ctx, ItemAction{})
	denied(err)
	var saves int
	sink := func(CharacterCheckpoint) error { saves++; return nil }
	_, err = e.EnqueueCheckpointPlayer(ctx, 4739, sink)
	denied(err)
	if err = e.EnqueueQuiesce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = e.EnqueuePopulation(ctx); err != nil {
		t.Fatal("monitoring", err)
	}
	if installed, disp, err := e.EnqueueImmediateDeathCompletion(ctx, completion); err != nil || disp != DeathCompletionApplied || installed.ID != tok.EntityID {
		t.Fatal("death result", disp, err)
	}
	_, _, err = e.EnqueuePlayerReleaseRespawn(ctx, tok)
	denied(err)
	if after, err := e.EnqueueFinishPlayerChange(ctx, change.Token, ChangeCommitted); err != nil || after.Durable.Karma != 53 {
		t.Fatal("change receipt", err)
	}
	ticket, err := e.EnqueueBeginRetirement(ctx, 4739, id, sink)
	if err != nil || saves != 1 {
		t.Fatal("retirement", saves, err)
	}
	if err = e.EnqueueFinishRetirement(ctx, ticket, true); err != nil {
		t.Fatal(err)
	}
	if pending, err := e.EnqueueResolvePending(ctx); err != nil || pending {
		t.Fatal(pending, err)
	}
}

func TestPolicySampledOncePerDecision(t *testing.T) {
	var count int
	var ready, walk bool
	e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(4), Clock: newManualClock(), Policy: func() (bool, bool, uint64) {
		count++
		return ready, walk, 1
	}})
	id := personalPlayer(t, e, 60)
	move := func(seq uint32, want error) {
		t.Helper()
		prev := count
		cmd := ingressMove{id: id, intent: MoveIntent{InputSeq: seq, HeldDirs: MoveDirRight}, res: make(chan ingressMoveResult, 1)}
		e.executeIngress(cmd)
		r := <-cmd.res
		if !errors.Is(r.err, want) || count != prev+1 || want == nil && r.disp != MoveAccepted {
			t.Fatal(r, count, prev)
		}
	}
	pulse := func(tick uint32) {
		t.Helper()
		prev := count
		e.runPulse()
		if e.CurrentTick() != tick || count != prev+1 {
			t.Fatal(e.CurrentTick(), count, prev)
		}
	}
	move(1, ErrPersistenceUnavailable)
	pulse(0)
	walk = true
	move(1, nil)
	pulse(1)
	ready = true
	move(2, nil)
	pulse(2)
	if entOf(t, e, id).lastProcessedSeq != 2 {
		t.Fatal("failed to process fresh input")
	}
}
