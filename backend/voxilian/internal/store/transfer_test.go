package store

import (
	"errors"
	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"testing"
	"time"
)

func TestTransferPickupProtectionAndRacePG(t *testing.T) {
	f := newDeathFixture(t)
	ctx := t.Context()
	a, b := f.deathCharSnapshot(0), f.deathCharSnapshot(0)
	b.ID = f.killerCharID
	b.Flags = 0
	r, _, err := createItemWithLocation(ctx, f.pool, gen.InsertItemInstanceParams{Proto: 910, Qty: 7, Hits: 10, Enchants: []byte("{}")}, NewItemLocation{Kind: 1, PosX: int8(5), PosY: int8(0), PosZ: int8(-4)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.q.UpsertItemPKProtection(ctx, gen.UpsertItemPKProtectionParams{ItemID: r.ID, VictimCharacterID: a.ID, ExpiresAt: pgtype.Timestamptz{Time: time.Unix(500, 0), Valid: true}}); err != nil {
		t.Fatal(err)
	}
	pickup := func(v CharacterSnapshot, at int64) error {
		m := ItemMovement{Kind: LedgerPickup, ID: r.ID, ProtoID: 910, Before: 7, Qty: 7, From: Place{Position: GroundPosition{X: 5, Z: -4}}, To: Place{Owner: v.ID, Slot: "pack"}}
		_, err := f.st.CommitTransfer(ctx, TransferRequest{Characters: []CharacterSnapshot{v}, Moves: []ItemMovement{m}, At: at})
		return err
	}
	if err := pickup(b, 499); !errors.Is(err, ErrProtectedItem) {
		t.Fatal(err)
	}
	result := make(chan error, 2)
	go func() { result <- pickup(a, 499) }()
	go func() { result <- pickup(b, 500) }()
	x, y := <-result, <-result
	if x != nil {
		x, y = y, x
	}
	if x != nil || !errors.Is(y, ErrStaleRevision) {
		t.Fatal(x, y)
	}
	if _, err := f.q.GetItemPKProtection(ctx, r.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	if readRoot(t, f.q, a.ID).Revision+readRoot(t, f.q, b.ID).Revision != 1 || readItem(t, f.q, r.ID).Revision != 1 || readLoc(t, f.q, r.ID).Kind != 0 {
		t.Fatal("non-atomic pickup")
	}
	var count int
	if err = f.pool.QueryRow(ctx, "SELECT COUNT(*) FROM ledger WHERE kind=3 AND qty=7 AND item_id=$1", r.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestTransferGiftAndContainmentPG(t *testing.T) {
	f := newDeathFixture(t)
	ctx := t.Context()
	a, b := f.deathCharSnapshot(0), f.deathCharSnapshot(0)
	b.ID = f.killerCharID
	if _, err := f.pool.Exec(ctx, `INSERT INTO item_protos(id,kind,base,version) VALUES(911,8,'{}',1)`); err != nil {
		t.Fatal(err)
	}
	add := func(owner int64, proto, qty int32) int64 {
		it, _, err := createItemWithLocation(ctx, f.pool, gen.InsertItemInstanceParams{Proto: proto, Qty: qty, Hits: 55, Enchants: []byte(`{"hit":2}`)}, NewItemLocation{Kind: 0, CharacterID: int8(owner), Slot: pgText("pack")})
		if err != nil {
			t.Fatal(err)
		}
		return it.ID
	}
	coins, bag, other, foreign := add(a.ID, 910, 100), add(a.ID, 911, 1), add(a.ID, 911, 1), add(b.ID, 911, 1)
	from := Place{Owner: a.ID, Slot: "pack"}
	split := ItemMovement{Kind: LedgerGift, ID: coins, ProtoID: 910, Before: 100, Qty: 60, From: from, To: Place{Owner: b.ID, Slot: "pack"}}
	req := TransferRequest{Characters: []CharacterSnapshot{b, a}, Moves: []ItemMovement{split}, At: 100}
	result, err := f.st.CommitTransfer(ctx, req)
	if err != nil || len(result.Created) != 1 {
		t.Fatal(result, err)
	}
	created := readItem(t, f.q, result.Created[0])
	if created.Qty != 60 || created.Hits != 55 || string(created.Enchants) != `{"hit": 2}` || readItem(t, f.q, coins).Qty != 40 || readLoc(t, f.q, created.ID).CharacterID.Int64 != b.ID {
		t.Fatal(created)
	}
	if _, err = f.st.CommitTransfer(ctx, req); !errors.Is(err, ErrStaleRevision) {
		t.Fatal(err)
	}
	a.ExpectedRevision++
	put := func(id, parent int64, kind int16) error {
		m := ItemMovement{Kind: kind, ID: id, ProtoID: 911, Before: 1, Qty: 1, From: from, To: Place{Owner: a.ID, Slot: "pack", Parent: parent}}
		if kind == LedgerUnpack {
			m.From, m.To = m.To, m.From
			m.ExpectedRevision = 1
		}
		_, err := f.st.CommitTransfer(ctx, TransferRequest{Characters: []CharacterSnapshot{a}, Moves: []ItemMovement{m}, At: 100})
		return err
	}
	for _, parent := range []int64{foreign, coins, bag} {
		if err := put(bag, parent, LedgerPut); err == nil {
			t.Fatal("invalid destination", parent)
		}
	}
	if err := put(bag, other, LedgerPut); err != nil {
		t.Fatal(err)
	}
	a.ExpectedRevision++
	if err := put(other, bag, LedgerPut); !errors.Is(err, ErrContainerCycle) {
		t.Fatal(err)
	}
	if err := put(bag, other, LedgerUnpack); err != nil {
		t.Fatal(err)
	}
	if loc := readLoc(t, f.q, bag); loc.Kind != 0 || loc.CharacterID.Int64 != a.ID || readRoot(t, f.q, a.ID).Revision != 3 {
		t.Fatal(loc)
	}
}

func TestTransferAuditFailureRollsBackWholeSwapPG(t *testing.T) {
	f := newDeathFixture(t)
	ctx := t.Context()
	if _, err := f.pool.Exec(ctx, `UPDATE item_protos SET kind=1,slot='hand' WHERE id=910;
 ALTER TABLE ledger ADD CONSTRAINT reject_second CHECK(item_id<>2)`); err != nil {
		t.Fatal(err)
	}
	if f.itemB != 2 {
		t.Fatal("fixture order", f.itemB)
	}
	a := f.deathCharSnapshot(0)
	hand, pack := Place{Owner: a.ID, Slot: "hand"}, Place{Owner: a.ID, Slot: "pack"}
	movements := []ItemMovement{
		{Kind: LedgerEquip, ID: f.itemA, ProtoID: 910, Before: 1, Qty: 1, From: hand, To: pack},
		{Kind: LedgerEquip, ID: f.itemB, ProtoID: 910, Before: 1, Qty: 1, From: pack, To: hand},
	}
	req := TransferRequest{Characters: []CharacterSnapshot{a}, Moves: movements}
	if _, err := f.st.CommitTransfer(ctx, req); err == nil {
		t.Fatal("audit rejection did not abort")
	}
	if readLoc(t, f.q, f.itemA).Slot.String != "hand" || readLoc(t, f.q, f.itemB).Slot.String != "pack" || readRoot(t, f.q, a.ID).Revision != 0 || readItem(t, f.q, f.itemA).Revision != 0 {
		t.Fatal("partial swap")
	}
	var n int
	if err := f.pool.QueryRow(ctx, "SELECT COUNT(*) FROM ledger").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := f.pool.Exec(ctx, "ALTER TABLE ledger DROP CONSTRAINT reject_second"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CommitTransfer(ctx, req); err != nil {
		t.Fatal(err)
	}
	if readLoc(t, f.q, f.itemA).Slot.String != "pack" || readLoc(t, f.q, f.itemB).Slot.String != "hand" || readRoot(t, f.q, a.ID).Revision != 1 {
		t.Fatal("swap missing")
	}
}

func TestOnlyAmmunitionUsesQuiver(t *testing.T) {
	for _, tc := range []struct {
		kind    int16
		slot    string
		allowed bool
	}{
		{4, "quiver", true}, {4, "hand", false}, {1, "quiver", false}, {3, "quiver", false}, {5, "quiver", false}, {1, "hand", true},
	} {
		d := lockedItemData{protos: map[int32]gen.GetTransferPrototypesRow{1: {Kind: tc.kind, Slot: pgtype.Text{String: tc.slot, Valid: true}}}}
		m := ItemMovement{Kind: LedgerEquip, ProtoID: 1, From: Place{Owner: 1, Slot: "pack"}, To: Place{Owner: 1, Slot: tc.slot}}
		for range 2 {
			if err := d.checkDestination(m); (err == nil) != tc.allowed {
				t.Fatal(tc, m, err)
			}
			m.To, m.From = m.From, m.To
		}
	}
}
