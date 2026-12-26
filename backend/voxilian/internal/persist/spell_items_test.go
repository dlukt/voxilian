package persist

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestMagicMovementRegistrationsPG(t *testing.T) {
	pool, q := openPG(t)
	ctx := t.Context()
	st, err := store.New(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	cid := pgAccountChar(t, q, "alchemy", "Flask")
	bag, spent := pgBootstrapState(t, ctx, pool, cid)
	e := mustSimEngine(t)
	saver := mustSaverForPersist(t)
	service, err := NewPlayers(st, e, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := service.LoadPlayerBootstrap(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.PlayerView(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	pack := sim.ItemPlace{Owner: sim.CharacterID(cid), Slot: "pack"}
	ingredient := v.Durable.Items[1]
	newItem := sim.PlayerInventoryItemState{ProtoID: 1002, Slot: "pack", Qty: 2, Hits: 25, Enchants: []byte(`{"hit":2}`)}
	v.Durable.Items = v.Durable.Items[:1]
	v.Status.Vitals.Mana = 17
	tr := sim.Transfer{ID: 99, Players: []sim.PlayerView{v}, Moves: []sim.ItemMove{
		{Kind: sim.ExpendItem, Item: ingredient, Qty: 500, From: pack},
		{Kind: sim.ConjureItem, Item: newItem, Qty: 2, To: pack},
	}}
	receipt, err := service.writeTransfer(ctx, tr)
	if err != nil || len(receipt.Created) != 1 {
		t.Fatal(receipt, err)
	}
	if err = service.adoptTransfer(tr, receipt); err != nil {
		t.Fatal(err)
	}
	newItem.ID = receipt.Created[0]
	if _, err = saver.Inspect(deathItemKey(spent)); !errors.Is(err, sim.ErrAggregateNotTracked) {
		t.Fatal("retained spent key", err)
	}
	if known := inspectKnown(t, saver, sim.AggregateItem, newItem.ID); known.KnownRevision != 0 || saver.TrackedCount() != 4 {
		t.Fatal(known, saver.TrackedCount())
	}
	newItem.Hits = 17
	newItem.Enchants = []byte(`{"hit":3}`)
	v.Durable.Items = append(v.Durable.Items, newItem)
	tr = sim.Transfer{ID: 100, Players: []sim.PlayerView{v}, Moves: []sim.ItemMove{{Kind: sim.ModifyItem, Item: newItem, Qty: 2, From: pack, To: pack}}}
	receipt, err = service.writeTransfer(ctx, tr)
	if err != nil || len(receipt.Created) != 0 {
		t.Fatal(receipt, err)
	}
	if err = service.adoptTransfer(tr, receipt); err != nil {
		t.Fatal(err)
	}
	tr.ID++
	tr.Moves = []sim.ItemMove{{Kind: sim.ExpendItem, Item: newItem, Qty: 1, From: pack}}
	tr.Players[0].Durable.Items[1].Qty = 1
	receipt, err = service.writeTransfer(ctx, tr)
	if err != nil || len(receipt.Created) != 0 {
		t.Fatal(receipt, err)
	}
	if err = service.adoptTransfer(tr, receipt); err != nil {
		t.Fatal(err)
	}
	if known := inspectKnown(t, saver, sim.AggregateItem, newItem.ID); known.KnownRevision != 2 {
		t.Fatal(known)
	}
	if err = e.RemoveEntity(a.ID); err != nil {
		t.Fatal(err)
	}
	if err = service.Release(ctx, cid); err != nil || saver.TrackedCount() != 0 {
		t.Fatal(err, saver.TrackedCount())
	}
	reload, err := service.LoadPlayerBootstrap(ctx, cid)
	if err != nil || len(reload.Durable.Items) != 2 || len(reload.Contents) != 1 || reload.Durable.Items[0].ID != bag || reload.Vitals.Mana != 17 {
		t.Fatal(reload, err)
	}
	if got := reload.Durable.Items[1]; got.ID != newItem.ID || got.Qty != 1 || got.Hits != 17 || string(got.Enchants) != `{"hit": 3}` {
		t.Fatal(got)
	}
}

func TestAdoptRejectsPartialRegistration(t *testing.T) {
	saver := mustSaverForPersist(t)
	key := deathCharacterKey(1)
	if err := saver.Track(key, 0); err != nil {
		t.Fatal(err)
	}
	p := Players{saver: saver, roots: map[int64][]sim.AggregateKey{1: {key}}}
	v := sim.PlayerView{}
	v.Entity.CharacterID = 1
	move := sim.ItemMove{Kind: sim.GiveItem, Item: sim.PlayerInventoryItemState{ID: 40, Qty: 10}, Qty: 5, To: sim.ItemPlace{Owner: 1, Slot: "pack"}}
	tr := sim.Transfer{ID: 7, Players: []sim.PlayerView{v}, Moves: []sim.ItemMove{move, move}}
	for _, r := range []sim.TransferReceipt{{ID: 7, Created: []int64{8, 8}}, {ID: 8, Created: []int64{8, 9}}, {ID: 7, Created: []int64{8, -1}}} {
		if err := p.adoptTransfer(tr, r); err == nil || saver.TrackedCount() != 1 || len(p.roots[1]) != 1 {
			t.Fatal(r, err, saver.TrackedCount(), p.roots)
		}
	}
}
