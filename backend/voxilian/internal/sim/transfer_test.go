package sim

import (
	"errors"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestInventoryClaimRollbackAndCommit(t *testing.T) {
	e, id, second := inventoryFixture(t)
	o := GroundObject{ID: 40, Kind: KindGroundItem, Position: world.Vec3{X: 32}, Item: gearItem(40, ""), Revision: 6}
	if err := e.InstallGround([]GroundObject{o}); err != nil {
		t.Fatal(err)
	}
	var updates []PlayerView
	e.refresh = func(v PlayerView) { updates = append(updates, v) }
	r := ItemAction{Kind: PickupItem, Actor: id, Ground: 3}
	first, err := e.BeginItemAction(r)
	if err != nil || first.ID == 0 {
		t.Fatal(first, err)
	}
	if _, err = e.PlayerView(id); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if err = e.RemoveEntity(id); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if _, err = e.SubmitMove(id, MoveIntent{InputSeq: 1}); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	r.Actor = second
	if _, err = e.BeginItemAction(r); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: first.ID}, ChangeAborted); err != nil {
		t.Fatal(err)
	}
	won, err := e.BeginItemAction(r)
	if err != nil || won.ID == first.ID {
		t.Fatal(won, err)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: first.ID}, ChangeCommitted); !errors.Is(err, ErrStaleChange) {
		t.Fatal(err)
	}
	if len(updates) != 0 {
		t.Fatal("published speculative state")
	}
	won.Players[0].Durable.Items[0].Qty = 600
	if err = e.FinishTransfer(TransferReceipt{ID: won.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.GroundObject(3); ok || len(updates) != 1 || updates[0].direct(40).Qty != 1 {
		t.Fatal(updates)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: won.ID}, ChangeCommitted); !errors.Is(err, ErrStaleChange) {
		t.Fatal(err)
	}
	if _, err = e.BeginItemAction(r); err == nil {
		t.Fatal("retired handle")
	}
	drop, err := e.BeginItemAction(ItemAction{Kind: DropItem, Actor: second, Item: 40})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: drop.ID, GroundRevision: 8}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	g, ok := e.GroundObject(4)
	if !ok || g.Revision != 8 || g.Position.X != 33 || g.Item.ID != 40 {
		t.Fatal(g)
	}
}
func TestInventoryCrossCellTransferAndFence(t *testing.T) {
	e, id, other := inventoryFixture(t)
	_ = e.SetGifts(other, true)
	req := ItemAction{Kind: GiveItem, Actor: id, Target: other, Item: 99, Qty: 7}
	transfer, err := e.BeginItemAction(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SetGifts(other, false); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if err = e.SetPosition(id, world.Vec3{X: 31.2}); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: transfer.ID, Created: []int64{404}}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	a, _ := e.PlayerView(id)
	b, _ := e.PlayerView(other)
	if a.direct(99).Qty != 43 || b.direct(404).Qty != 7 {
		t.Fatal(a, b)
	}
	for _, pid := range []EntityID{id, other} {
		p, _ := e.registry.lookup(pid)
		if !p.recentOps.contains(transfer.ID) {
			t.Fatal("missing participant dedupe")
		}
	}
	transfer, err = e.BeginItemAction(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: transfer.ID}, ChangeCommitted); !errors.Is(err, ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	for _, pid := range []EntityID{id, other} {
		if _, err = e.PlayerView(pid); !errors.Is(err, ErrPlayerRecoveryRequired) {
			t.Fatal(pid, err)
		}
	}
}
