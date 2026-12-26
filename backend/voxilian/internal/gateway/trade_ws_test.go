package gateway

import (
	"testing"

	"github.com/coder/websocket"
	"github.com/dlukt/voxilian/internal/proto"
)

func tradeFrame(t *testing.T, r *wsRecorder, n int) (proto.Header, proto.OfferUpdate) {
	t.Helper()
	eventually(t, "offer update", func() bool { return r.count(212) >= n })
	frame := r.of(212)[n-1]
	h, d, _ := proto.DecodeFrame(frame.raw)
	msg, err := proto.DecodeOfferUpdate(d)
	if err != nil {
		t.Fatal(err)
	}
	return h, msg
}
func ackTrade(t *testing.T, conn *websocket.Conn, seq uint32, h proto.Header) {
	t.Helper()
	sendIntent(t, conn, 125, seq, proto.Ack{AckSeq: h.Seq}.Encode)
}
func tradeResult(t *testing.T, r *wsRecorder, n int, want uint8) {
	t.Helper()
	eventually(t, "trade result", func() bool { return r.count(213) >= n })
	_, d, _ := proto.DecodeFrame(r.of(213)[n-1].raw)
	got, err := proto.DecodeTradeResult(d)
	if err != nil || got.OK != want {
		t.Fatal(got, err)
	}
}

func TestTradeWebSocketPG(t *testing.T) {
	g := newPairGame(t)
	mace := lastItems(t, g.attacker)[1].Item
	coins := lastItems(t, g.victim)[2].Item
	offer := proto.Offer{Target: g.target, Items: []uint32{mace}}
	sendIntent(t, g.left, 110, 1, offer.Encode)
	a, first := tradeFrame(t, g.attacker, 1)
	b, preview := tradeFrame(t, g.victim, 1)
	if len(preview.Items) != 1 || len(first.Items) != 1 || first.Items[0].Item != mace || first.With != g.target {
		t.Fatal(first, preview)
	}
	sendIntent(t, g.right, 112, 1, proto.Accept{}.Encode)
	expectDenial(t, g.victim, 1, proto.ErrorCodeActionDenied)
	ackTrade(t, g.left, 2, a)
	sendIntent(t, g.left, 112, 3, proto.Accept{}.Encode)
	_, accepted := tradeFrame(t, g.victim, 2)
	if accepted.State != 2 {
		t.Fatal(accepted)
	}
	ackTrade(t, g.right, 2, b)
	sendIntent(t, g.right, 111, 3, proto.Counter{Items: []uint32{preview.Items[0].Item}}.Encode)
	expectDenial(t, g.victim, 2, proto.ErrorCodeInvalidHandle)
	sendIntent(t, g.right, 111, 4, proto.Counter{Items: []uint32{coins}}.Encode)
	a, changed := tradeFrame(t, g.attacker, 3)
	b, counter := tradeFrame(t, g.victim, 3)
	if changed.State != 0 || counter.State != 0 || len(changed.Items) != 2 || changed.Items[1].Qty != 500 || counter.Items[0].Item != coins {
		t.Fatal(changed, counter)
	}
	// A delayed approval for the original offer cannot confirm these terms.
	sendIntent(t, g.left, 112, 4, proto.Accept{}.Encode)
	expectDenial(t, g.attacker, 1, proto.ErrorCodeActionDenied)
	ackTrade(t, g.right, 5, b)
	sendIntent(t, g.right, 112, 6, proto.Accept{}.Encode)
	_, pending := tradeFrame(t, g.attacker, 4)
	if pending.State != 2 || g.attacker.count(213) != 0 {
		t.Fatal(pending)
	}
	ackTrade(t, g.left, 5, a)
	sendIntent(t, g.left, 112, 6, proto.Accept{}.Encode)
	tradeResult(t, g.attacker, 1, 1)
	tradeResult(t, g.victim, 1, 1)
	for _, r := range []*wsRecorder{g.attacker, g.victim} {
		inv := r.of(211)
		result := r.of(213)[0].header
		if len(inv) < 2 || !proto.Serial32Before(inv[len(inv)-1].header.Seq, result.Seq) {
			t.Fatal("terminal before inventory")
		}
		for _, row := range lastEntries(t, r) {
			if row.Location == proto.InventoryLocationPreview {
				t.Fatal("stale preview")
			}
		}
	}
	sendIntent(t, g.left, 107, 7, proto.Drop{Item: mace}.Encode)
	expectDenial(t, g.attacker, 2, proto.ErrorCodeInvalidHandle)
	sendIntent(t, g.right, 112, 7, proto.Accept{}.Encode)
	expectDenial(t, g.victim, 3, proto.ErrorCodeActionDenied)
	if g.attacker.count(213) != 1 || g.victim.count(213) != 1 {
		t.Fatal("duplicate completion")
	}
	for id, want := range map[int64]int32{g.a: 1000, g.b: 0} {
		stored, err := g.st.LoadPlayerBootstrapRecovery(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		var sum int32
		for _, it := range stored.Items {
			if it.ProtoID == 2 {
				sum += it.Qty
			}
		}
		if sum != want {
			t.Fatal(id, sum, want)
		}
	}
}

func TestCancelTradeWebSocketPG(t *testing.T) {
	g := newPairGame(t)
	offer := proto.Offer{Target: g.target}
	sendIntent(t, g.left, 110, 1, offer.Encode)
	tradeFrame(t, g.victim, 1)
	sendIntent(t, g.right, 113, 1, proto.Cancel{}.Encode)
	tradeResult(t, g.attacker, 1, 0)
	tradeResult(t, g.victim, 1, 0)
	sendIntent(t, g.left, 110, 2, offer.Encode)
	tradeFrame(t, g.victim, 2)
	if err := g.right.CloseNow(); err != nil {
		t.Fatal(err)
	}
	tradeResult(t, g.attacker, 2, 0)
}
