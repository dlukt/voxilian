package store

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
)

func TestItemSpellProductLedgerRollback(t *testing.T) {
	f := newDeathFixture(t)
	ctx := t.Context()
	a := f.deathCharSnapshot(0)
	pack, hand := Place{Owner: a.ID, Slot: "pack"}, Place{Owner: a.ID, Slot: "hand"}
	expend := ItemMovement{Kind: LedgerExpend, ID: f.itemB, ProtoID: 910, Before: 1, Qty: 1, From: pack}
	issue := ItemMovement{Kind: LedgerConjure, ProtoID: 910, Qty: 10, To: pack, Hits: 73, Enchants: []byte(`{"hit":15}`)}
	change := ItemMovement{Kind: LedgerModify, ID: f.itemA, ProtoID: 910, Before: 1, Qty: 1, From: hand, To: hand, Hits: 55, Enchants: []byte(`{"hit":10}`)}
	commit := func(moves ...ItemMovement) (TransferResult, error) {
		return f.st.CommitTransfer(ctx, TransferRequest{Characters: []CharacterSnapshot{a}, Moves: moves})
	}
	bad := []ItemMovement{issue, issue, issue, issue, issue, change, change, expend}
	bad[0].Qty = 65536
	bad[1].Enchants = []byte("[]")
	bad[2].Enchants = []byte("null")
	bad[3].Hits = -1
	bad[4].To = hand
	bad[5].To = pack
	bad[6].Before = 2
	bad[7].Qty = 2
	for _, m := range bad {
		if _, err := commit(m); !errors.Is(err, ErrInvalidTransfer) {
			t.Fatal(m, err)
		}
	}
	if _, err := commit(issue, issue); !errors.Is(err, ErrInvalidTransfer) {
		t.Fatal(err)
	}
	stale := expend
	stale.ExpectedRevision = 1
	if _, err := commit(issue, stale); !errors.Is(err, ErrStaleRevision) {
		t.Fatal(err)
	}
	stale = expend
	stale.From = hand
	if _, err := commit(issue, stale); !errors.Is(err, ErrStaleRevision) {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, "ALTER TABLE ledger ADD CONSTRAINT block_product CHECK(kind<>20)"); err != nil {
		t.Fatal(err)
	}
	if _, err := commit(expend, issue); err == nil {
		t.Fatal("ledger not required")
	}
	if readLoc(t, f.q, f.itemB).CharacterID.Int64 != a.ID || readItem(t, f.q, f.itemB).Qty != 1 || readRoot(t, f.q, a.ID).Revision != 0 || deathCount(t, f, "SELECT COUNT(*) FROM item_instances") != 2 || deathCount(t, f, "SELECT COUNT(*) FROM ledger") != 0 {
		t.Fatal("partial result")
	}
	if _, err := f.pool.Exec(ctx, "ALTER TABLE ledger DROP CONSTRAINT block_product"); err != nil {
		t.Fatal(err)
	}
	result, err := commit(expend, issue)
	if err != nil || len(result.Created) != 1 {
		t.Fatal(result, err)
	}
	product := result.Created[0]
	if _, err := f.q.GetItemLocationByItemID(ctx, f.itemB); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	if x := readItem(t, f.q, product); x.Qty != 10 || x.Revision != 0 || x.Hits != 73 || string(x.Enchants) != `{"hit": 15}` || readLoc(t, f.q, product).Slot.String != "pack" {
		t.Fatal(x)
	}
	a.ExpectedRevision++
	spend := ItemMovement{Kind: LedgerExpend, ID: product, Before: 10, Qty: 4, ProtoID: 910, From: pack}
	if r, err := commit(spend, change); err != nil || len(r.Created) != 0 {
		t.Fatal(r, err)
	}
	if x := readItem(t, f.q, product); x.Qty != 6 || x.Revision != 1 || x.Hits != 73 {
		t.Fatal(x)
	}
	if x := readItem(t, f.q, f.itemA); x.Hits != 55 || x.Revision != 1 || string(x.Enchants) != `{"hit": 10}` {
		t.Fatal(x)
	}
	if n := deathCount(t, f, `SELECT COUNT(*) FROM ledger WHERE actor_character_id=$1 AND ((kind=20 AND qty=10) OR (kind=22 AND qty IN (-1,-4)) OR (kind=21 AND qty=1))`, a.ID); n != 4 {
		t.Fatal(n)
	}
}

func TestSpellSwapRequiresWholeReciprocalPossessions(t *testing.T) {
	ctx := t.Context()
	f := newDeathFixture(t)
	a, b := f.deathCharSnapshot(0), f.deathCharSnapshot(0)
	b.ID = f.killerCharID
	item, _, err := createItemWithLocation(ctx, f.pool, gen.InsertItemInstanceParams{Proto: 910, Qty: 4, Hits: 60, Enchants: []byte("{}")}, NewItemLocation{Kind: 0, CharacterID: int8(b.ID), Slot: pgText("pack")})
	if err != nil {
		t.Fatal(err)
	}
	pa, pb := Place{Owner: a.ID, Slot: "pack"}, Place{Owner: b.ID, Slot: "pack"}
	left := ItemMovement{Kind: LedgerSwap, ID: f.itemB, Before: 1, Qty: 1, ProtoID: 910, From: pa, To: pb}
	right := ItemMovement{Kind: LedgerSwap, ID: item.ID, Before: 4, Qty: 4, ProtoID: 910, From: pb, To: pa}
	trade := func(ms ...ItemMovement) error {
		_, err := f.st.CommitTransfer(ctx, TransferRequest{Characters: []CharacterSnapshot{b, a}, Moves: ms})
		return err
	}
	for _, bad := range [][]ItemMovement{{left}, {left, left}, {right, {Kind: LedgerGift, ID: f.itemB, Before: 1, Qty: 1, ProtoID: 910, From: pa, To: pb}}} {
		if err := trade(bad...); !errors.Is(err, ErrInvalidTransfer) {
			t.Fatal(bad, err)
		}
	}
	right.Qty = 2
	if err := trade(left, right); !errors.Is(err, ErrInvalidTransfer) {
		t.Fatal(err)
	}
	right.Qty = 4
	if err := trade(left, right); err != nil {
		t.Fatal(err)
	}
	if readLoc(t, f.q, item.ID).CharacterID.Int64 != a.ID || readLoc(t, f.q, f.itemB).CharacterID.Int64 != b.ID || deathCount(t, f, "SELECT COUNT(*) FROM ledger WHERE kind=23 AND cpty_character_id IS NOT NULL") != 2 {
		t.Fatal("partial exchange")
	}
}
