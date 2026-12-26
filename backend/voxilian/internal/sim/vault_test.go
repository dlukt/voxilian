package sim

import (
	"errors"
	"testing"
)

func testVault() VaultView {
	root := gearItem(11, "vault")
	return VaultView{Owner: 7, Region: "island", Roots: []PlayerInventoryItemState{root}, Contents: []ContainedItem{{RootID: 11, ParentID: 11, Item: gearItem(12, "pack")}, {RootID: 11, ParentID: 12, Item: gearItem(13, "pack")}}, Revisions: map[int64]int64{11: 3, 12: 7, 13: 2}}
}

func TestVaultRetrieveVersionAndIsolation(t *testing.T) {
	e, id := market(t)
	v := testVault()
	if _, ok := v.Claim(12); ok {
		t.Fatal("child as root")
	}
	q, err := e.Quote(ServiceRequest{Kind: VaultRetrieve, Actor: id, NPC: 3, Item: 11})
	if err != nil || q.Cost != 1 {
		t.Fatal(q, err)
	}
	for _, change := range []func(*VaultView){
		func(x *VaultView) { x.Region = "mainland" }, func(x *VaultView) { x.Owner = 8 },
		func(x *VaultView) { x.Revisions[11]++ }, func(x *VaultView) { x.Revisions[13]++ },
		func(x *VaultView) { x.Contents[1].ParentID = 11 }, func(x *VaultView) { x.Contents = x.Contents[:1]; delete(x.Revisions, 13) },
		func(x *VaultView) { x.Contents[0].ParentID = 13 }, func(x *VaultView) { delete(x.Revisions, 11) },
	} {
		fresh := testVault()
		claim, ok := v.Claim(11)
		if !ok {
			t.Fatal("missing claim")
		}
		change(&fresh)
		if _, err = e.BeginVault(q, fresh, claim); !errors.Is(err, ErrActionDenied) {
			t.Fatal(fresh, err)
		}
	}
	claim, _ := v.Claim(11)
	s, err := e.BeginVault(q, v, claim)
	if err != nil || len(s.Tree.Contents) != 2 || s.Tree.Root.ID != 11 || s.Cash.Change.After.direct(7).Qty != 49 {
		t.Fatal(s, err)
	}
	s.Tree.Contents[0].Item.Enchants[0] = 'x'
	s.Cash.Change.After.direct(11).Qty = 999
	v.Roots[0].Enchants[0] = 'x'
	out, err := e.FinishSettlement(s.Cash.Change.Token, 0, ChangeCommitted)
	if err != nil || out.direct(11).Qty != 1 || out.direct(11).Slot != "pack" || string(out.direct(11).Enchants) != "{}" || len(out.Contents) != 2 || string(out.Contents[0].Item.Enchants) != "{}" || out.Contents[1].ParentID != 12 {
		t.Fatal(out, err)
	}
}

func TestVaultStoreWholeTree(t *testing.T) {
	e, id := market(t)
	p, _ := e.registry.lookup(id)
	p.contents = []ContainedItem{{RootID: 4, ParentID: 4, Item: reagentStack(12, 3, 3)}, {RootID: 4, ParentID: 12, Item: reagentStack(13, 2, 4)}}
	q, err := e.Quote(ServiceRequest{Kind: VaultStore, Actor: id, NPC: 3, Item: 4})
	if err != nil || q.Cost != 84 {
		t.Fatal(q, err)
	}
	full := VaultView{Owner: 7, Region: "island", Revisions: map[int64]int64{}}
	for i := range VaultLimit - 2 {
		n := int64(100 + i)
		full.Roots = append(full.Roots, gearItem(n, "vault"))
		full.Revisions[n] = 0
	}
	if _, err = e.BeginVault(q, full, VaultClaim{}); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	empty := VaultView{Owner: 7, Region: "island"}
	s, err := e.BeginVault(q, empty, VaultClaim{})
	if err != nil || len(s.Tree.Contents) != 2 || len(s.Cash.Change.After.Contents) != 0 || s.Cash.Change.After.direct(8).Qty != 466 || s.Cash.Change.After.direct(4) != nil || s.Cash.Change.After.direct(7) != nil {
		t.Fatal(s, err)
	}
	out, err := e.FinishSettlement(s.Cash.Change.Token, 0, ChangeAborted)
	if err != nil || len(out.Contents) != 2 || out.direct(8).Qty != 500 || out.direct(4).Qty != 7 {
		t.Fatal(out, err)
	}
	q, err = e.Quote(ServiceRequest{Kind: VaultStore, Actor: id, NPC: 3, Item: 8})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.BeginVault(q, empty, VaultClaim{}); !errors.Is(err, ErrActionDenied) {
		t.Fatal("deposited coins paid for their own storage", err)
	}
}
