package gateway

import (
	"math"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestTradeReceiptWrap(t *testing.T) {
	for _, c := range []struct {
		sent, ack uint32
		ok        bool
	}{
		{0, 0, true}, {0, math.MaxUint32, false}, {math.MaxUint32, 0, true}, {7, 7, true}, {7, 6, false}, {7, 8, true}, {0, 1 << 31, false},
	} {
		var m flowMark
		if m.covered(c.ack) {
			t.Fatal("unwritten", c)
		}
		m.assign(c.sent)
		if m.covered(c.ack) != c.ok {
			t.Fatal(c)
		}
	}
}

func TestTradePreviewWriterAndAck(t *testing.T) {
	f := newFanoutFixture(t, 20)
	var sessions []session.ID
	item := func(id int64) sim.PlayerInventoryItemState {
		return sim.PlayerInventoryItemState{ID: id, ProtoID: int32(id), Qty: 7, Hits: 25, Slot: "pack", Enchants: []byte("{}")}
	}
	for i := range 3 {
		sid := f.addSession(DefaultOutboundPolicy())
		sessions = append(sessions, sid)
		t.Cleanup(func() { f.prods[sid].StopOutbound("done") })
		char := int64(100 + i)
		if err := f.reg.Authenticate(sid, "test", char, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err := f.reg.BeginEnterWorld(sid, char); err != nil {
			t.Fatal(err)
		}
		if err := f.reg.CompleteEnterWorld(sid, char); err != nil {
			t.Fatal(err)
		}
		id := sim.EntityID(i + 1)
		f.activate(sid, char, id, world.CellCoord{})
		f.source.put(EntityPresentation{EntityID: id})
		f.bootstrap(sid)
		if err := f.fanout.SendInventory(id, []sim.PlayerInventoryItemState{item(char)}); err != nil {
			t.Fatal(err)
		}
	}
	a, b, other := sessions[0], sessions[1], sessions[2]
	tr := f.trans[a]
	frames := func(sid session.ID, op uint16, n int) (proto.Header, *proto.Decoder) {
		t.Helper()
		var h proto.Header
		var d *proto.Decoder
		eventually(t, "trade update", func() bool {
			count := 0
			for _, frame := range f.trans[sid].recorded() {
				h, d, _ = proto.DecodeFrame(frame)
				if h.Opcode == op {
					count++
					if count == n {
						return true
					}
				}
			}
			return false
		})
		return h, d
	}
	frames(a, 211, 1)
	gate := make(chan struct{})
	tr.setHold(gate)
	ev := sim.TradeEvent{Revision: 11, Stage: sim.TradeUpdated, Sides: [2]sim.TradeSide{
		{Player: 1, Items: []sim.PlayerInventoryItemState{item(100)}},
		{Player: 2, Items: []sim.PlayerInventoryItemState{item(101)}, Contents: []sim.ContainedItem{
			{RootID: 101, ParentID: 202, Item: item(203)}, {RootID: 101, ParentID: 101, Item: item(202)},
		}},
	}}
	f.fanout.OnTrade(ev)
	if f.fanout.tradeRevision(a) != 0 {
		t.Fatal("queued preview acknowledged")
	}
	close(gate)
	h, d := frames(a, 212, 1)
	up, err := proto.DecodeOfferUpdate(d)
	if err != nil || len(up.Items) != 2 || up.State != 0 {
		t.Fatal(up, err)
	}
	if id, ok := f.presence.ResolveInventory(a, NetEntityID(up.Items[0].Item)); !ok || id != 100 {
		t.Fatal(id, ok)
	}
	_, d = frames(a, 211, 2)
	delta, err := proto.DecodeInventoryDelta(d)
	if err != nil || len(delta.Items) != 3 {
		t.Fatal(delta, err)
	}
	parent := uint32(0)
	for i, row := range delta.Items {
		if row.Container != parent || row.Location != proto.InventoryLocationPreview || i == 0 && row.Item != up.Items[1].Item {
			t.Fatal(row)
		}
		if _, ok := f.presence.ResolveInventory(a, NetEntityID(row.Item)); ok {
			t.Fatal("preview granted ownership")
		}
		if _, ok := f.presence.ResolveHandle(a, NetEntityID(row.Item)); ok {
			t.Fatal("preview became world handle")
		}
		parent = row.Item
	}
	ack := func(seq uint32) {
		t.Helper()
		if _, _, err := f.reg.ApplyAck(a, seq); err != nil {
			t.Fatal(err)
		}
	}
	ack(h.Seq - 1)
	if f.fanout.tradeRevision(a) != 0 {
		t.Fatal("acked partial update")
	}
	ack(h.Seq)
	if f.fanout.tradeRevision(a) != 11 || f.fanout.tradeRevision(b) != 0 {
		t.Fatal("bad barrier scope")
	}
	ev.Accepted[0] = true
	f.fanout.OnTrade(ev)
	_, d = frames(b, 212, 2)
	peer, err := proto.DecodeOfferUpdate(d)
	if err != nil || peer.State != 2 || f.fanout.tradeRevision(a) != 11 {
		t.Fatal(peer, err)
	}
	ev.Accepted[0] = false
	ev.Revision++
	f.fanout.OnTrade(ev)
	if f.fanout.tradeRevision(a) != 0 {
		t.Fatal("reused old acknowledgment")
	}
	h, d = frames(a, 212, 3)
	changed, err := proto.DecodeOfferUpdate(d)
	if err != nil || changed.Items[1].Item == up.Items[1].Item {
		t.Fatal(changed, err)
	}
	frames(a, 206, 3)
	ack(h.Seq)
	if f.fanout.tradeRevision(a) != 12 {
		t.Fatal("missing replacement revision")
	}
	ev.Stage = sim.TradeCanceled
	f.fanout.OnTrade(ev)
	_, d = frames(a, 213, 1)
	result, err := proto.DecodeTradeResult(d)
	if err != nil || result.OK != 0 || f.fanout.tradeRevision(a) != 0 {
		t.Fatal(result, err)
	}
	frames(a, 206, 6)
	for _, raw := range f.trans[other].recorded() {
		h, _, _ := proto.DecodeFrame(raw)
		if h.Opcode == 212 || h.Opcode == 213 || h.Opcode == 206 {
			t.Fatal("trade leaked", h)
		}
	}
}

func (p *methodRecordingProducer) tryMarkedCritical(sid session.ID, op, version uint16, encode func(*proto.Encoder) error, m *flowMark) error {
	return p.OutboundProducer.(markedProducer).tryMarkedCritical(sid, op, version, encode, m)
}
