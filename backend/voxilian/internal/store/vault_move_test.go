package store

import (
	"errors"
	"testing"
)

func TestVaultMovePG(t *testing.T) {
	f, b, _ := marketFixture(t)
	ctx := t.Context()
	c := f.deathCharSnapshot(0)
	c.Flags = 0
	root := cashItem(t, f, 912, 2)
	coins := cashItem(t, f, 910, 100)
	child := vaultObject(t, f, 0, "", root, 911)
	o := vaultOrder(b)
	o.ItemID, o.Kind, o.Cost = root, LedgerVaultStore, 10
	r := SettlementRequest{Character: c, Order: o, At: 100, Debits: []ItemDebit{{coins, 0, 910, 100, 10}}}
	tree := VaultTree{Root: PlayerBootstrapItemSnapshot{ID: root, Qty: 2, ProtoID: 912, Slot: "pack"}, Contents: []ContainedItem{{RootID: root, ParentID: root, Item: PlayerBootstrapItemSnapshot{ID: child, ProtoID: 911, Qty: 1, Slot: "pack"}}}}
	for i, mutate := range []func(*SettlementRequest, *VaultTree){
		func(r *SettlementRequest, t *VaultTree) { r.Debits[0].Amount--; r.Order.Cost-- },
		func(r *SettlementRequest, t *VaultTree) { r.Order.Scope = "island" },
		func(r *SettlementRequest, t *VaultTree) { r.Order.ItemID = child },
		func(r *SettlementRequest, t *VaultTree) { t.Root.Slot = "hand" },
		func(r *SettlementRequest, t *VaultTree) { t.Root.Revision = 1 },
		func(r *SettlementRequest, t *VaultTree) { t.Contents = nil },
		func(r *SettlementRequest, t *VaultTree) { t.Contents[0].Item.Revision++ },
		func(r *SettlementRequest, t *VaultTree) { t.Contents[0].ParentID = child },
		func(r *SettlementRequest, t *VaultTree) { t.Contents[0].Item.ProtoID = 910 },
		func(r *SettlementRequest, t *VaultTree) { t.Contents[0].Item.Qty++ },
	} {
		bad := r
		bad.Debits = append([]ItemDebit(nil), r.Debits...)
		changed := tree
		changed.Contents = append([]ContainedItem(nil), tree.Contents...)
		mutate(&bad, &changed)
		if _, err := f.st.CommitVault(ctx, bad, changed); err == nil {
			t.Fatal(i)
		}
	}
	if _, err := f.pool.Exec(ctx, "INSERT INTO item_pk_protections(item_id,victim_character_id,expires_at) VALUES ($1,$2,to_timestamp(105))", child, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CommitVault(ctx, r, tree); !errors.Is(err, ErrProtectedItem) {
		t.Fatal(err)
	}
	if readRoot(t, f.q, c.ID).Revision != 0 || readItem(t, f.q, coins).Qty != 100 || readLoc(t, f.q, root).Kind != 0 {
		t.Fatal("rejected action modified state")
	}
	r.At = 105
	v, err := f.st.CommitVault(ctx, r, tree)
	if err != nil || len(v.Roots) != 1 || len(v.Contents) != 1 || v.Roots[0].Revision != 1 || v.Roots[0].Slot != "vault" || v.Contents[0].Item.Revision != 0 {
		t.Fatal(v, err)
	}
	if readItem(t, f.q, coins).Qty != 90 || readLoc(t, f.q, root).VaultRegion.String != "mainland" {
		t.Fatal("fee or region")
	}
	r.Character.ExpectedRevision++
	r.Order.Kind, r.Order.Cost, r.Debits = LedgerVaultRetrieve, 0, nil
	if _, err = f.st.CommitVault(ctx, r, tree); !errors.Is(err, ErrStaleRevision) {
		t.Fatal(err)
	}
	tree, _ = v.Tree(root)
	done := make(chan error, 10)
	for range cap(done) {
		go func() { _, err := f.st.CommitVault(ctx, r, tree); done <- err }()
	}
	n := 0
	for range cap(done) {
		err := <-done
		if err == nil {
			n++
		} else if !errors.Is(err, ErrStaleRevision) {
			t.Fatal(err)
		}
	}
	if n != 1 || readItem(t, f.q, root).Revision != 2 || readLoc(t, f.q, root).Slot.String != "pack" || readLoc(t, f.q, child).ContainerItemID.Int64 != root {
		t.Fatal(n)
	}
	var fees, spent, moves int
	if err = f.pool.QueryRow(ctx, `SELECT sum(amount) FILTER (WHERE kind=14), sum(qty) FILTER(WHERE kind=16), count(*) FILTER(WHERE kind IN (12,13) AND qty=2 AND item_id=$1) FROM ledger WHERE service_id=1 AND service_scope='mainland'`, root).Scan(&fees, &spent, &moves); err != nil || fees != -10 || spent != -10 || moves != 2 {
		t.Fatal(fees, spent, moves, err)
	}
}

func TestVaultIslandAndCapacityPG(t *testing.T) {
	f, b, _ := marketFixture(t)
	ctx := t.Context()
	c := f.deathCharSnapshot(0)
	c.Flags = 0
	root := cashItem(t, f, 911, 1)
	coins := cashItem(t, f, 910, 9)
	o := vaultOrder(b)
	o.ServiceID, o.Version, o.Scope = 2, 5, "island"
	o.Kind, o.ItemID, o.Cost = LedgerVaultStore, root, 8
	r := SettlementRequest{Character: c, Order: o, At: 100, Debits: []ItemDebit{{coins, 0, 910, 9, 8}}}
	tree := VaultTree{Root: PlayerBootstrapItemSnapshot{ID: root, Qty: 1, ProtoID: 911, Slot: "pack"}}
	if _, err := f.pool.Exec(ctx, `WITH tree AS (
 INSERT INTO item_instances(proto,qty,hits,enchants) SELECT 911,1,1,'{}' FROM generate_series(1,128) RETURNING id)
 INSERT INTO item_locations(item_id,kind,character_id,vault_region,slot) SELECT id,3,$1,'island','vault' FROM tree`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.CommitVault(ctx, r, tree); !errors.Is(err, ErrVaultFull) {
		t.Fatal(err)
	}
	if readItem(t, f.q, coins).Qty != 9 || readItem(t, f.q, root).Revision != 0 || readLoc(t, f.q, root).Kind != 0 {
		t.Fatal("capacity did not roll back")
	}
	if _, err := f.pool.Exec(ctx, "UPDATE item_locations SET vault_region='mainland' WHERE vault_region='island'"); err != nil {
		t.Fatal(err)
	}
	v, err := f.st.CommitVault(ctx, r, tree)
	if err != nil {
		t.Fatal(err)
	}
	tree, _ = v.Tree(root)
	r.Order.Kind, r.Order.Cost, r.Debits = LedgerVaultRetrieve, 0, nil
	r.Character.ExpectedRevision = 1
	if _, err = f.st.CommitVault(ctx, r, tree); !errors.Is(err, ErrInvalidService) {
		t.Fatal(err)
	}
	r.Order.Cost, r.Debits = 1, []ItemDebit{{coins, 1, 910, 1, 1}}
	v, err = f.st.CommitVault(ctx, r, tree)
	if err != nil || len(v.Roots) != 0 || readItem(t, f.q, coins).Qty != 0 || readLoc(t, f.q, root).Kind != 0 {
		t.Fatal(v, err)
	}
}
