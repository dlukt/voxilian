package gateway

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestTerrainSessionIsolation(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	f, live := newLiveFanout(t)
	f.presence.source = w
	live.Engine = realSimEngine(t, &gwTestClock{})
	cancel, done := runSimOwner(t, live.Engine)
	defer stopSimOwner(t, cancel, done)
	loader := &stagedLoader{}
	runtime, err := NewStreamingWorldRuntime(live, loader, time.Now, &recordingDownstream{})
	if err != nil {
		t.Fatal(err)
	}
	s := runtime.stream.terrain
	var clock atomic.Uint32
	s.tick = clock.Load
	s.now = func() time.Time { return worldRuntimeBase.Add(time.Duration(clock.Load()) * 50 * time.Millisecond) }
	s.wait = func(ctx context.Context, d time.Duration) error { clock.Add(1); return ctx.Err() }
	ctx := t.Context()
	enter := func(sid session.ID) sim.EntityID {
		t.Helper()
		a, c := int64(sid), int64(sid)+100
		if err := f.reg.BeginEnterWorld(sid, c); err != nil {
			t.Fatal(err)
		}
		if err := runtime.PrepareEnter(ctx, sid, a, c); err != nil {
			t.Fatal(err)
		}
		probe := &terrainProbe{t: t, source: w, now: worldRuntimeBase}
		if err := runtime.StreamBaseline(ctx, sid, a, c, probe); err != nil || probe.chunks != 196 {
			t.Fatal(err, probe.chunks)
		}
		if _, err := f.reg.NextServerSeq(sid); err != nil {
			t.Fatal(err)
		}
		if err := f.reg.CompleteEnterWorld(sid, c); err != nil {
			t.Fatal(err)
		}
		if err := runtime.CommitEnter(ctx, sid); err != nil {
			t.Fatal(err)
		}
		snap, err := f.presence.Snapshot(sid)
		if err != nil || live.terrainFor(sid) == nil {
			t.Fatal("missing sender", err)
		}
		if live.startTerrain(sid, s, terrainBudget{}) == nil {
			t.Fatal("duplicate sender")
		}
		return snap.EntityID
	}
	exit := func(sid session.ID) {
		t.Helper()
		a, c := int64(sid), int64(sid)+100
		if err := runtime.ExitWorld(ctx, sid, a, c); err != nil {
			t.Fatal(err)
		}
		if err := f.reg.CompleteLeaveWorld(sid, c); err != nil {
			t.Fatal(err)
		}
		if live.terrainFor(sid) != nil {
			t.Fatal("did not join terrain sender")
		}
	}
	slow, fast := f.addSession(DefaultOutboundPolicy()), f.addSession(DefaultOutboundPolicy())
	for _, sid := range []session.ID{slow, fast} {
		if err = f.reg.Authenticate(sid, "sub", int64(sid), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		defer f.prods[sid].StopOutbound("done")
	}
	a, b := enter(slow), enter(fast)
	eventually(t, "initial HUD", func() bool { return f.trans[slow].recordedCount() == 3 && f.trans[fast].recordedCount() == 2 })
	hold := make(chan struct{})
	f.trans[slow].setHold(hold)
	f.trans[slow].setWriteErr(errors.New("failed transport"))
	live.OnMovement(sim.MovementUpdate{EntityID: a, Tick: 1, Position: world.Vec3{X: 33}})
	eventually(t, "slow viewer stalled", func() bool { return f.trans[slow].buildCount() > 3 })
	live.OnMovement(sim.MovementUpdate{EntityID: b, Tick: 1, Position: world.Vec3{X: 33}})
	f.drainPump()
	count := func() int {
		n := 0
		for _, fr := range f.trans[fast].recorded() {
			h, d, err := proto.DecodeFrame(fr)
			if err != nil {
				t.Fatal(err)
			}
			if h.Opcode == proto.OpcodeChunkFragment {
				fragment, err := proto.DecodeChunkFragment(d)
				if err != nil {
					t.Fatal(err)
				}
				if n < 28 && (fragment.Cell.X != 4 || fragment.ChunkIdx != uint32(n%4)) {
					t.Fatal(n, fragment.Cell, fragment.ChunkIdx)
				}
				n++
			}
		}
		return n
	}
	eventually(t, "healthy viewer receives strip", func() bool { return count() == 28 })
	if live.terrainFor(slow) == nil || !live.isReady(slow) {
		t.Fatal("abandoned stalled writer")
	}
	close(hold)
	eventually(t, "failed writer retired", func() bool { return !live.isReady(slow) && live.terrainFor(slow) == nil })
	if !live.isReady(fast) {
		t.Fatal("failure escaped recipient")
	}
	exit(slow)
	death := mustDeathRuntime(t, f)
	death.OnDeathCompleted(completedEv(b, sim.CharacterID(fast)+100, 1, world.Vec3{}))
	eventually(t, "respawn strip", func() bool { return count() == 56 })
	original := live.terrainFor(fast)
	exit(fast)
	if id := enter(fast); id == b || live.terrainFor(fast) == original {
		t.Fatal("epoch reused")
	}
	live.Close()
	if live.terrainFor(fast) != nil || live.startTerrain(fast, s, terrainBudget{}) == nil {
		t.Fatal("shutdown retained terrain")
	}
	exit(fast)
	if loader.loads != 3 || loader.releases != 3 {
		t.Fatal(loader)
	}
}
