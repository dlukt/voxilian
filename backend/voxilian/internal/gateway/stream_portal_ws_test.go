package gateway

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/persist"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

// Place a returning player 20 cm east of the gate. Use the actual
// creation and recovery transactions for starter gear and abilities.
type vaultStart struct{ *content.Catalog }

func (s vaultStart) Starter() character.StarterProfile {
	p := s.Catalog.Starter()
	p.PosX = -84800
	return p
}

type streamInterruption struct {
	next             MessageHandler
	opcode           uint16
	reached, release chan struct{}
	fired            atomic.Bool
}

func (g *streamInterruption) Handle(ctx context.Context, sid session.ID, h proto.Header, d *proto.Decoder, send SendFunc) error {
	return g.next.Handle(ctx, sid, h, d, func(op, v uint16, encode func(*proto.Encoder) error) error {
		if err := send(op, v, encode); err != nil {
			return err
		}
		if op == g.opcode && g.fired.CompareAndSwap(false, true) {
			close(g.reached)
			select {
			case <-g.release:
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
				return context.DeadlineExceeded
			}
		}
		return nil
	})
}

type streamJourney struct {
	*wsFanoutEnv
	dsn                string
	store              *store.PGStore
	live               *PlayerFanout
	saver              *sim.Saver
	account, character int64
	world              world.WorldSource
	pace               chan chan struct{}
	gate               *streamInterruption
}

