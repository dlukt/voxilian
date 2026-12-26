package gateway

import (
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

func spawnHandle(t *testing.T, r *wsRecorder, id uint16) uint32 {
	t.Helper()
	for _, frame := range r.of(204) {
		_, d, _ := proto.DecodeFrame(frame.raw)
		c, err := proto.DecodeEntityCreate(d)
		if err != nil {
			t.Fatal(err)
		}
		if c.Entity.Proto == id && c.Entity.Kind == sim.KindGroundItem {
			return c.Entity.Entity
		}
	}
	t.Fatalf("no ground item %d", id)
	return 0
}

func lastEntries(t *testing.T, r *wsRecorder) []proto.InventoryEntry {
	t.Helper()
	frames := r.of(211)
	_, d, _ := proto.DecodeFrame(frames[len(frames)-1].raw)
	delta, err := proto.DecodeInventoryDelta(d)
	if err != nil {
		t.Fatal(err)
	}
	return delta.Items
}

func lastItems(t *testing.T, r *wsRecorder) map[uint16]proto.InventoryEntry {
	t.Helper()
	m := map[uint16]proto.InventoryEntry{}
	for _, it := range lastEntries(t, r) {
		m[it.Proto] = it
	}
	return m
}

func TestItemActionsWebSocketPG(t *testing.T) {
	g := newPairGame(t)
	start := lastItems(t, g.attacker)
	bag, coins, mace := start[30000].Item, start[2].Item, start[1].Item
	give := proto.Give{Target: g.target, Item: coins, Qty: 7}
	sendIntent(t, g.left, 109, 1, give.Encode)
	expectDenial(t, g.attacker, 1, proto.ErrorCodeActionDenied)
	sendIntent(t, g.right, 117, 1, proto.Say{Channel: sim.ChatSpeech, Text: "/gifts on"}.Encode)
	eventually(t, "consent", func() bool { return g.victim.count(209) == 1 })
	sendIntent(t, g.left, 109, 2, give.Encode)
	eventually(t, "both coin deltas", func() bool { return g.attacker.count(211) == 2 && g.victim.count(211) == 2 })
	if lastItems(t, g.attacker)[2].Qty != 493 || lastItems(t, g.victim)[2].Qty != 7 || g.attacker.count(209) != 0 {
		t.Fatal("split or leaked consent")
	}
	sendIntent(t, g.right, 117, 2, proto.Say{Channel: sim.ChatSpeech, Text: "/gifts off"}.Encode)
	eventually(t, "withdraw consent", func() bool { return g.victim.count(209) == 2 })
	sendIntent(t, g.left, 109, 3, give.Encode)
	expectDenial(t, g.attacker, 2, proto.ErrorCodeActionDenied)
	sendIntent(t, g.left, 105, 4, proto.Use{Kind: proto.UseKindItem, ID: mace}.Encode)
	eventually(t, "unequip", func() bool { return g.attacker.count(211) == 3 })
	if it := lastItems(t, g.attacker)[1]; it.Slot != "pack" {
		t.Fatal(it)
	}
	sendIntent(t, g.left, 108, 5, proto.Put{Item: mace, Container: bag}.Encode)
	eventually(t, "put", func() bool { return g.attacker.count(211) == 4 })
	if it := lastItems(t, g.attacker)[1]; it.Container != bag || it.Location != proto.InventoryLocationContainer {
		t.Fatal(it)
	}
	sendIntent(t, g.left, 106, 6, proto.Get{Entity: bag, Item: mace}.Encode)
	eventually(t, "unpack", func() bool { return g.attacker.count(211) == 5 })
	if it := lastItems(t, g.attacker)[1]; it.Container != 0 || it.Slot != "pack" {
		t.Fatal(it)
	}
	sendIntent(t, g.left, 107, 7, proto.Drop{Item: mace}.Encode)
	eventually(t, "drop", func() bool {
		return g.attacker.count(211) == 6 && g.victim.count(204) == 3 && g.attacker.count(206) == 1
	})
	sendIntent(t, g.left, 107, 8, proto.Drop{Item: mace}.Encode)
	expectDenial(t, g.attacker, 3, proto.ErrorCodeInvalidHandle)
	loot := spawnHandle(t, g.victim, 1)
	sendIntent(t, g.right, 107, 3, proto.Drop{Item: loot}.Encode)
	expectDenial(t, g.victim, 1, proto.ErrorCodeInvalidHandle)
	sendIntent(t, g.right, 106, 4, proto.Get{Entity: loot, Item: loot}.Encode)
	eventually(t, "acquired", func() bool { return g.victim.count(211) == 3 && g.victim.count(206) == 1 })
	for _, it := range lastEntries(t, g.victim) {
		if it.Proto == 1 && it.Item != loot && it.Slot == "pack" {
			return
		}
	}
	t.Fatal("missing pack item", lastEntries(t, g.victim))
}
