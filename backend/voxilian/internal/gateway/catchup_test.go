package gateway

import (
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func newLiveFanout(t *testing.T) (*fanoutFixture, *PlayerFanout) {
	t.Helper()
	f := newFanoutFixture(t, 20)
	f.fanout.Close()
	index := NewPresentationIndex()
	r, err := NewFanoutRuntime(f.presence, f.reg, index, 20)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	f.fanout = r
	if err = r.InstallShops(&ShopCatalog{rows: map[uint16][]proto.ShopListingEntry{2022: {{Listing: 2201, Price: 200, Qty: 20}}}}); err != nil {
		t.Fatal(err)
	}
	return f, &PlayerFanout{FanoutRuntime: r, Index: index}
}

func TestBaselineCutover(t *testing.T) {
	f, live := newLiveFanout(t)
	sid := f.addSession(DefaultOutboundPolicy())
	p := f.prods[sid]
	defer p.StopOutbound("done")
	b := entryPreview()
	b.View.Status.Vitals, _ = sim.NewPlayerVitals(25)
	b.View.Durable.Spells = []sim.PlayerAbilityState{{ID: 32, Ability: 10}}
	b.View.Durable.Items = []sim.PlayerInventoryItemState{{ID: 313, ProtoID: 1, Slot: "hand", Qty: 1}}
	live.OnWorldEvent(sim.WorldEvent{Entity: 10, Kind: sim.KindNPC, Proto: 2022})
	live.OnWorldEvent(sim.WorldEvent{Entity: 20, Kind: sim.KindGroundItem, Proto: 5})
	live.OnWorldEvent(sim.WorldEvent{Entity: 30, Kind: sim.KindHostile, Proto: 22, Appearance: sim.Appearance{Karma: -40, Hidden: true}})
	plan, err := f.presence.prepareBaseline(b, live.Index, live.shops.Load())
	if err != nil || len(plan.shops) != 1 {
		t.Fatal(plan, err)
	}
	if _, err = f.presence.activateBaseline(sid, plan, worldRuntimeBase); err != nil {
		t.Fatal(err)
	}
	live.OnWorldEvent(sim.WorldEvent{Entity: 20, Removed: true})
	live.OnWorldEvent(sim.WorldEvent{Entity: 40, Kind: sim.KindNPC, Proto: 2022})
	live.OnMovement(sim.MovementUpdate{EntityID: 30, Position: world.Vec3{X: 7}, Yaw: 123, Speed: 3, Tick: 6})
	f.drainPump()
	if len(p.snapshot()) != 0 {
		t.Fatal("pre-bootstrap sends", p.opcodes())
	}
	if err = live.BootstrapSession(t.Context(), sid); err != nil {
		t.Fatal(err)
	}
	if f.presence.entryPlan(sid) != nil || !live.isReady(sid) {
		t.Fatal("incomplete handoff")
	}
	groups := callsFor(p, proto.OpcodeStatGroup)
	if len(groups) != 2 || len(callsFor(p, proto.OpcodeInventoryDelta)) != 1 {
		t.Fatal("private baseline", p.opcodes())
	}
	if m, err := proto.DecodeStatGroup(proto.NewDecoder(groups[1].payload)); err != nil || m.Entity != 1 || len(m.Stats) != 3 || m.Stats[1].Value != 32 {
		t.Fatal(m, err)
	}
	if id, ok := f.presence.ResolveInventory(sid, 6); !ok || id != 313 {
		t.Fatal(id, ok)
	}
	creates := callsFor(p, proto.OpcodeEntityCreate)
	if len(creates) != 1 || decodeCreate(t, creates[0].payload).Entity.Entity != 5 {
		t.Fatal("duplicated snapshot creates", p.opcodes())
	}
	removes := callsFor(p, proto.OpcodeEntityRemove)
	if len(removes) != 1 || decodeRemove(t, removes[0].payload).Entity != 3 {
		t.Fatal("missing retirement", p.opcodes())
	}
	if _, ok := f.presence.ResolveHandle(sid, 3); ok {
		t.Fatal("stale handle")
	}
	if got, ok := f.presence.ResolveHandle(sid, 4); !ok || got != 30 {
		t.Fatal(got, ok)
	}
	moves := callsFor(p, proto.OpcodeEntityMove)
	if len(moves) != 1 {
		t.Fatal("missing correction", p.opcodes())
	}
	if m := decodeMove(t, moves[0].payload); m.Entity != 4 || m.Pos.X != 7000 || m.Angle != 123 || m.Speed != 3 {
		t.Fatal(m)
	}
	lists := callsFor(p, proto.OpcodeShopList)
	if len(lists) != 1 {
		t.Fatal("duplicated shop", p.opcodes())
	}
	if m, err := proto.DecodeShopList(proto.NewDecoder(lists[0].payload)); err != nil || m.Vendor != 5 {
		t.Fatal(m, err)
	}
	stats := callsFor(p, proto.OpcodeStat)
	if len(stats) != 1 {
		t.Fatal("missing projection", p.opcodes())
	}
	if m, err := proto.DecodeStat(proto.NewDecoder(stats[0].payload)); err != nil || m.Entity != 4 || m.Stat.StatID != 14 || m.Stat.Value != 1 {
		t.Fatal(m, err)
	}
}

func TestCutoverPublicationDuringCatchup(t *testing.T) {
	f, live := newLiveFanout(t)
	sid := f.addSession(DefaultOutboundPolicy())
	p := f.prods[sid]
	defer p.StopOutbound("done")
	b := entryPreview()
	b.View.Status.Vitals, _ = sim.NewPlayerVitals(10)
	live.OnWorldEvent(sim.WorldEvent{Entity: 12, Kind: sim.KindPlayer})
	plan, err := f.presence.prepareBaseline(b, live.Index, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.presence.activateBaseline(sid, plan, worldRuntimeBase); err != nil {
		t.Fatal(err)
	}
	if err = live.RemovePresence(t.Context(), 999, 12); err != nil {
		t.Fatal(err)
	}
	live.OnWorldEvent(sim.WorldEvent{Entity: 13, Kind: sim.KindGroundItem, Proto: 4})
	// Pause admission of the new object's 204 after the index read.
	// A despawn and another spawn must finish without waiting for it.
	done := make(chan error, 1)
	func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		go func() { done <- live.BootstrapSession(t.Context(), sid) }()
		eventually(t, "catch-up acquired a handle", func() bool { _, ok, _ := f.presence.VisibleHandle(sid, 13); return ok })
		live.OnWorldEvent(sim.WorldEvent{Entity: 13, Removed: true})
		live.OnWorldEvent(sim.WorldEvent{Entity: 14, Kind: sim.KindGroundItem, Proto: 3})
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	creates, removes := callsFor(p, proto.OpcodeEntityCreate), callsFor(p, proto.OpcodeEntityRemove)
	if len(creates) != 2 || len(removes) != 2 {
		t.Fatal(p.opcodes())
	}
	if decodeCreate(t, creates[0].payload).Entity.Entity != 3 || decodeRemove(t, removes[0].payload).Entity != 2 || decodeRemove(t, removes[1].payload).Entity != 3 {
		t.Fatal(creates, removes)
	}
	if id, ok := f.presence.ResolveHandle(sid, 4); !ok || id != 14 {
		t.Fatal(id, ok)
	}
	live.OnWorldEvent(sim.WorldEvent{Entity: 14, Removed: true})
	if len(callsFor(p, proto.OpcodeEntityRemove)) != 3 {
		t.Fatal("missed live handoff")
	}
}
