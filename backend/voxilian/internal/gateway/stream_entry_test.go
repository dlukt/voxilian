package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

type stagedLoader struct{ loads, releases int }

func (l *stagedLoader) LoadPlayerBootstrap(ctx context.Context, id int64) (sim.PlayerRecoveryBootstrap, error) {
	l.loads++
	return testBootstrap(id, world.Vec3{}, nil), ctx.Err()
}
func (l *stagedLoader) Release(ctx context.Context, id int64) error {
	l.releases++
	return ctx.Err()
}

func TestStreamedPlayerEntry(t *testing.T) {
	w, err := world.Load("../../world.toml", "../../seed/world", world.Info{Mode: world.ModeProcedural, Version: 1, Seed: 42})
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
	ctx := t.Context()
	const account, character int64 = 100, 3001
	for n, failure := range []string{"write", "interrupt", "activation", "bootstrap", "", ""} {
		sid := f.addSession(DefaultOutboundPolicy())
		p := f.prods[sid]
		if err := f.reg.Authenticate(sid, "sub", account, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err := f.reg.BeginEnterWorld(sid, character); err != nil {
			t.Fatal(err)
		}
		if err := runtime.PrepareEnter(ctx, sid, account, character); err != nil {
			t.Fatal(n, err)
		}
		id := runtime.pending[sid].entity
		if _, ok := live.Index.Entity(id); ok || f.presence.Len() != 0 {
			t.Fatal("prestream visibility")
		}
		if _, err := live.Engine.EnqueuePlayerView(ctx, id); err == nil {
			t.Fatal("simulation admitted the staged actor")
		}
		if err := runtime.CommitEnter(ctx, sid); err == nil {
			t.Fatal("premature commit")
		}
		probe := &terrainProbe{t: t, source: w}
		if err := runtime.StreamBaseline(ctx, sid, account+1, character, probe); err == nil || probe.attempts != 0 {
			t.Fatal("mismatched account")
		}
		if failure == "write" {
			probe.fail = 3
		}
		err := runtime.StreamBaseline(ctx, sid, account, character, probe)
		if failure == "write" {
			if !errors.Is(err, context.DeadlineExceeded) || runtime.CommitEnter(ctx, sid) == nil {
				t.Fatal("partial baseline", err)
			}
		} else {
			if err != nil || len(probe.frames) != 49 || probe.chunks != 0 {
				t.Fatal(err, len(probe.frames))
			}
			if runtime.StreamBaseline(ctx, sid, account, character, probe) == nil || runtime.CommitEnter(ctx, sid) == nil {
				t.Fatal("replayed stream or skipped 219")
			}
			if f.presence.Len() != 0 || len(p.snapshot()) != 0 {
				t.Fatal("premature admission")
			}
		}
		if failure == "write" || failure == "interrupt" {
			canceled, stop := context.WithCancel(ctx)
			stop()
			if err := runtime.AbortEnter(canceled, sid); err != nil {
				t.Fatal("canceled abort", err)
			}
			if err := f.reg.AbortEnterWorld(sid, character); err != nil {
				t.Fatal(err)
			}
		} else {
			if _, err := f.reg.NextServerSeq(sid); err != nil {
				t.Fatal(err)
			}
			if err := f.reg.CompleteEnterWorld(sid, character); err != nil {
				t.Fatal(err)
			}
			if failure == "bootstrap" {
				p.StopOutbound("simulate broken connection")
			}
			if failure == "activation" {
				if err := live.Engine.EnqueueRemoveEntity(ctx, id); err != nil {
					t.Fatal(err)
				}
			}
			err := runtime.CommitEnter(ctx, sid)
			if failure != "" {
				if err == nil || f.presence.Len() != 0 || live.isReady(sid) {
					t.Fatal("partial activation", failure, err)
				}
				if err = runtime.AbortEnter(ctx, sid); err != nil {
					t.Fatal(err)
				}
			} else {
				if err != nil || !live.isReady(sid) || f.presence.Len() != 1 {
					t.Fatal("admission", err)
				}
				if handle, ok := f.presence.ResolveHandle(sid, 1); !ok || handle != id {
					t.Fatal("owner handle")
				}
				if _, err = live.Engine.EnqueuePlayerView(ctx, id); err != nil {
					t.Fatal(err)
				}
				if len(callsFor(p, proto.OpcodeEntityCreate)) != 0 || len(callsFor(p, proto.OpcodeStatGroup)) != 2 {
					t.Fatal(p.opcodes())
				}
				if err = runtime.ExitWorld(ctx, sid, account, character); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.reg.CompleteLeaveWorld(sid, character); err != nil {
				t.Fatal(err)
			}
		}
		if err := runtime.AbortEnter(ctx, sid); err != nil {
			t.Fatal(err)
		}
		if _, ok := live.Index.Entity(id); ok || len(runtime.pending) != 0 || live.isReady(sid) || f.presence.Len() != 0 || loader.releases != n+1 || loader.loads != loader.releases {
			t.Fatal("leaked epoch", n, loader)
		}
		if _, err = live.Engine.EnqueuePlayerView(ctx, id); err == nil {
			t.Fatal("leaked actor")
		}
		if s, ok := f.reg.Get(sid); !ok || s.State != session.StateAuthenticated {
			t.Fatal(s)
		}
		p.StopOutbound("done")
	}
}

func TestStreamedRollbackWithViewer(t *testing.T) {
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
	viewer, sid := f.addSession(DefaultOutboundPolicy()), f.addSession(DefaultOutboundPolicy())
	peer := f.prods[viewer]
	defer peer.StopOutbound("done")
	defer f.prods[sid].StopOutbound("done")
	f.activate(viewer, 13, 99, world.CellCoord{})
	if err = live.Index.Put(EntityPresentation{EntityID: 99, Kind: sim.KindPlayer}); err != nil {
		t.Fatal(err)
	}
	f.bootstrap(viewer)
	if err = f.reg.Authenticate(sid, "sub", 100, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err = f.reg.BeginEnterWorld(sid, 3001); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for n := range proto.MaxArrayCount - 1 {
		if err := live.Index.Put(EntityPresentation{EntityID: sim.EntityID(5000 + n), Kind: sim.KindGroundItem, Proto: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err = runtime.PrepareEnter(ctx, sid, 100, 3001); !errors.Is(err, ErrWorldEntryRetry) || loader.releases != 1 || len(runtime.pending) != 0 {
		t.Fatal("oversized snapshot", err, loader)
	}
	for n := range proto.MaxArrayCount - 1 {
		live.Index.Remove(sim.EntityID(5000 + n))
	}
	if err = runtime.PrepareEnter(ctx, sid, 100, 3001); err != nil {
		t.Fatal(err)
	}
	id := runtime.pending[sid].entity
	probe := &terrainProbe{t: t, source: w, now: worldRuntimeBase}
	runtime.stream.terrain.tick = func() uint32 { return uint32(probe.now.Sub(worldRuntimeBase) / (50 * time.Millisecond)) }
	runtime.stream.terrain.now = func() time.Time { return probe.now }
	runtime.stream.terrain.wait = func(ctx context.Context, d time.Duration) error { probe.now = probe.now.Add(d); return ctx.Err() }
	if err = runtime.StreamBaseline(ctx, sid, 100, 3001, probe); err != nil || len(peer.snapshot()) != 1 {
		t.Fatal("premature publication", err, peer.opcodes())
	}
	if _, err = f.reg.NextServerSeq(sid); err != nil {
		t.Fatal(err)
	}
	if err = f.reg.CompleteEnterWorld(sid, 3001); err != nil {
		t.Fatal(err)
	}
	if err = live.Engine.EnqueueRemoveEntity(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err = runtime.CommitEnter(ctx, sid); !errors.Is(err, sim.ErrEntityNotFound) {
		t.Fatal(err)
	}
	if err = runtime.AbortEnter(ctx, sid); err != nil {
		t.Fatal(err)
	}
	creates, removes := callsFor(peer, proto.OpcodeEntityCreate), callsFor(peer, proto.OpcodeEntityRemove)
	if len(creates) != 2 || len(removes) != 1 || decodeRemove(t, removes[0].payload).Entity != decodeCreate(t, creates[1].payload).Entity.Entity {
		t.Fatal("peer still sees player", peer.opcodes())
	}
	if loader.releases != 2 || f.presence.Len() != 1 || !live.isReady(viewer) || len(f.presence.Viewers(id)) != 0 {
		t.Fatal("rollback corrupted neighbor", loader)
	}
}
