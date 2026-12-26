package store

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/store/gen"
)

func TestConsumptionCASAndRetirement(t *testing.T) {
	ctx := t.Context()
	pool, q := openQueries(t)
	st := newTestStore(t, pool)
	owner, after := snapFixture(t, pool, q, "consume", "Consumer", 0)
	other, _ := snapFixture(t, pool, q, "someone", "Vendor", 0)
	if err := st.UpsertCatalogBatch(ctx, CatalogBatch{Items: []ItemProtoRecord{{ID: 101, Version: 1}}}, false); err != nil {
		t.Fatal(err)
	}
	add := func(id int64) ItemDebit {
		item, _, err := createItemWithLocation(ctx, pool, gen.InsertItemInstanceParams{Proto: 101, Qty: 2, Enchants: []byte("{}")}, NewItemLocation{Kind: 0, CharacterID: int8(id), Slot: pgText("pack")})
		if err != nil {
			t.Fatal(err)
		}
		return ItemDebit{ID: item.ID, ProtoID: 101, Before: 2, Amount: 1}
	}
	a, b, c := add(owner), add(owner), add(other)
	for _, bad := range []ItemDebit{c, {ID: b.ID, ProtoID: 101, Before: 1, Amount: 1}, {ID: b.ID, ProtoID: 102, Before: 2, Amount: 1}, {ID: b.ID, ProtoID: 101, Before: 2, Amount: 1, ExpectedRevision: 1}} {
		if err := st.CommitConsumption(ctx, after, []ItemDebit{a, bad}); !errors.Is(err, ErrStaleRevision) {
			t.Fatalf("bad debit %+v: %v", bad, err)
		}
		snap, err := st.LoadPlayerBootstrapRecovery(ctx, owner)
		if err != nil || snap.ExpectedRevision != 0 || len(snap.Items) != 2 || snap.Items[0].Qty != 2 {
			t.Fatalf("partial commit: %+v %v", snap, err)
		}
	}
	for _, bad := range [][]ItemDebit{nil, {a, a}, {b, a}, {{ID: a.ID, ProtoID: 101, Before: 2, Amount: 3}}} {
		if err := st.CommitConsumption(ctx, after, bad); err == nil {
			t.Fatalf("accepted malformed debits %+v", bad)
		}
	}
	race := make(chan error, 2)
	for range 2 {
		go func() { race <- st.CommitConsumption(ctx, after, []ItemDebit{a}) }()
	}
	first, second := <-race, <-race
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ErrStaleRevision) {
		t.Fatalf("race = %v, %v", first, second)
	}
	got, err := st.LoadPlayerBootstrapRecovery(ctx, owner)
	if err != nil || got.ExpectedRevision != 1 || got.Items[0].Qty != 1 || got.Items[0].Revision != 1 || got.Flags != 7 || len(got.Skills) != 2 {
		t.Fatalf("recovery: %+v %v", got, err)
	}
	after.ExpectedRevision = 1
	a.ExpectedRevision = 1
	a.Before = 1
	if err := st.CommitConsumption(ctx, after, []ItemDebit{a, b}); err != nil {
		t.Fatal(err)
	}
	got, err = st.LoadPlayerBootstrapRecovery(ctx, owner)
	if err != nil || got.ExpectedRevision != 2 || len(got.Items) != 1 || got.Items[0].ID != b.ID || got.Items[0].Qty != 1 {
		t.Fatalf("retirement: %+v %v", got, err)
	}
	var count, total int
	if err := pool.QueryRow(ctx, "SELECT count(*),sum(qty) FROM ledger WHERE actor_character_id=$1 AND kind=1", owner).Scan(&count, &total); err != nil || count != 3 || total != -3 {
		t.Fatalf("audit count=%d, total=%d: %v", count, total, err)
	}

	// Even a writer with the last known revision cannot resurrect a
	// fully spent stack, or turn it into the parent of a live item.
	if _, err := st.SaveItemSnapshot(ctx, groundSnap(a.ID, 2)); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("resurrected retired item: %v", err)
	}
	child := groundSnap(b.ID, 1)
	child.Location = ItemLocationSnapshot{Kind: 4, Slot: new("pocket"), ContainerItemID: &a.ID}
	if _, err := st.SaveItemSnapshot(ctx, child); err == nil {
		t.Fatal("retired parent accepted")
	}
	held := add(owner)
	child.Location.ContainerItemID = &held.ID
	if _, err := st.SaveItemSnapshot(ctx, child); err != nil {
		t.Fatal(err)
	}
	held.Amount = 2
	after.ExpectedRevision = 2
	if err := st.CommitConsumption(ctx, after, []ItemDebit{held}); err == nil {
		t.Fatal("occupied stack retired")
	}
	got, err = st.LoadPlayerBootstrapRecovery(ctx, owner)
	if err != nil || got.ExpectedRevision != 2 || len(got.Items) != 1 || got.Items[0].ID != held.ID || got.Items[0].Qty != 2 {
		t.Fatalf("occupied stack rollback: %+v %v", got, err)
	}
}
