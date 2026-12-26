package gateway

import (
	"sync"
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Replay the public frames as a client. A handle may reappear in
// full-cell snapshots, never after retirement or as a second create.
func checkStreamTrace(t *testing.T, frames []wsFrame) map[uint32]proto.EntityEntry {
	t.Helper()
	visible := map[uint32]proto.EntityEntry{}
	retired, listed := map[uint32]bool{}, map[uint32]bool{}
	for i, fr := range frames {
		h, d, err := proto.DecodeFrame(fr.raw)
		if err != nil || h.Seq != uint32(i+1) {
			t.Fatalf("frame %d: %+v %v", i, h, err)
		}
		introduce := func(e proto.EntityEntry) {
			prev, ok := visible[e.Entity]
			if e.Entity == 0 || retired[e.Entity] || ok && (h.Opcode == proto.OpcodeEntityCreate || prev.Kind != e.Kind || prev.Proto != e.Proto) {
				t.Fatalf("bad introduction at %d: %+v, previous %+v", i, e, prev)
			}
			visible[e.Entity] = e
		}
		require := func(id uint32, err error) {
			if _, ok := visible[id]; err != nil || !ok {
				t.Fatalf("op %d references unavailable handle %d at %d: %v", h.Opcode, id, i, err)
			}
		}
		switch h.Opcode {
		case proto.OpcodeCellSnapshot:
			m, err := proto.DecodeCellSnapshot(d)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range m.Entities {
				introduce(e)
			}
		case proto.OpcodeEntityCreate:
			introduce(fr.decodeEntityCreate(t).Entity)
		case proto.OpcodeEntityRemove:
			id := fr.decodeEntityRemove(t).Entity
			require(id, nil)
			retired[id] = true
			delete(visible, id)
		case proto.OpcodeEntityMove:
			m, err := proto.DecodeEntityMove(d)
			require(m.Entity, err)
			row := visible[m.Entity]
			row.Pos = m.Pos
			visible[m.Entity] = row
		case proto.OpcodeEffect:
			m, err := proto.DecodeEffect(d)
			require(m.Target, err)
		case proto.OpcodeStat:
			m, err := proto.DecodeStat(d)
			require(m.Entity, err)
		case proto.OpcodeStatGroup:
			m, err := proto.DecodeStatGroup(d)
			require(m.Entity, err)
		case proto.OpcodeShopList:
			m, err := proto.DecodeShopList(d)
			require(m.Vendor, err)
			if listed[m.Vendor] || len(m.Listings) == 0 {
				t.Fatal("duplicate or empty shop", m)
			}
			listed[m.Vendor] = true
		case proto.OpcodeError:
			t.Fatal("unexpected error", i)
		}
	}
	return visible
}

func TestStreamedCoverageWS(t *testing.T) {
	w, err := world.Load("../../world.toml", "../../seed/world", world.Info{Mode: world.ModeProcedural, Version: 1, Seed: 65})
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
	live.OnWorldEvent(sim.WorldEvent{Entity: 501, Kind: sim.KindNPC, Proto: 2022, Position: world.Vec3{X: -114}})
	live.OnWorldEvent(sim.WorldEvent{Entity: 502, Kind: sim.KindGroundItem, Proto: 3, Position: world.Vec3{X: 100}})
	live.OnWorldEvent(sim.WorldEvent{Entity: 503, Kind: sim.KindHostile, Proto: 21, Position: world.Vec3{X: 2}})
	e := serveStreamingWS(t, live, clk, &multiChars{byAccount: map[int64]int64{11: 500}}, &stagedLoader{}, ServerDeps{}, nil)
	sid, conn, rec := e.connect(t, 11, "one")
	eventually(t, "HUD", func() bool { return rec.count(proto.OpcodeStatGroup) == 2 })
	s, err := e.presence.Snapshot(sid)
	if err != nil || !s.Streamed {
		t.Fatal(s, err)
	}
	e.sendMove102(t, conn, 1, 77, sim.MoveDirLeft, 0)
	eventually(t, "input accepted", func() bool { return e.ingress.lastMove.Load() == 77 })
	e.pulse(t, 1)
	eventually(t, "crossed west boundary", func() bool {
		return rec.count(proto.OpcodeEntityRemove) == 1 && rec.count(proto.OpcodeShopList) == 1 && rec.count(proto.OpcodeEntityMove) == 1
	})
	if rec.count(proto.OpcodeCellSnapshot) != 56 || rec.count(proto.OpcodeEntityCreate) != 0 {
		t.Fatal(rec.trace())
	}
	h, ok, err := e.presence.VisibleHandle(sid, 501)
	if err != nil || !ok {
		t.Fatal(h, err)
	}
	live.OnCombatEvent(sim.CombatEvent{Effect: sim.EffectHit, Source: s.EntityID, Target: 501})
	eventually(t, "effect", func() bool { return rec.count(proto.OpcodeEffect) == 1 })
	visible := checkStreamTrace(t, rec.snapshot())
	if len(visible) != 3 || visible[uint32(h)].Proto != 2022 || visible[1].Pos.X != -175 {
		t.Fatal(visible)
	}
	// Drive the same sink used for spell remaps while the owner publishes
	// temporary objects. No simulation tick during the synthetic burst.
	var wg sync.WaitGroup
	wg.Go(func() {
		for n := range 16 {
			id := sim.EntityID(2000 + n)
			live.OnWorldEvent(sim.WorldEvent{Entity: id, Kind: sim.KindHostile, Proto: 31, Position: world.Vec3{X: 2}})
			live.OnCombatEvent(sim.CombatEvent{Effect: sim.EffectHit, Target: id})
			live.OnWorldEvent(sim.WorldEvent{Entity: id, Removed: true})
		}
	})
	for i, x := range []float64{250, 0, 250, 0, 250} {
		live.OnMovement(sim.MovementUpdate{EntityID: s.EntityID, Position: world.Vec3{X: x}, Tick: uint32(i + 2), Remapped: true})
	}
	f.drainPump()
	wg.Wait()
	death := mustDeathRuntime(t, f)
	death.OnDeathCompleted(completedEv(s.EntityID, 500, 1, world.Vec3{}))
	eventually(t, "respawn", func() bool { return rec.count(proto.OpcodeRespawn) == 1 })
	visible = checkStreamTrace(t, rec.snapshot())
	if rec.isClosed() || rec.count(proto.OpcodeChunkFragment) != 0 || rec.count(proto.OpcodeWorldReady) != 1 || len(visible) != 3 || visible[1].Pos.X != 0 {
		t.Fatal("inconsistent respawn", visible, rec.trace())
	}
	for id := range visible {
		if _, ok := e.presence.ResolveHandle(sid, NetEntityID(id)); !ok {
			t.Fatal("lost public handle", id)
		}
	}
	// Keep transitions arriving during raw disconnect. Delayed movement
	// and callbacks must not resurrect the old epoch.
	wg.Go(func() {
		for tick := uint32(101); tick < 130; tick++ {
			live.OnMovement(sim.MovementUpdate{EntityID: s.EntityID, Position: world.Vec3{X: float64(tick%2) * 33}, Tick: tick, Remapped: true})
		}
	})
	_ = conn.CloseNow()
	wg.Wait()
	eventually(t, "teardown", func() bool { _, ok := e.reg.Get(sid); return !ok })
	f.drainPump()
	if _, ok := live.Index.Entity(s.EntityID); ok || e.presence.Len() != 0 || live.isReady(sid) {
		t.Fatal("leaked viewer")
	}
}
