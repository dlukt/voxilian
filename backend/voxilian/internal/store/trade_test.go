package store

import (
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestTradeBothSidesAndContentsPG(t *testing.T) {
	f := newDeathFixture(t)
	ctx := t.Context()
	a, b := f.deathCharSnapshot(0), f.deathCharSnapshot(0)
	b.ID = f.killerCharID
	left, right := Place{Owner: a.ID, Slot: "pack"}, Place{Owner: b.ID, Slot: "pack"}
	coins, _, err := createItemWithLocation(ctx, f.pool, gen.InsertItemInstanceParams{Proto: 910, Qty: 500, Hits: 10, Enchants: []byte("{}")}, NewItemLocation{Kind: 0, CharacterID: int8(b.ID), Slot: pgText("pack")})
	if err != nil {
		t.Fatal(err)
	}
	child, _, err := createItemWithLocation(ctx, f.pool, gen.InsertItemInstanceParams{Proto: 910, Qty: 1, Hits: 3, Enchants: []byte("{}")}, NewItemLocation{Kind: 4, ContainerItemID: int8(f.itemB), Slot: pgText("pack")})
	if err != nil {
		t.Fatal(err)
	}
	req := TransferRequest{Characters: []CharacterSnapshot{b, a}, At: 600, Moves: []ItemMovement{
		{Kind: LedgerTrade, ID: f.itemB, ProtoID: 910, Before: 1, Qty: 1, From: left, To: right},
		{Kind: LedgerTrade, ID: coins.ID, ProtoID: 910, Before: 500, Qty: 500, From: right, To: left},
	}}
	unchanged := func() {
		t.Helper()
		var count int
		if err := f.pool.QueryRow(ctx, "SELECT COUNT(*) FROM ledger").Scan(&count); err != nil || count != 0 {
			t.Fatal(count, err)
		}
		if readLoc(t, f.q, f.itemB).CharacterID.Int64 != a.ID || readLoc(t, f.q, coins.ID).CharacterID.Int64 != b.ID ||
			readRoot(t, f.q, a.ID).Revision != 0 || readRoot(t, f.q, b.ID).Revision != 0 || readItem(t, f.q, f.itemB).Revision != 0 {
			t.Fatal("partial trade escaped")
		}
	}
	reject := func(want error) {
		t.Helper()
		if _, err := f.st.CommitTransfer(ctx, req); !errors.Is(err, want) {
			t.Fatalf("got %v want %v", err, want)
		}
		unchanged()
	}
	reject(ErrStaleRevision) // missing nested item
	req.Contents = []ItemWitness{{ID: child.ID, RootID: f.itemB, ParentID: f.itemB, ExpectedRevision: 1}}
	reject(ErrStaleRevision)
	req.Contents[0].ExpectedRevision = 0
	req.Moves[1].Qty = 499
	reject(ErrInvalidTransfer)
	req.Moves[1].Qty = 500
	req.Moves[1].Kind = LedgerGift
	reject(ErrInvalidTransfer)
	req.Moves[1].Kind = LedgerTrade
	for _, id := range []int64{child.ID, coins.ID} {
		if _, err := f.q.UpsertItemPKProtection(ctx, gen.UpsertItemPKProtectionParams{ItemID: id, VictimCharacterID: a.ID, ExpiresAt: pgtype.Timestamptz{Time: time.Unix(601, 0), Valid: true}}); err != nil {
			t.Fatal(err)
		}
		reject(ErrProtectedItem)
		if err := f.q.DeleteItemPKProtection(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.pool.Exec(ctx, "ALTER TABLE ledger ADD CONSTRAINT reject_coins CHECK (qty<>500)"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CommitTransfer(ctx, req); err == nil {
		t.Fatal("ledger constraint ignored")
	}
	unchanged()
	if _, err := f.pool.Exec(ctx, "ALTER TABLE ledger DROP CONSTRAINT reject_coins"); err != nil {
		t.Fatal(err)
	}

	const contenders = 12
	done := make(chan error, contenders)
	for range contenders {
		go func() { _, err := f.st.CommitTransfer(ctx, req); done <- err }()
	}
	success := 0
	for range contenders {
		if err := <-done; err == nil {
			success++
		} else if !errors.Is(err, ErrStaleRevision) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatal(success)
	}
	if readLoc(t, f.q, f.itemB).CharacterID.Int64 != b.ID || readLoc(t, f.q, coins.ID).CharacterID.Int64 != a.ID ||
		readLoc(t, f.q, child.ID).ContainerItemID.Int64 != f.itemB || readItem(t, f.q, child.ID).Revision != 0 ||
		readRoot(t, f.q, a.ID).Revision != 1 || readRoot(t, f.q, b.ID).Revision != 1 {
		t.Fatal("wrong ownership")
	}
	var count int
	if err = f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM ledger WHERE kind=9 AND (
 (actor_character_id=$1 AND cpty_character_id=$2 AND item_id=$3 AND qty=1) OR
 (actor_character_id=$2 AND cpty_character_id=$1 AND item_id=$4 AND qty=500))`, a.ID, b.ID, f.itemB, coins.ID).Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
}
