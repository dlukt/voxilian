package gateway

import (
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestViewerSpecificAppearance(t *testing.T) {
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
		v := sim.Appearance{Karma: 30}
		if sid == b {
			v.Senses = 6
		}
		if err := index.Put(EntityPresentation{EntityID: id, Kind: sim.KindPlayer, Position: pos, Appearance: v}); err != nil {
			t.Fatal(err)
		}
		if sid == a {
			live.OnWorldEvent(sim.WorldEvent{Entity: 40, Kind: sim.KindHostile, Proto: 1001, Appearance: sim.Appearance{Karma: -40, Hidden: true}})
		}
		f.bootstrap(sid)
	}
	verify := func(sid session.ID, want ...int32) {
		t.Helper()
		calls := callsFor(f.prods[sid], proto.OpcodeStat)
		if len(calls) != len(want) {
			t.Fatal(sid, calls, want)
		}
		h, _, _ := f.presence.VisibleHandle(sid, 40)
		for i, val := range want {
			msg, err := proto.DecodeStat(proto.NewDecoder(calls[i].payload))
			if err != nil || msg.Entity != uint32(h) || msg.Stat.StatID != 14 || msg.Stat.Value != val {
				t.Fatal(msg, err, h, val)
			}
		}
	}
	verify(a, 1)
	verify(b, 6)
	verify(far)
	if !live.OnAppearance(1, sim.Appearance{Karma: 12, Senses: 2}) || !live.OnAppearance(40, sim.Appearance{Karma: -25}) {
		t.Fatal("fanout admission")
	}
	f.drainPump()
	verify(a, 1, 2, 0)
	verify(b, 6, 0)
	verify(far)
	live.OnMovement(sim.MovementUpdate{EntityID: 40, Tick: 4, Position: world.Vec3{X: 640}})
	f.drainPump()
	if !live.OnAppearance(40, sim.Appearance{Hidden: true}) {
		t.Fatal("hidden admission")
	}
	f.drainPump()
	verify(far, 1)
	if len(callsFor(f.prods[a], proto.OpcodeStat)) != 3 || len(callsFor(f.prods[b], proto.OpcodeStat)) != 2 {
		t.Fatal("cue leaked beyond AOI")
	}
	live.OnWorldEvent(sim.WorldEvent{Entity: 40, Removed: true})
	if live.OnAppearance(40, sim.Appearance{Hidden: true}) {
		t.Fatal("retired entity")
	}
	f.drainPump()
	if len(callsFor(f.prods[far], proto.OpcodeStat)) != 1 {
		t.Fatal("stale cue")
	}
}

func TestOverrideClearsOnTheOriginalHandle(t *testing.T) {
	f := newFanoutFixture(t, 20)
	sid := f.addSession(DefaultOutboundPolicy())
	f.activate(sid, 1, 1, world.CellCoord{})
	f.source.put(EntityPresentation{EntityID: 1, Kind: sim.KindPlayer})
	f.source.put(EntityPresentation{EntityID: 8, Kind: sim.KindPlayer, Appearance: sim.Appearance{Override: sim.VisualState{Flags: 128, Proto: 1001, Kind: sim.KindHostile}}})
	f.bootstrap(sid)
	h, ok, err := f.presence.VisibleHandle(sid, 8)
	if err != nil || !ok {
		t.Fatal(err)
	}
	prior, _ := f.source.Entity(8)
	f.fanout.changeVisual(sid, 8, prior.Appearance.Override, sim.VisualState{})
	calls := callsFor(f.prods[sid], proto.OpcodeStat)
	if len(calls) != 6 {
		t.Fatal(calls)
	}
	for i, want := range []int32{128, 1001, 2, 0, 0, 0} {
		msg, err := proto.DecodeStat(proto.NewDecoder(calls[i].payload))
		if err != nil || msg.Entity != uint32(h) || msg.Stat.StatID != uint8(14+i%3) || msg.Stat.Value != want {
			t.Fatal(msg, err, want)
		}
	}
	if got, ok := f.presence.ResolveHandle(sid, h); !ok || got != 8 {
		t.Fatal("lost original handle")
	}
}
