package gateway

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

const testMarketYAML = `
mobs:
  - {id: 30001, key: test_bank, version: 1, level: 1, difficulty: 1, role: banker, bank: mainland, vault: mainland, spawns: [{x: 2, count: 1, respawn: 10}]}
  - {id: 30002, key: test_other, version: 1, level: 1, difficulty: 1, role: banker, bank: island, vault: island, spawns: [{x: 2, z: 1, count: 1, respawn: 10}]}
  - {id: 30003, key: test_branch, version: 1, level: 1, difficulty: 1, role: banker, bank: mainland, vault: mainland, spawns: [{x: 2, z: -1, count: 1, respawn: 10}]}
  - {id: 30004, key: test_shop, version: 1, level: 1, difficulty: 1, role: vendor, listings: [{id: 7, item: 3, price: 25, qty: 3}], spawns: [{x: 3, count: 1, respawn: 10}]}
`

func entityHandle(t *testing.T, r *wsRecorder, id uint16) uint32 {
	t.Helper()
	for _, frame := range r.of(204) {
		_, d, _ := proto.DecodeFrame(frame.raw)
		c, err := proto.DecodeEntityCreate(d)
		if err != nil {
			t.Fatal(err)
		}
		if c.Entity.Proto == id {
			return c.Entity.Entity
		}
	}
	t.Fatalf("no entity with prototype %d", id)
	return 0
}

func (g pairGame) serviceReply(t *testing.T, r *wsRecorder, n int, want string) {
	t.Helper()
	eventually(t, "service reply", func() bool { return r.count(209) >= n })
	_, d, _ := proto.DecodeFrame(r.of(209)[n-1].raw)
	msg, err := proto.DecodeSaid(d)
	sid := g.sid
	if r == g.attacker {
		sid = g.leftSID
	}
	own, snapshotErr := g.presence.Snapshot(sid)
	if snapshotErr != nil {
		t.Fatal(snapshotErr)
	}
	if err != nil || msg.Channel != 0 || msg.From != uint32(own.OwnNetID) || msg.Text != want {
		t.Fatal(msg, err, want)
	}
}

func TestBankWebSocketPG(t *testing.T) {
	g := newPairGameWithMarket(t, true)
	bank, island, branch := entityHandle(t, g.attacker, 30001), entityHandle(t, g.attacker, 30002), entityHandle(t, g.attacker, 30003)
	var seq uint32
	send := func(ch uint8, text string) {
		seq++
		sendIntent(t, g.left, 117, seq, proto.Say{Channel: ch, Text: text}.Encode)
	}
	coin := lastItems(t, g.attacker)[2]
	send(0, fmt.Sprintf("/bank %d deposit 500", bank))
	g.serviceReply(t, g.attacker, 1, "Balance 500")
	if g.attacker.count(206) != 1 || lastItems(t, g.attacker)[2].Item != 0 {
		t.Fatal("spent coins retained")
	}
	send(0, fmt.Sprintf("/bank %d balance", island))
	g.serviceReply(t, g.attacker, 2, "Balance 0")
	send(0, fmt.Sprintf("/bank %d withdraw 301", branch))
	g.serviceReply(t, g.attacker, 3, "Balance 199")
	if next := lastItems(t, g.attacker)[2]; next.Qty != 301 || next.Item == coin.Item {
		t.Fatal(next)
	}
	send(0, fmt.Sprintf("/bank %d withdraw 200", bank))
	expectDenial(t, g.attacker, 1, proto.ErrorCodeActionDenied)
	send(0, fmt.Sprintf("/bank %d balance", coin.Item))
	expectDenial(t, g.attacker, 2, proto.ErrorCodeInvalidHandle)
	send(0, fmt.Sprintf("/bank %d balance", g.target))
	expectDenial(t, g.attacker, 3, proto.ErrorCodeActionDenied)
	for i, ch := range []uint8{sim.ChatSpeech, sim.ChatYell, sim.ChatEmote} {
		send(ch, " /BANK 1 deposit 9")
		expectDenial(t, g.attacker, 4+i, proto.ErrorCodeProtocol)
	}
	seq++
	sendIntent(t, g.left, 118, seq, proto.SayGroup{Text: "/vault 1 list"}.Encode)
	expectDenial(t, g.attacker, 7, proto.ErrorCodeProtocol)
	send(0, fmt.Sprintf("/bank %d balance", bank))
	g.serviceReply(t, g.attacker, 4, "Balance 199")
	if g.victim.count(209) != 0 || g.victim.count(211) != 1 {
		t.Fatal("private command leaked")
	}
	sendIntent(t, g.right, 117, 1, proto.Say{Channel: 0, Text: fmt.Sprintf("/bank %d balance", entityHandle(t, g.victim, 30001))}.Encode)
	g.serviceReply(t, g.victim, 1, "Balance 0")
	if g.attacker.count(209) != 4 {
		t.Fatal("unexpected response")
	}
	send(sim.ChatSpeech, "hello")
	eventually(t, "ordinary chat after private commands", func() bool { return g.victim.count(209) == 2 })
	_, d, _ := proto.DecodeFrame(g.victim.of(209)[1].raw)
	if m, err := proto.DecodeSaid(d); err != nil || m.Text != "hello" || m.Channel != sim.ChatSpeech {
		t.Fatal(m, err)
	}
}

func TestServiceGrammar(t *testing.T) {
	for _, s := range []string{"", "/bank", "/bank 0 balance", "/bank 1 Balance", "/bank 01 balance", "/bank 4294967296 balance", "/bank +1 balance", "/bank 1 balance ", "/bank 1  withdraw 1", "/bank 1 withdraw 0", "/bank 1 deposit -5", "/bank 1 deposit 01", "/bank 1 deposit 65536", "/bank 1 balance 3", "/bank 1\tbalance", "/bank 1 balance\n", "/other 1 balance", strings.Repeat("x", 513)} {
		if _, ok := parseService(s); ok {
			t.Errorf("accepted %q", s)
		}
	}
	if cmd, ok := parseService("/bank 4294967295 withdraw 65535"); !ok || cmd.npc != ^uint32(0) || cmd.qty != 65535 || cmd.kind != sim.BankWithdraw {
		t.Fatal(cmd, ok)
	}
}
func TestInspectEquipmentWebSocketPG(t *testing.T) {
	g := newPairGameWithEquipment(t, false, func(c *store.NewCharacter) {
		c.Items[0].Enchants = []byte(`{"hit":9,"damage":2,"curse":{"power":1,"until":4000000000},"artifice":{"kind":"force","power":3,"until":4000000000},"private":88888888888}`)
	})
	command := fmt.Sprintf("/inspect %d", lastItems(t, g.attacker)[1].Item)
	sendIntent(t, g.left, 117, 1, proto.Say{Channel: 0, Text: command}.Encode)
	g.serviceReply(t, g.attacker, 1, "Durability 150/200, damage +1.")
	for i, ch := range []uint8{sim.ChatSpeech, sim.ChatYell, sim.ChatEmote} {
		sendIntent(t, g.left, 117, uint32(i+2), proto.Say{Channel: ch, Text: command}.Encode)
		expectDenial(t, g.attacker, i+1, proto.ErrorCodeProtocol)
	}
	sendIntent(t, g.left, 117, 5, proto.Say{Channel: 0, Text: fmt.Sprintf("/inspect %d", g.target)}.Encode)
	expectDenial(t, g.attacker, 4, proto.ErrorCodeInvalidHandle)
	if g.victim.count(209) != 0 {
		t.Fatal("inspection reached another player")
	}
}
