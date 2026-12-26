package gateway

import (
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestCommittedGroundAndEffectsUseViewerHandles(t *testing.T) {
	f := newFanoutFixture(t, 20)
	f.fanout.Close()
	index := NewPresentationIndex()
	r, err := NewFanoutRuntime(f.presence, f.reg, index, 20)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	f.fanout = r
	live := &PlayerFanout{FanoutRuntime: r, Index: index}
	a, b, far := f.addSession(DefaultOutboundPolicy()), f.addSession(DefaultOutboundPolicy()), f.addSession(DefaultOutboundPolicy())
	for i, sid := range []session.ID{a, b, far} {
		id := sim.EntityID(i + 1)
		pos := world.Vec3{}
		if sid == far {
			pos.X = 640
		}
		cell, _ := world.CellForPosition(pos)
		f.activate(sid, int64(id), id, cell)
		if err := index.Put(EntityPresentation{EntityID: id, Kind: sim.KindPlayer, Position: pos}); err != nil {
			t.Fatal(err)
		}
		f.bootstrap(sid)
	}
	item := sim.PlayerInventoryItemState{ID: 99, ProtoID: 5, Slot: "hand", Qty: 1}
	if err := live.SendInventory(1, []sim.PlayerInventoryItemState{item}); err != nil {
		t.Fatal(err)
	}
	_, old, err := f.presence.inventoryHandle(1, 99, false)
	if err != nil {
		t.Fatal(err)
	}
	live.OnWorldEvent(sim.WorldEvent{Entity: 40, Kind: sim.KindGroundItem, Proto: 5})
	ha, ok, _ := f.presence.VisibleHandle(a, 40)
	hb, okb, _ := f.presence.VisibleHandle(b, 40)
	if !ok || !okb || ha == hb {
		t.Fatalf("expected distinct handles %d %d", ha, hb)
	}
	r.OnCombatEvent(sim.CombatEvent{Effect: sim.EffectHit, Source: 1, Target: 40})
	for _, sid := range []session.ID{a, b} {
		calls := callsFor(f.prods[sid], proto.OpcodeEffect)
		if len(calls) != 1 {
			t.Fatalf("sid=%d calls=%+v", sid, calls)
		}
		effect, err := proto.DecodeEffect(proto.NewDecoder(calls[0].payload))
		h, _, _ := f.presence.VisibleHandle(sid, 40)
		if err != nil || effect.Target != uint32(h) || effect.ID != uint16(sim.EffectHit) {
			t.Fatalf("effect %+v %v", effect, err)
		}
	}
	if calls := callsFor(f.prods[far], proto.OpcodeEffect); len(calls) > 0 {
		t.Fatal("distant effect")
	}
	live.OnWorldEvent(sim.WorldEvent{Entity: 40, Kind: sim.KindGroundItem, Removed: true})
	if _, ok := f.presence.ResolveHandle(a, ha); ok {
		t.Fatal("removed ground handle usable")
	}
	v, _ := sim.NewPlayerVitals(10)
	live.OnPlayerRefresh(sim.PlayerView{Entity: sim.EntitySnapshot{ID: 1}, Status: sim.PlayerStatus{Vitals: v}})
	if _, ok := f.presence.ResolveInventory(a, old); ok {
		t.Fatal("former owner retained private handle")
	}
	if len(callsFor(f.prods[a], proto.OpcodeStatGroup)) != 1 || len(callsFor(f.prods[b], proto.OpcodeStatGroup)) != 0 {
		t.Fatal("private HUD leak")
	}
	death := mustDeathRuntime(t, f)
	death.OnDeathCompleted(completedEv(1, 1, 1, world.Vec3{X: 512}))
	if got, _ := index.Entity(1); got.Position.X != 512 {
		t.Fatalf("stale placement %+v", got)
	}
}

func TestPrivateVigorUsesEffectiveRestLimit(t *testing.T) {
	v, _ := sim.NewPlayerVitals(25)
	for _, tc := range []struct {
		reduction int
		want      int32
	}{{0, 80}, {35, 45}, {80, 10}} {
		s := sim.PlayerStatus{Vitals: v, RestReduction: tc.reduction}
		stats, err := statusStats(s)
		if err != nil || stats[2].CurMax != tc.want || s.Vitals.RestThreshold != 80 {
			t.Fatal(stats, s, err)
		}
	}
}

func TestPrivatePerceptionEvents(t *testing.T) {
	f := newFanoutFixture(t, 20)
	a, b := f.addSession(DefaultOutboundPolicy()), f.addSession(DefaultOutboundPolicy())
	for i, sid := range []session.ID{a, b} {
		id := sim.EntityID(i + 1)
		f.activate(sid, int64(id), id, world.CellCoord{})
		f.source.put(EntityPresentation{EntityID: id})
		f.bootstrap(sid)
	}
	changed := sim.Perception{LightDelta: -44, Effects: 1}
	f.fanout.OnPerception(1, sim.Perception{}, changed)
	f.fanout.OnPerception(1, changed, changed)
	f.fanout.OnPerception(1, changed, sim.Perception{LightDelta: -44})
	calls := callsFor(f.prods[a], proto.OpcodeStat)
	if len(calls) != 3 || len(callsFor(f.prods[b], proto.OpcodeStat)) != 0 {
		t.Fatal(calls)
	}
	for i, want := range []int32{120, 1, 0} {
		msg, err := proto.DecodeStat(proto.NewDecoder(calls[i].payload))
		if err != nil || msg.Entity != 1 || msg.Stat.StatID != []uint8{12, 13, 13}[i] || msg.Stat.Value != want {
			t.Fatal(msg, err)
		}
	}
}
