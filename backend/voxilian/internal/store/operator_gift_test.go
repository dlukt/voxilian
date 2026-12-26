package store

import (
	"errors"
	"testing"
)

func TestOperatorGiftAtomicity(t *testing.T) {
	ctx := t.Context()
	pool, q := openQueries(t)
	st := newTestStore(t, pool)
	actor, account, _, char, _, _, _ := auditFixtures(t, pool, q)
	if _, err := pool.Exec(ctx, `INSERT INTO item_protos(id,kind,base,version) VALUES
 (801,1,'{"Hits":87}',1),(802,4,'{"Hits":0}',1),(803,8,'{"Hits":0}',1)`); err != nil {
		t.Fatal(err)
	}
	g := OperatorGift{Actor: actor, Account: account, Character: char, Proto: 801, Quantity: 1}
	unchanged := func(revision int64, items, entries int) {
		t.Helper()
		var n, led int
		var rev int64
		if err := pool.QueryRow(ctx, `SELECT revision,(SELECT count(*) FROM item_instances),(SELECT count(*) FROM ledger) FROM characters WHERE id=$1`, char).Scan(&rev, &n, &led); err != nil || n != items || led != entries || rev != revision {
			t.Fatal(err, n, led, rev)
		}
	}
	for _, mod := range []func(*OperatorGift){
		func(g *OperatorGift) { g.Quantity = 0 },
		func(g *OperatorGift) { g.Quantity = 2 },
		func(g *OperatorGift) { g.Proto = 65535 },
		func(g *OperatorGift) { g.Account = actor },
		func(g *OperatorGift) { g.Actor = 999999 }, // ledger FK fails after placement
	} {
		bad := g
		mod(&bad)
		if _, err := st.GiveItem(ctx, bad); err == nil {
			t.Fatal("gift accepted", bad)
		}
		unchanged(0, 1, 0)
	}
	// Two concurrent operations quoting the same version cannot both win.
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := st.GiveItem(ctx, g); results <- err }()
	}
	x, y := <-results, <-results
	if x != nil {
		x, y = y, x
	}
	if x != nil || !errors.Is(y, ErrStaleRevision) {
		t.Fatal(x, y)
	}
	unchanged(1, 2, 1)
	recovered, err := st.LoadPlayerBootstrapRecovery(ctx, char)
	if err != nil || len(recovered.Items) != 1 || recovered.ExpectedRevision != 1 {
		t.Fatal(recovered, err)
	}
	item := recovered.Items[0]
	if item.Slot != "pack" || item.Hits != 87 || item.ProtoID != 801 || item.Qty != 1 || string(item.Enchants) != "{}" {
		t.Fatal(item)
	}
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ledger WHERE kind=30 AND actor_account_id=$1 AND cpty_character_id=$2 AND item_id=$3 AND qty=1 AND amount IS NULL)`, actor, char, item.ID).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	g.ExpectedRevision, g.Proto, g.Quantity = 1, 802, 65535
	if _, err = st.GiveItem(ctx, g); err != nil {
		t.Fatal(err)
	}
	g.ExpectedRevision, g.Proto, g.Quantity = 2, 803, 1
	bag, err := st.GiveItem(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	// Three roots, 1020 more pack items and one nested instance.
	if _, err = pool.Exec(ctx, `WITH x AS (
 INSERT INTO item_instances(proto,qty,hits,enchants)
 SELECT 802,1,0,'{}' FROM generate_series(1,1020) RETURNING id)
 INSERT INTO item_locations(item_id,kind,character_id,slot) SELECT id,0,$1,'pack' FROM x`, char); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `WITH x AS (INSERT INTO item_instances(proto,qty,hits,enchants)
 VALUES (802,1,0,'{}') RETURNING id)
 INSERT INTO item_locations(item_id,kind,container_item_id,slot) SELECT id,4,$1,'bag' FROM x`, bag); err != nil {
		t.Fatal(err)
	}
	g.ExpectedRevision = 3
	if _, err = st.GiveItem(ctx, g); !errors.Is(err, ErrInvalidTransfer) {
		t.Fatal(err)
	}
	unchanged(3, 1025, 3)
}