func newStreamJourney(t *testing.T, info world.Info, subject string, edge ServerDeps) *streamJourney {
	t.Helper()
	ctx := t.Context()
	w, err := world.Load("../../world.toml", "../../seed/world", info)
	if err != nil {
		t.Fatal(err)
	}
	db := simtest.StartPostgres18(t)
	migrations, err := store.OpenMigrator(ctx, db.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer migrations.Close()
	if err = migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, db.DSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	chars, err := character.NewService(vaultStart{c}, c.NamePolicy(), st)
	if err != nil {
		t.Fatal(err)
	}
	account, err := st.EnsureAccount(ctx, subject, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := chars.Create(ctx, account, character.CreateRequest{Name: "Nord", Stats: [6]uint8{20, 20, 20, 20, 20, 20}, SpellIDs: []uint16{2}, SkillIDs: []uint16{421}})
	if err != nil {
		t.Fatal(err)
	}
	presence, err := NewWorldPresenceRegistry(testPolicy(), w)
	if err != nil {
		t.Fatal(err)
	}
	index := NewPresentationIndex()
	fan, err := NewFanoutRuntime(presence, session.NewRegistry(), index, 20)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fan.Close)
	live := &PlayerFanout{FanoutRuntime: fan, Index: index}
	shops, err := NewShopCatalog(c.Mobs())
	if err != nil {
		t.Fatal(err)
	}
	if err = fan.InstallShops(shops); err != nil {
		t.Fatal(err)
	}
	clk := new(gwTestClock)
	eng, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: clk, RNG: &gwTestRNG{}, Collision: w, RunGate: gwStaticGate{true}, Movement: live, Vitals: fan,
		Progression: sim.Progression{Lookup: c.Ability, Available: c.Available, Changed: fan.OnAbilityChange},
		Spells:      c.CastProfile, Equipment: c.Equipment, Commerce: c.Commerce(), ItemSpell: c.ItemSpell, Food: c.Food,
		WorldEvents: live.OnWorldEvent, CombatEvents: fan.OnCombatEvent, Refresh: live.OnPlayerRefresh,
	})
	if err != nil {
		t.Fatal(err)
	}
	live.Engine = eng
	if err = eng.InstallLandmarks(); err != nil {
		t.Fatal(err)
	}
	if err = eng.InstallPopulation(c.Mobs()); err != nil {
		t.Fatal(err)
	}
	if pop := eng.Population(); pop.Active != 148 || pop.Waiting != 0 {
		t.Fatal(pop)
	}
	saver, err := sim.NewSaver(sim.SaverConfig{Interval: time.Minute, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	players, err := persist.NewPlayers(st, eng, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	cancel, done := runSimOwner(t, eng)
	t.Cleanup(func() { stopSimOwner(t, cancel, done) })
	g := &streamJourney{dsn: db.DSN, store: st, live: live, saver: saver, account: account, character: id, world: w, pace: make(chan chan struct{}), gate: &streamInterruption{opcode: proto.OpcodeChunkFragment, reached: make(chan struct{}), release: make(chan struct{})}}
	if info.Mode == world.ModeProcedural {
		g.gate.opcode = proto.OpcodeCellSnapshot
	}
	edge.Accounts = st
	if edge.Admin.Ready != nil {
		ops := admin.Operations{Ready: edge.Admin.Ready, Store: st, Characters: chars, Registry: fan.sessions, Now: edge.Now, Engine: eng, SaveNow: players.SaveNow}
		edge.Admin.Execute = ops.Execute
	}
	g.wsFanoutEnv = serveStreamingWS(t, live, clk, chars, players, edge, func(r *WorldSessionRuntime, next *EnterWorldHandler) MessageHandler {
		characters, err := NewCharacterHandler(chars, fan.sessions, r, next)
		if err != nil {
			t.Fatal(err)
		}
		g.gate.next = characters
		stream := r.stream.terrain
		stream.now = func() time.Time {
			return worldRuntimeBase.Add(time.Duration(eng.CurrentTick()) * 50 * time.Millisecond)
		}
		stream.wait = func(ctx context.Context, _ time.Duration) error {
			release := make(chan struct{})
			select {
			case g.pace <- release:
			case <-ctx.Done():
				return ctx.Err()
			case <-t.Context().Done():
				return t.Context().Err()
			}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			case <-t.Context().Done():
				return t.Context().Err()
			}
		}
		return g.gate
	})
	return g
}

// A populated world produces dozens of updates per tick. Advancing
// all 46 return ticks at once can overflow the 1024-event FIFO before
// its worker is scheduled. Order a no-op control behind each batch,
// as in drainPump. No wall-clock delay or extra movement is needed.
func (g *streamJourney) advance(t *testing.T, ticks int, deadline time.Time) {
	t.Helper()
	for range ticks {
		tick := g.engine.CurrentTick() + 1
		g.pulse(t, 1)
		g.waitTick(t, tick, deadline)
		if err := g.fanout.RemovePresence(t.Context(), 0, 0); err != nil {
			t.Fatal(err)
		}
	}
}

// Advance exactly one simulation tick only on a real pacing wait.
// Never drive held movement while waiting on the socket writer.
func (g *streamJourney) drain(t *testing.T, rec *wsRecorder, complete func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !complete() {
		if time.Now().After(deadline) || rec.isClosed() {
			t.Fatalf("stream interrupted at tick %d: cells %d, chunks %d, ready %d", g.engine.CurrentTick(), rec.count(proto.OpcodeCellSnapshot), rec.count(proto.OpcodeChunkFragment), rec.count(proto.OpcodeWorldReady))
		}
		select {
		case proceed := <-g.pace:
			g.advance(t, 1, deadline)
			close(proceed)
		case <-time.After(time.Millisecond):
		}
	}
}

func (g *streamJourney) checkRetired(t *testing.T, sid session.ID) {
	t.Helper()
	eventually(t, "disconnected", func() bool { _, ok := g.reg.Get(sid); return !ok })
	if _, err := g.saver.Inspect(sim.AggregateKey{Kind: sim.AggregateCharacter, ID: g.character}); !errors.Is(err, sim.ErrAggregateNotTracked) {
		t.Fatal("registration leak", err)
	}
	if g.presence.Len() != 0 || g.live.terrainFor(sid) != nil || g.live.isReady(sid) {
		t.Fatal("dangling session")
	}
}

func TestStreamedPortalPG(t *testing.T) {
	for _, info := range []world.Info{{Mode: world.ModeClassic, Version: 1}, {Mode: world.ModeProcedural, Version: 1, Seed: 125}} {
		t.Run(fmt.Sprintf("mode%d", info.Mode), func(t *testing.T) {
			g := newStreamJourney(t, info, "road-traveler", ServerDeps{})
			sid, conn, rec := g.connect(t, g.account, "road-traveler")
			select {
			case <-g.gate.reached:
			case <-time.After(5 * time.Second):
				t.Fatal("missing initial frame", rec.trace())
			}
			eventually(t, "partial stream", func() bool { return rec.count(g.gate.opcode) == 1 })
			snap, _ := g.reg.Get(sid)
			if snap.State != session.StateCharacterSelected || g.presence.Len() != 0 || rec.count(proto.OpcodeWorldReady) != 0 {
				t.Fatal(snap, rec.trace())
			}
			_ = conn.CloseNow()
			_ = snap.Conn.CloseNow()
			close(g.gate.release)
			g.checkRetired(t, sid)
			g.walk(t)
		})
	}
}

func (g *streamJourney) walk(t *testing.T) {
	t.Helper()
	sid, conn, rec := g.connect(t, g.account, "road-traveler")
	g.drain(t, rec, func() bool { return rec.count(proto.OpcodeStatGroup) >= 2 })
	snap, err := g.presence.Snapshot(sid)
	if err != nil {
		t.Fatal(err)
	}
	id := snap.EntityID
	if snap.CenterCell != (world.CellCoord{X: -3}) || snap.CharacterID != g.character || rec.count(proto.OpcodeInventoryDelta) != 1 || rec.count(proto.OpcodeShopList) == 0 {
		t.Fatal("bad recovery", snap, rec.trace())
	}
	snapshots, shops := len(snap.Cells), rec.count(proto.OpcodeShopList)
	chunks := func() int {
		if g.world.Info().Mode == world.ModeClassic {
			return snapshots * world.ChunksPerCell
		}
		return 0
	}
	if rec.count(proto.OpcodeCellSnapshot) != snapshots || rec.count(proto.OpcodeChunkFragment) != chunks() {
		t.Fatal("incomplete reconnect", snapshots, chunks())
	}
	seq := uint32(0)
	ack := func() {
		t.Helper()
		frames := rec.snapshot()
		last := frames[len(frames)-1].header.Seq
		seq++
		sendIntent(t, conn, proto.OpcodeAck, seq, proto.Ack{AckSeq: last}.Encode)
		eventually(t, "world ACK", func() bool {
			state, err := g.reg.FlowState(sid)
			return err == nil && state.Active && state.LastAck == last
		})
	}
	move := func(dir uint8) {
		t.Helper()
		seq++
		g.sendMove102(t, conn, seq, seq+100, dir, 0)
		eventually(t, "move admitted", func() bool { return g.ingress.lastMove.Load() == seq+100 })
	}
	ack()
	for _, leg := range []struct {
		dir      uint8
		ticks    int
		exit     float64
		district uint16
	}{{sim.MoveDirLeft, 2, -224, 1}, {sim.MoveDirRight, 46, -80, 0}} {
		move(leg.dir)
		g.advance(t, leg.ticks, time.Now().Add(5*time.Second))
		view, err := g.engine.EnqueuePlayerView(t.Context(), id)
		if err != nil || view.Entity.Position != (world.Vec3{X: leg.exit}) || view.Entity.LastProcessedInputSeq != seq+100 {
			t.Fatal("missed gate", view.Entity, err)
		}
		if n := g.live.DroppedMovementUpdates(); n != 0 {
			t.Fatalf("dropped %d movement events by the landing in district %d", n, leg.district)
		}
		move(0)
		eventually(t, "gate coverage", func() bool {
			snap, err = g.presence.Snapshot(sid)
			return err == nil && g.world.InteriorAt(snap.CenterCell) == leg.district
		})
		for _, c := range snap.Cells {
			if g.world.InteriorAt(c) != leg.district {
				t.Fatal("mixed districts", c)
			}
		}
		snapshots += len(snap.Cells)
		g.drain(t, rec, func() bool {
			return rec.count(proto.OpcodeCellSnapshot) >= snapshots && rec.count(proto.OpcodeChunkFragment) >= chunks()
		})
		eventually(t, "gate landing sent", func() bool {
			for _, fr := range rec.of(proto.OpcodeEntityMove) {
				m := fr.decodeEntityMove(t)
				if m.Entity == 1 && m.Pos.X == int32(leg.exit*1000) {
					return true
				}
			}
			return false
		})
		ack()
	}
	eventually(t, "reintroduced merchants", func() bool { return rec.count(proto.OpcodeShopList) >= 2*shops })
	if n := g.live.DroppedMovementUpdates(); n != 0 {
		t.Fatalf("dropped %d movement events during terrain delivery", n)
	}
	visible := checkStreamTrace(t, rec.snapshot())
	checkTerrainWire(t, rec.snapshot(), g.world)
	if visible[1].Pos.X != -80000 || rec.count(proto.OpcodeCellSnapshot) != snapshots || rec.count(proto.OpcodeChunkFragment) != chunks() || rec.count(proto.OpcodeWorldReady) != 1 || rec.isClosed() {
		t.Fatal("incomplete trace", visible[1], snapshots, rec.count(proto.OpcodeCellSnapshot), rec.count(proto.OpcodeChunkFragment))
	}
	if h, ok := g.presence.ResolveHandle(sid, 1); !ok || h != id {
		t.Fatal("owner changed", h, id)
	}
	t.Logf("session %d: %d cells, %d chunks, %d shop lists, %d frames, tick %d", sid, snapshots, chunks(), rec.count(proto.OpcodeShopList), len(rec.snapshot()), g.engine.CurrentTick())
	_ = conn.CloseNow()
	g.checkRetired(t, sid)
}
