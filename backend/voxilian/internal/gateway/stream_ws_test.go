package gateway

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Use the production lifecycle and writer. Tests may place a barrier
// around a send, but must still write through that same writer.
func serveStreamingWS(t *testing.T, live *PlayerFanout, clk *gwTestClock, chars CharacterLookup, loader PlayerBootstrapLoader, edge ServerDeps, prepare func(*WorldSessionRuntime, *EnterWorldHandler) MessageHandler) *wsFanoutEnv {
	t.Helper()
	reg, presence, engine := live.sessions, live.presence, live.Engine
	ingress := &ingressRecorder{inner: engine}
	var rt *WorldSessionRuntime
	var err error
	if players, ok := loader.(PlayerLifetime); ok {
		rt, err = NewPersistentWorldRuntime(live, players, time.Now)
	} else {
		rt, err = NewStreamingWorldRuntime(live, loader, time.Now, &recordingDownstream{})
	}
	if err != nil {
		t.Fatal(err)
	}
	enter, err := NewEnterWorldHandler(EnterWorldHandlerDeps{Characters: chars, Registry: reg, Baseline: rt, WorldEnter: rt, WorldExit: rt, Tick: engine.CurrentTick})
	if err != nil {
		t.Fatal(err)
	}
	enter.Next, err = NewGameplayIngressHandler(presence, ingress, time.Now, nil)
	if err != nil {
		t.Fatal(err)
	}
	var handler MessageHandler = enter
	if prepare != nil {
		handler = prepare(rt, enter)
	}
	reaper, err := NewSessionReaper(reg, presence, rt)
	if err != nil {
		t.Fatal(err)
	}
	liveness, err := NewTransportLiveness(presence, reg, reaper, time.Now, ProdTickerFactory)
	if err != nil {
		t.Fatal(err)
	}
	edge.Registry, edge.Handler, edge.Tick, edge.Liveness = reg, handler, engine.CurrentTick, liveness
	server := NewServer(edge)
	ts := httptest.NewServer(server)
	t.Cleanup(func() { ts.Close(); server.Close() })
	return &wsFanoutEnv{reg: reg, presence: presence, fanout: live.FanoutRuntime, engine: engine, clk: clk, ingress: ingress, runtime: rt, enter: enter, server: server, ts: ts}
}

type readyBarrier struct {
	next    MessageHandler
	paused  chan struct{}
	proceed chan struct{}
}

func (b *readyBarrier) Handle(ctx context.Context, sid session.ID, h proto.Header, d *proto.Decoder, send SendFunc) error {
	pause := func() error {
		select {
		case b.paused <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
			return context.DeadlineExceeded
		}
		select {
		case <-b.proceed:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
			return context.DeadlineExceeded
		}
	}
	return b.next.Handle(ctx, sid, h, d, func(op, ver uint16, encode func(*proto.Encoder) error) error {
		if op != proto.OpcodeWorldReady {
			return send(op, ver, encode)
		}
		if err := pause(); err != nil {
			return err
		}
		if err := send(op, ver, encode); err != nil {
			return err
		}
		return pause()
	})
}

func TestStreamingWebSocketBarrier(t *testing.T) {
	for _, mode := range []uint8{world.ModeClassic, world.ModeProcedural} {
		for _, fail := range []bool{false, true} {
			t.Run(fmt.Sprintf("mode%d/fail%t", mode, fail), func(t *testing.T) {
				checkStreamingBarrier(t, mode, fail)
			})
		}
	}
}

