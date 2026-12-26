package store

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func cashItem(t *testing.T, f *deathFixture, proto, qty int32) int64 {
	t.Helper()
	r, _, err := createItemWithLocation(t.Context(), f.pool, gen.InsertItemInstanceParams{Proto: proto, Qty: qty, Enchants: []byte("{}")}, NewItemLocation{Kind: 0, CharacterID: int8(f.victimID), Slot: pgText("pack")})
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func TestBankSettlementPG(t *testing.T) {
	f, b, _ := marketFixture(t)
	ctx := t.Context()
	coins := cashItem(t, f, 910, 300)
	c := f.deathCharSnapshot(0)
	c.Flags = 0
	snap, err := f.st.OpenBank(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	b.Kind, b.Qty, b.Cost = LedgerBankDeposit, 251, 251
	r := SettlementRequest{Character: c, Order: b, Bank: snap, Balance: 251, At: 100, Debits: []ItemDebit{{f.itemB, 0, 910, 1, 1}, {coins, 0, 910, 300, 250}}}
	if issued, err := f.st.CommitSettlement(ctx, r); err != nil || issued != 0 {
		t.Fatal(issued, err)
	}
	if _, err = f.st.CommitSettlement(ctx, r); !errors.Is(err, ErrStaleRevision) {
		t.Fatal(err)
	}
	if _, err = f.q.GetItemLocationByItemID(ctx, f.itemB); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	if readItem(t, f.q, f.itemB).Qty != 0 || readItem(t, f.q, coins).Qty != 50 {
		t.Fatal("wrong payment")
	}
	r.Order.Kind, r.Order.Cost, r.Order.Qty = LedgerBankWithdraw, 0, 51
	r.Debits = nil
	r.Character.ExpectedRevision = 1
	r.Balance = 200
	if _, err = f.st.CommitSettlement(ctx, r); !errors.Is(err, ErrStaleRevision) {
		t.Fatal(err)
	}
	r.Bank, err = f.st.LoadBankBalance(ctx, c.ID, "mainland")
	if err != nil || r.Bank.Balance != 251 || r.Bank.ExpectedRevision != 1 {
		t.Fatal(r.Bank, err)
	}
	bad := r
	bad.Bank.Balance = 252
	bad.Balance = 201
	if _, err = f.st.CommitSettlement(ctx, bad); err == nil {
		t.Fatal("altered balance")
	}
	bad = r
	bad.Order.Qty = 252
	bad.Balance = -1
	if _, err = f.st.CommitSettlement(ctx, bad); err == nil {
		t.Fatal("overdraft")
	}
	issued, err := f.st.CommitSettlement(ctx, r)
	if err != nil || issued <= 0 {
		t.Fatal(issued, err)
	}
	if it := readItem(t, f.q, issued); it.Proto != 910 || it.Qty != 51 || it.Revision != 0 || readLoc(t, f.q, issued).CharacterID.Int64 != c.ID {
		t.Fatal(it)
	}
	snap, err = f.st.LoadBankBalance(ctx, c.ID, "mainland")
	if err != nil || snap.Balance != 200 || snap.ExpectedRevision != 2 || readRoot(t, f.q, c.ID).Revision != 2 {
		t.Fatal(snap, err)
	}
	var delta, spent, n, granted int64
	if err = f.pool.QueryRow(ctx, `SELECT sum(amount),sum(qty) FILTER(WHERE kind=16 AND amount IS NULL),count(*),
  count(*) FILTER(WHERE kind=11 AND item_id=$1 AND amount=-51) FROM ledger
  WHERE service_id=1 AND service_scope='mainland' AND listing IS NULL AND actor_character_id=$2`, issued, c.ID).Scan(&delta, &spent, &n, &granted); err != nil || delta != 200 || spent != -251 || n != 4 || granted != 1 {
		t.Fatal(delta, spent, n, granted, err)
	}
	r.Character.ExpectedRevision = 2
	r.Order.Kind, r.Order.Qty, r.Order.Cost = LedgerBankDeposit, 1, 1
	snap.Balance = math.MaxInt64
	if _, err = f.st.SaveBankBalance(ctx, snap); err != nil {
		t.Fatal(err)
	}
	snap.ExpectedRevision++
	r.Bank, r.Balance, r.Debits = snap, math.MinInt64, []ItemDebit{{coins, 1, 910, 50, 1}}
	if _, err = f.st.CommitSettlement(ctx, r); err == nil || readItem(t, f.q, coins).Qty != 50 {
		t.Fatal(err)
	}
}

func TestMerchantSettlementPG(t *testing.T) {
	f, _, v := marketFixture(t)
	ctx := t.Context()
	coins := cashItem(t, f, 910, 300)
	c := f.deathCharSnapshot(0)
	c.Flags = 0
	r := SettlementRequest{Character: c, Order: v, At: 100, Debits: []ItemDebit{{f.itemB, 0, 910, 1, 1}, {coins, 0, 910, 300, 175}}}
	for i, mutate := range []func(*SettlementRequest){
		func(b *SettlementRequest) { b.Order.Version++ }, func(b *SettlementRequest) { b.Order.ProductVersion++ },
		func(b *SettlementRequest) { b.Order.Qty++ }, func(b *SettlementRequest) { b.Order.Cost-- },
		func(b *SettlementRequest) { b.Debits[0].ID = f.itemA }, func(b *SettlementRequest) { b.Debits[1].ExpectedRevision++ },
		func(b *SettlementRequest) { b.Debits[1].Amount-- }, func(b *SettlementRequest) { b.Debits[0].ID = coins },
		func(b *SettlementRequest) { b.Character.ID = f.killerCharID }, func(b *SettlementRequest) { b.Debits[1].Before-- },
	} {
		bad := r
		bad.Debits = append([]ItemDebit(nil), r.Debits...)
		mutate(&bad)
		if _, err := f.st.CommitSettlement(ctx, bad); err == nil {
			t.Fatal(i)
		}
	}
	if _, err := f.q.UpsertItemPKProtection(ctx, gen.UpsertItemPKProtectionParams{ItemID: coins, VictimCharacterID: c.ID, ExpiresAt: pgtype.Timestamptz{Time: time.Unix(101, 0), Valid: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CommitSettlement(ctx, r); !errors.Is(err, ErrProtectedItem) {
		t.Fatal(err)
	}
	r.At = 101
	if _, err := f.pool.Exec(ctx, "ALTER TABLE ledger ADD CONSTRAINT late_failure CHECK(kind<>15)"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CommitSettlement(ctx, r); err == nil {
		t.Fatal("commit should fail")
	}
	var n int
	if err := f.pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM ledger)+(SELECT count(*) FROM item_instances WHERE proto=911)").Scan(&n); err != nil || n != 0 || readRoot(t, f.q, c.ID).Revision != 0 || readItem(t, f.q, coins).Qty != 300 || readLoc(t, f.q, f.itemB).Kind != 0 {
		t.Fatal(n, err)
	}
	if _, err := f.pool.Exec(ctx, "ALTER TABLE ledger DROP CONSTRAINT late_failure"); err != nil {
		t.Fatal(err)
	}
	type result struct {
		id  int64
		err error
	}
	ch := make(chan result, 8)
	for range cap(ch) {
		go func() { id, err := f.st.CommitSettlement(ctx, r); ch <- result{id, err} }()
	}
	var issued int64
	for range cap(ch) {
		got := <-ch
		if got.err == nil && got.id > 0 && issued == 0 {
			issued = got.id
		} else if !errors.Is(got.err, ErrStaleRevision) {
			t.Fatal(got)
		}
	}
	if issued == 0 {
		t.Fatal("no winner")
	}
	if i := readItem(t, f.q, issued); i.Qty != 12 || i.Hits != 99 || string(i.Enchants) != "{}" || i.Proto != 911 || readLoc(t, f.q, issued).Slot.String != "pack" || readItem(t, f.q, coins).Qty != 125 {
		t.Fatal(i)
	}
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM ledger WHERE kind=15 AND listing=2 AND service_id=4 AND service_scope IS NULL AND amount=-176 AND qty=12 AND item_id=$1`, issued).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestSettlementFinalCapacityPG(t *testing.T) {
	f, _, v := marketFixture(t)
	ctx := t.Context()
	c := f.deathCharSnapshot(0)
	c.Flags = 0
	coin := cashItem(t, f, 910, 200)
	if _, err := f.pool.Exec(ctx, `WITH roots AS (
   INSERT INTO item_instances(proto,qty,hits,enchants) SELECT 911,1,1,'{}' FROM generate_series(1,1021) RETURNING id)
   INSERT INTO item_locations(item_id,kind,character_id,slot) SELECT id,0,$1,'pack' FROM roots`, c.ID); err != nil {
		t.Fatal(err)
	}
	r := SettlementRequest{Character: c, Order: v, At: 100, Debits: []ItemDebit{{coin, 0, 910, 200, 176}}}
	if _, err := f.st.CommitSettlement(ctx, r); !errors.Is(err, ErrInvalidTransfer) {
		t.Fatal(err)
	}
	if readRoot(t, f.q, c.ID).Revision != 0 || readItem(t, f.q, coin).Qty != 200 {
		t.Fatal("charged despite capacity")
	}
	r.Debits = []ItemDebit{{f.itemB, 0, 910, 1, 1}, {coin, 0, 910, 200, 175}}
	if issued, err := f.st.CommitSettlement(ctx, r); err != nil || issued == 0 {
		t.Fatal(issued, err)
	}
}
