package store

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/store/gen"
)

func marketFixture(t *testing.T) (*deathFixture, ServiceOrder, ServiceOrder) {
	t.Helper()
	f := newDeathFixture(t)
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO item_protos(id,kind,base,version) VALUES
 (911,1,'{"Hits":99,"Bulk":4}',2),(912,8,'{"Bulk":3}',1);
 INSERT INTO mob_protos(id,key,level,difficulty,karma,atk,resists,spells,version) VALUES
 (1,'one',1,1,1,'{"Role":"banker","Bank":"mainland","Vault":"mainland","Flags":["lawful"]}','{}','[]',4),
 (2,'two',1,1,1,'{"Role":"banker","Bank":"mainland","Vault":"island"}','{}','[]',5),
 (3,'three',1,1,1,'{"Role":"banker","Bank":"island"}','{}','[]',6),
 (4,'four',1,1,1,'{"Role":"vendor"}','{}','[]',7);
 INSERT INTO shop_listings(vendor_id,listing,item_proto,price,qty) VALUES(4,2,911,44,3)`); err != nil {
		t.Fatal(err)
	}
	b := ServiceOrder{Kind: ServiceBalance, CharacterID: f.victimID, ServiceID: 1, Version: 4, Scope: "mainland", Coins: 910, Proto: 910, ProductVersion: 1}
	v := ServiceOrder{Kind: LedgerPurchase, CharacterID: f.victimID, ServiceID: 4, Version: 7, Coins: 910, Proto: 911, ProductVersion: 2, Listing: 2, Lots: 4, Qty: 12, Cost: 176, Hits: 99}
	return f, b, v
}

func TestOpenBankScopedPG(t *testing.T) {
	f, b, _ := marketFixture(t)
	ctx := t.Context()
	bad := b
	bad.Version++
	if _, err := f.st.OpenBank(ctx, bad); !errors.Is(err, ErrInvalidService) {
		t.Fatal(err)
	}
	bad = b
	bad.Scope = "island"
	if _, err := f.st.OpenBank(ctx, bad); !errors.Is(err, ErrInvalidService) {
		t.Fatal(err)
	}
	if rows, err := f.q.ListBanksByCharacter(ctx, b.CharacterID); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	type result struct {
		snap BankSnapshot
		err  error
	}
	out := make(chan result, 8)
	for range cap(out) {
		go func() { snap, err := f.st.OpenBank(ctx, b); out <- result{snap, err} }()
	}
	for range cap(out) {
		r := <-out
		if r.err != nil || r.snap != (BankSnapshot{CharacterID: b.CharacterID, System: b.Scope}) {
			t.Fatal(r)
		}
	}
	if _, err := f.st.SaveBankBalance(ctx, BankSnapshot{CharacterID: b.CharacterID, System: b.Scope, Balance: 333}); err != nil {
		t.Fatal(err)
	}
	branch := b
	branch.ServiceID = 2
	branch.Version = 5
	if got, err := f.st.OpenBank(ctx, branch); err != nil || got.Balance != 333 || got.ExpectedRevision != 1 {
		t.Fatal(got, err)
	}
	island := b
	island.ServiceID = 3
	island.Version = 6
	island.Scope = "island"
	other := b
	other.CharacterID = f.killerCharID
	for _, req := range []ServiceOrder{island, other} {
		if got, err := f.st.OpenBank(ctx, req); err != nil || got.Balance != 0 || got.ExpectedRevision != 0 {
			t.Fatal(got, err)
		}
	}
	if _, err := f.pool.Exec(ctx, "UPDATE characters SET flags=2 WHERE id=$1", b.CharacterID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.OpenBank(ctx, b); !errors.Is(err, ErrInvalidService) {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, "UPDATE characters SET deleted_at=now() WHERE id=$1", b.CharacterID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.OpenBank(ctx, island); !errors.Is(err, ErrInvalidService) {
		t.Fatal(err)
	}
}

func TestLockMerchantPG(t *testing.T) {
	f, _, v := marketFixture(t)
	ctx := t.Context()
	check := func(o ServiceOrder) error {
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		return lockService(ctx, gen.New(tx), o, 0)
	}
	if err := check(v); err != nil {
		t.Fatal(err)
	}
	for i, mutate := range []func(*ServiceOrder){
		func(o *ServiceOrder) { o.Version++ }, func(o *ServiceOrder) { o.ProductVersion++ },
		func(o *ServiceOrder) { o.Cost-- }, func(o *ServiceOrder) { o.Qty++ }, func(o *ServiceOrder) { o.Hits++ },
		func(o *ServiceOrder) { o.Lots = 0 }, func(o *ServiceOrder) { o.Coins = o.Proto },
		func(o *ServiceOrder) { o.Listing = 1 }, func(o *ServiceOrder) { o.Scope = "mainland" },
	} {
		bad := v
		mutate(&bad)
		if err := check(bad); !errors.Is(err, ErrInvalidService) {
			t.Errorf("mutation %d: %v", i, err)
		}
	}
	if _, err := f.pool.Exec(ctx, "UPDATE shop_listings SET price=43"); err != nil {
		t.Fatal(err)
	}
	if err := check(v); !errors.Is(err, ErrInvalidService) {
		t.Fatal(err)
	}
}
