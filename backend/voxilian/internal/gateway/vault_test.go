package gateway

import (
	"fmt"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
)

func TestVaultWebSocketPG(t *testing.T) {
	g := newPairGameWithMarket(t, true)
	ctx := t.Context()
	left, other := g.attacker, g.victim
	bank, branch, island := entityHandle(t, left, 30001), entityHandle(t, left, 30003), entityHandle(t, left, 30002)
	before := lastItems(t, left)
	bag, herb := before[30000].Item, before[4].Item
	seq := uint32(1)
	sendIntent(t, g.left, 108, seq, proto.Put{Item: herb, Container: bag}.Encode)
	eventually(t, "put", func() bool { return left.count(211) == 2 })
	send := func(npc uint32, args string) {
		seq++
		sendIntent(t, g.left, 117, seq, proto.Say{Channel: 0, Text: fmt.Sprintf("/vault %d %s", npc, args)}.Encode)
	}
	retrieve := func(h uint32) string { return fmt.Sprintf("retrieve %d", h) }
	send(bank, fmt.Sprintf("store %d", bag))
	g.serviceReply(t, left, 1, "Vault items 2")
	vault := lastEntries(t, left)
	if len(vault) != 2 || vault[0].Proto != 30000 || vault[1].Proto != 4 || vault[1].Container != vault[0].Item || vault[0].Container != 0 || vault[0].Location != 3 || vault[1].Location != 3 || vault[0].Item == bag || vault[1].Item == herb {
		t.Fatal(vault)
	}
	for _, h := range []uint32{bag, herb, vault[0].Item, vault[1].Item} {
		if _, ok := g.presence.ResolveInventory(g.leftSID, NetEntityID(h)); ok {
			t.Fatal("inventory access", h)
		}
	}
	if left.count(206) != 2 || other.count(211) != 1 || other.count(209) != 0 || other.count(206) != 0 {
		t.Fatal("unexpected fanout")
	}
	seq++
	sendIntent(t, g.left, 107, seq, proto.Drop{Item: vault[0].Item}.Encode)
	expectDenial(t, left, 1, proto.ErrorCodeInvalidHandle)
	send(bank, retrieve(vault[1].Item))
	expectDenial(t, left, 2, proto.ErrorCodeInvalidHandle)
	send(island, retrieve(vault[0].Item))
	expectDenial(t, left, 3, proto.ErrorCodeActionDenied)
	send(branch, "list")
	g.serviceReply(t, left, 2, "Vault items 2")
	fresh := lastEntries(t, left)
	if len(fresh) != 2 || fresh[0].Item == vault[0].Item || left.count(206) != 4 {
		t.Fatal(fresh, left.count(206))
	}
	for i, want := range []uint32{vault[1].Item, vault[0].Item} {
		_, d, _ := proto.DecodeFrame(left.of(206)[2+i].raw)
		m, err := proto.DecodeEntityRemove(d)
		if err != nil || m.Entity != want {
			t.Fatal(m, err, want)
		}
	}
	send(bank, retrieve(vault[0].Item))
	expectDenial(t, left, 4, proto.ErrorCodeInvalidHandle)
	send(bank, retrieve(fresh[0].Item))
	g.serviceReply(t, left, 3, "Vault items 0")
	after := lastItems(t, left)
	if after[30000].Item == bag || after[30000].Slot != "pack" || after[4].Item == herb || after[4].Container != after[30000].Item || after[2].Qty != 498 || left.count(206) != 6 {
		t.Fatal(after, left.count(206))
	}
	send(bank, retrieve(fresh[0].Item))
	expectDenial(t, left, 5, proto.ErrorCodeInvalidHandle)
	send(island, "list")
	g.serviceReply(t, left, 4, "Vault items 0")
	if s, err := g.st.LoadPlayerBootstrapRecovery(ctx, g.a); err != nil || len(s.Contents) != 1 || s.Contents[0].Item.ProtoID != 4 {
		t.Fatal(s, err)
	}
	if other.count(209) != 0 || other.count(211) != 1 || other.count(206) != 0 {
		t.Fatal("vault data leaked")
	}
}

func TestVaultHandlesExpireWithPresence(t *testing.T) {
	r, err := NewPresenceRegistry(RateLimitPolicy{MovePerSec: 10, IntentPerSec: 30})
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.Activate(1, 33, 2, world.CellCoord{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	v := sim.VaultView{Owner: 33, Region: "island", Revisions: map[int64]int64{}}
	for n := range int64(sim.VaultLimit) {
		v.Roots = append(v.Roots, sim.PlayerInventoryItemState{ID: 100 + n, ProtoID: 3, Slot: "vault", Qty: 1, Enchants: []byte("{}")})
		v.Revisions[n+100] = n
	}
	old, entries, err := r.projectVault(s, v)
	if err != nil || len(old) != 0 || len(entries) != sim.VaultLimit {
		t.Fatal(err, len(entries))
	}
	last := NetEntityID(entries[len(entries)-1].Item)
	claim, ok := r.resolveVault(1, last)
	if !ok || claim.Entries[0].Revision != 127 {
		t.Fatal(claim)
	}
	claim.Entries[0].Revision = 9999
	if pristine, _ := r.resolveVault(1, last); pristine.Entries[0].Revision != 127 {
		t.Fatal(pristine)
	}
	if _, err = r.Deactivate(1); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Activate(1, 33, 3, world.CellCoord{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, ok = r.resolveVault(1, last); ok {
		t.Fatal("old epoch")
	}
	if _, _, err = r.projectVault(s, v); err == nil {
		t.Fatal("late result")
	}
	for _, bad := range []string{"/vault 1 store 0", "/vault 1 retrieve 0001", "/vault 1 retrieve 4294967296", "/vault 1 store", "/vault 1 list 2", "/vault 1 balances"} {
		if _, ok := parseService(bad); ok {
			t.Fatal(bad)
		}
	}
}
