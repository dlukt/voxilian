package gateway

import (
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestPrivateTreeWire(t *testing.T) {
	f := newFanoutFixture(t, 20)
	owner := f.addSession(DefaultOutboundPolicy())
	other := f.addSession(DefaultOutboundPolicy())
	for i, sid := range []session.ID{owner, other} {
		id := sim.EntityID(i + 1)
		f.activate(sid, int64(id), id, world.CellCoord{})
		f.source.put(EntityPresentation{EntityID: id})
		f.bootstrap(sid)
	}
	live := &PlayerFanout{FanoutRuntime: f.fanout}
	v, _ := sim.NewPlayerVitals(10)
	view := sim.PlayerView{Entity: sim.EntitySnapshot{ID: 1}, Status: sim.PlayerStatus{Vitals: v}}
	item := func(n int64) sim.PlayerInventoryItemState {
		return sim.PlayerInventoryItemState{ID: 9000000000 + n, Qty: 7, Hits: 10, Slot: "pack", ProtoID: int32(n), Enchants: []byte("{}")}
	}
	for i := 1; i <= 60; i++ {
		view.Durable.Items = append(view.Durable.Items, item(int64(i)))
	}
	// Even if the source order is reversed the parent must arrive first.
	root := item(60).ID
	view.Contents = []sim.ContainedItem{{RootID: root, ParentID: item(61).ID, Item: item(62)}, {RootID: root, ParentID: root, Item: item(61)}}
	live.OnPlayerRefresh(view)
	calls := callsFor(f.prods[owner], 211)
	if len(calls) != 2 || len(callsFor(f.prods[other], 211)) != 0 {
		t.Fatal("missing or leaked inventory", len(calls))
	}
	seen := make(map[uint32]uint16)
	for _, c := range calls {
		delta, err := proto.DecodeInventoryDelta(proto.NewDecoder(c.payload))
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range delta.Items {
			if row.Proto >= 61 && (row.Location != proto.InventoryLocationContainer || seen[row.Container] != row.Proto-1) {
				t.Fatal("missing earlier parent handle", row)
			}
			if id, ok := f.presence.ResolveInventory(owner, NetEntityID(row.Item)); !ok || id != item(int64(row.Proto)).ID {
				t.Fatal(row, id, ok)
			}
			seen[row.Item] = row.Proto
		}
	}
	if len(seen) != 62 {
		t.Fatal(len(seen))
	}
	view.Contents = nil
	view.Durable.Items = view.Durable.Items[:59]
	live.OnPlayerRefresh(view)
	if retired := callsFor(f.prods[owner], 206); len(retired) != 3 {
		t.Fatal("retired", len(retired))
	}
	for h, protoID := range seen {
		if _, ok := f.presence.ResolveInventory(owner, NetEntityID(h)); ok != (protoID < 60) {
			t.Fatal(h, protoID, ok)
		}
	}
}
