package gateway

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestApplyWandWebSocketPG(t *testing.T) {
	g := newPairGameWithEquipment(t, false, func(c *store.NewCharacter) {
		c.Karma = 40
		var v sim.PlayerVitals
		if err := json.Unmarshal(c.Vitals, &v); err != nil {
			t.Fatal(err)
		}
		v.HP = 10
		c.Vitals, _ = json.Marshal(v)
		c.Items = append(c.Items, store.NewCharacterItem{ProtoID: 4209, Qty: 1, Slot: "pack", Hits: 1}, store.NewCharacterItem{ProtoID: 4210, Qty: 1, Slot: "pack", Hits: 2}, store.NewCharacterItem{ProtoID: 4207, Qty: 1, Slot: "pack", Hits: 1}, store.NewCharacterItem{ProtoID: 4013, Qty: 1, Slot: "pack"})
	})
	start := lastItems(t, g.attacker)
	inspect := fmt.Sprintf("/apply %d %d", start[4209].Item, start[1].Item)
	hit := fmt.Sprintf("/apply %d %d", start[4210].Item, g.target)
	var seq uint32
	apply := func(ch uint8, text string) {
		seq++
		sendIntent(t, g.left, 117, seq, proto.Say{Channel: ch, Text: text}.Encode)
	}
	for i, channel := range []uint8{sim.ChatSpeech, sim.ChatYell, sim.ChatEmote} {
		apply(channel, inspect)
		expectDenial(t, g.attacker, i+1, proto.ErrorCodeProtocol)
	}
	apply(0, fmt.Sprintf("/apply %d 4294967295", start[4209].Item))
	expectDenial(t, g.attacker, 4, proto.ErrorCodeInvalidHandle)
	apply(0, inspect)
	g.serviceReply(t, g.attacker, 1, "Durability 150/200.")
	apply(0, inspect)
	expectDenial(t, g.attacker, 5, proto.ErrorCodeInvalidHandle)
	if g.victim.count(209) != 0 {
		t.Fatal("private command leaked")
	}
	g.advance()
	g.advance()
	apply(0, hit)
	eventually(t, "charged attack", func() bool { return g.attacker.count(211) >= 3 && lastItems(t, g.attacker)[4210].Hits == 1 })
	snap, err := g.presence.Snapshot(g.sid)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := g.eng.EnqueuePlayerView(t.Context(), snap.EntityID)
	if err != nil || peer.Status.Vitals.HP >= 20 {
		t.Fatal(peer.Status, err)
	}
	for _, id := range []uint16{4207, 4013} {
		g.advance()
		g.advance()
		seq++
		sendIntent(t, g.left, 105, seq, proto.Use{Kind: proto.UseKindItem, ID: start[id].Item}.Encode)
		if id == 4207 {
			eventually(t, "spent healing wand", func() bool { return g.attacker.count(211) >= 4 && lastItems(t, g.attacker)[id].Hits == 0 })
		} else {
			eventually(t, "consumed potion", func() bool { _, ok := g.presence.ResolveInventory(g.leftSID, NetEntityID(start[id].Item)); return !ok })
		}
	}
	self, err := g.presence.Snapshot(g.leftSID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := g.eng.EnqueuePlayerView(t.Context(), self.EntityID)
	if err != nil || p.Status.Vitals.HP <= 10 || p.Status.Vitals.Mana != 20 || p.Status.Vitals.Stomach != 11 {
		t.Fatal(p.Status, err)
	}
}

func TestWandCommandsStrict(t *testing.T) {
	for _, bad := range []string{"0 1", "1 0", "1 2 3", "1 02", "01 2", "1  2", " 1 2", "1 -1", "2 4294967296", "4294967296 1", "1 2\n"} {
		if _, _, ok := wandHandles(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	if a, b, ok := wandHandles("4294967295 1"); !ok || a != ^uint32(0) || b != 1 {
		t.Fatal(a, b, ok)
	}
	if !reservedService(" /APPLY 1 2") {
		t.Fatal("public leakage")
	}
}
