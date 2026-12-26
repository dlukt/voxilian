package store

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/store/gen"
)

func vaultObject(t *testing.T, f *deathFixture, owner int64, region string, parent int64, proto int32) int64 {
	t.Helper()
	l := NewItemLocation{Kind: 3, CharacterID: int8(owner), Slot: pgText("vault"), VaultRegion: pgText(region)}
	if parent != 0 {
		l = NewItemLocation{Kind: 4, ContainerItemID: int8(parent), Slot: pgText("pack")}
	}
	it, _, err := createItemWithLocation(t.Context(), f.pool, gen.InsertItemInstanceParams{Proto: proto, Qty: 1, Hits: 10, Enchants: []byte(`{"bonus":3}`)}, l)
	if err != nil {
		t.Fatal(err)
	}
	return it.ID
}
func vaultOrder(b ServiceOrder) ServiceOrder {
	b.Kind, b.Proto, b.ProductVersion = ServiceVaultList, 0, 0
	return b
}

func TestVaultViewScopedPG(t *testing.T) {
	f, b, _ := marketFixture(t)
	ctx := t.Context()
	o := vaultOrder(b)
	root := vaultObject(t, f, f.victimID, "mainland", 0, 912)
	inner := vaultObject(t, f, 0, "", root, 912)
	child := vaultObject(t, f, 0, "", inner, 911)
	other := vaultObject(t, f, f.victimID, "island", 0, 911)
	vaultObject(t, f, f.killerCharID, "mainland", 0, 911)
	if _, err := f.pool.Exec(ctx, "UPDATE item_instances SET revision=7 WHERE id=$1", child); err != nil {
		t.Fatal(err)
	}
	v, err := f.st.LoadVault(ctx, o)
	if err != nil || v.Owner != f.victimID || v.Region != "mainland" || len(v.Roots) != 1 || len(v.Contents) != 2 || v.Roots[0].ID != root || v.Roots[0].Slot != "vault" {
		t.Fatal(v, err)
	}
	if v.Contents[0].Item.ID != inner || v.Contents[1].Item.ID != child || v.Contents[1].ParentID != inner || v.Contents[1].RootID != root || v.Contents[1].Item.Revision != 7 {
		t.Fatal(v)
	}
	for _, bad := range []int64{inner, child, other, -1, 0} {
		if _, ok := v.Tree(bad); ok {
			t.Fatal(bad)
		}
	}
	tree, ok := v.Tree(root)
	if !ok || len(tree.Contents) != 2 || tree.Root.ID != root {
		t.Fatal(tree)
	}
	witness := tree.Witnesses()
	if len(witness) != 2 || witness[1] != (ItemWitness{ID: child, ParentID: inner, RootID: root, ExpectedRevision: 7}) {
		t.Fatal(witness)
	}
	o.Scope = "island"
	if _, err = f.st.LoadVault(ctx, o); !errors.Is(err, ErrInvalidService) {
		t.Fatal(err)
	}
	o.ServiceID, o.Version = 2, 5
	v, err = f.st.LoadVault(ctx, o)
	if err != nil || v.Region != "island" || len(v.Roots) != 1 || v.Roots[0].ID != other || len(v.Contents) != 0 {
		t.Fatal(v, err)
	}
	if _, err = f.st.LoadVault(ctx, b); !errors.Is(err, ErrInvalidService) {
		t.Fatal(err)
	}
}

func TestVaultLimitIncludesDescendantsPG(t *testing.T) {
	f, b, _ := marketFixture(t)
	ctx := t.Context()
	o := vaultOrder(b)
	root := vaultObject(t, f, f.victimID, "mainland", 0, 912)
	if _, err := f.pool.Exec(ctx, `WITH tree AS (
 INSERT INTO item_instances(proto,qty,hits,enchants) SELECT 911,1,1,'{}' FROM generate_series(1,127) RETURNING id)
 INSERT INTO item_locations(item_id,kind,container_item_id,slot) SELECT id,4,$1,'pack' FROM tree`, root); err != nil {
		t.Fatal(err)
	}
	if v, err := f.st.LoadVault(ctx, o); err != nil || len(v.Contents) != 127 {
		t.Fatal(len(v.Contents), err)
	}
	vaultObject(t, f, 0, "", root, 911)
	if _, err := f.st.LoadVault(ctx, o); !errors.Is(err, ErrVaultFull) {
		t.Fatal(err)
	}
}