func checkStreamingBarrier(t *testing.T, mode uint8, fail bool) {
	t.Helper()
	w, err := world.Load("../../world.toml", "../../seed/world", world.Info{Mode: mode, Version: 1, Seed: 0})
	if err != nil {
		t.Fatal(err)
	}
	f, live := newLiveFanout(t)
	f.presence.source = w
	clk := new(gwTestClock)
	live.Engine, err = sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: clk, RNG: &gwTestRNG{}, Collision: w, RunGate: gwStaticGate{true}, Movement: live, WorldEvents: live.OnWorldEvent})
	if err != nil {
		t.Fatal(err)
	}
	cancel, done := runSimOwner(t, live.Engine)
	t.Cleanup(func() { stopSimOwner(t, cancel, done) })
	live.OnWorldEvent(sim.WorldEvent{Entity: 400, Kind: sim.KindNPC, Proto: 2022})
	live.OnWorldEvent(sim.WorldEvent{Entity: 401, Kind: sim.KindGroundItem, Proto: 1})
	gate := &readyBarrier{paused: make(chan struct{}, 2), proceed: make(chan struct{}, 2)}
	loader := &stagedLoader{}
	e := serveStreamingWS(t, live, clk, &multiChars{byAccount: map[int64]int64{11: 500}}, loader, ServerDeps{}, func(r *WorldSessionRuntime, next *EnterWorldHandler) MessageHandler {
		gate.next = next
		// Keep the real tick limiter, advancing virtual time at each wait.
		s := r.stream.terrain
		s.now = func() time.Time {
			return worldRuntimeBase.Add(time.Duration(live.Engine.CurrentTick()) * 50 * time.Millisecond)
		}
		s.wait = func(ctx context.Context, d time.Duration) error {
			tick := live.Engine.CurrentTick()
			clk.current().pulse(worldRuntimeBase)
			for live.Engine.CurrentTick() == tick {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(50 * time.Microsecond):
				}
			}
			return nil
		}
		return gate
	})
	sid, conn, rec := e.connect(t, 11, "one")
	await := func() {
		t.Helper()
		select {
		case <-gate.paused:
		case <-time.After(7 * time.Second):
			t.Fatal("did not reach readiness barrier", rec.trace())
		}
	}
	await()
	chunks := 0
	if mode == world.ModeClassic {
		chunks = 196
	}
	baseline := 1 + 49 + 1 + chunks
	eventually(t, "baseline physically received", func() bool { return len(rec.snapshot()) == baseline })
	frames := rec.snapshot()
	for i, fr := range frames {
		want := proto.OpcodeCellSnapshot
		switch {
		case i == 0:
			want = proto.OpcodeCharacterOp
		case i == 50:
			want = proto.OpcodeShopList
		case i > 50:
			want = proto.OpcodeChunkFragment
		}
		if fr.header.Seq != uint32(i+1) || fr.header.Opcode != want {
			t.Fatal(i, fr.header)
		}
	}
	_, d, err := proto.DecodeFrame(frames[50].raw)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := proto.DecodeShopList(d); err != nil || list.Vendor != 2 || list.Listings[0].Listing != 2201 {
		t.Fatal(list, err)
	}
	e.runtime.mu.Lock()
	id := e.runtime.pending[sid].entity
	e.runtime.mu.Unlock()
	assertDormant := func() {
		t.Helper()
		snap, ok := e.reg.Get(sid)
		if !ok || snap.State != session.StateCharacterSelected || live.isReady(sid) || e.presence.Len() != 0 {
			t.Fatal("early visibility", snap)
		}
		if _, ok := live.Index.Entity(id); ok {
			t.Fatal("early publication")
		}
		if _, err := e.engine.EnqueuePlayerView(t.Context(), id); err == nil {
			t.Fatal("early gameplay")
		}
		if state, err := e.reg.FlowState(sid); err != nil || state.Active {
			t.Fatal("premature ack", state, err)
		}
	}
	assertDormant()
	live.OnWorldEvent(sim.WorldEvent{Entity: 401, Removed: true})
	live.OnWorldEvent(sim.WorldEvent{Entity: 402, Kind: sim.KindGroundItem, Proto: 4})
	if fail {
		s, _ := e.reg.Get(sid)
		_ = s.Conn.CloseNow()
		gate.proceed <- struct{}{}
		eventually(t, "aborted entry", func() bool { _, ok := e.reg.Get(sid); return !ok && rec.isClosed() })
		if len(rec.snapshot()) != baseline || e.presence.Len() != 0 || loader.releases != 1 {
			t.Fatal("failed write leaked", rec.trace(), loader)
		}
		if _, err := e.engine.EnqueuePlayerView(t.Context(), id); err == nil {
			t.Fatal("leaked actor")
		}
		return
	}
	gate.proceed <- struct{}{}
	await()
	eventually(t, "219 visible", func() bool { return rec.count(proto.OpcodeWorldReady) == 1 })
	assertDormant()
	if len(rec.snapshot()) != baseline+1 {
		t.Fatal("traffic crossed barrier", rec.trace())
	}
	gate.proceed <- struct{}{}
	eventually(t, "private HUD", func() bool { return rec.count(proto.OpcodeStatGroup) == 2 })
	eventually(t, "active player", func() bool { _, err := e.engine.EnqueuePlayerView(t.Context(), id); return err == nil })
	if (live.terrainFor(sid) != nil) != (mode == world.ModeClassic) {
		t.Fatal("wrong terrain sender lifetime", mode)
	}
	frames = rec.snapshot()
	if len(frames) != baseline+5 || frames[baseline].header.Opcode != proto.OpcodeWorldReady || rec.count(proto.OpcodeShopList) != 1 {
		t.Fatal(rec.trace())
	}
	if frames[baseline+1].decodeEntityCreate(t).Entity.Entity != 4 || frames[baseline+2].decodeEntityRemove(t).Entity != 3 {
		t.Fatal("bad handle replacement")
	}
	if state, err := e.reg.FlowState(sid); err != nil || !state.Active || state.LastAck != frames[baseline].header.Seq {
		t.Fatal(state, err)
	}
	_ = conn.CloseNow()
	eventually(t, "reaper", func() bool { _, ok := e.reg.Get(sid); return !ok })
	if e.presence.Len() != 0 || loader.releases != 1 || live.terrainFor(sid) != nil {
		t.Fatal("disconnect", loader)
	}
}
