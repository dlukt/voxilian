package store

import (
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/store/gen"
)

func TestContainedTreeFollowsRootPG(t *testing.T) {
	f := newDeathFixture(t)
	ctx := t.Context()
	add := func(id int64) int64 {
		it, _, err := createItemWithLocation(ctx, f.pool, gen.InsertItemInstanceParams{Proto: 910, Qty: 7, Hits: 10, Enchants: []byte(`{"hit":2}`)}, NewItemLocation{Kind: 4, ContainerItemID: int8(id), Slot: pgText("pack")})
		if err != nil {
			t.Fatal(err)
		}
		return it.ID
	}
	parent := add(f.itemA)
	child := add(parent)
	if _, err := f.pool.Exec(ctx, "UPDATE item_instances SET revision=7 WHERE id=$1", child); err != nil {
		t.Fatal(err)
	}
	rec, err := f.st.LoadPlayerBootstrapRecovery(ctx, f.victimID)
	if err != nil || len(rec.Items) != 2 || len(rec.Contents) != 2 || rec.Contents[0].ParentID != f.itemA || rec.Contents[0].Item.ID != parent || rec.Contents[1].RootID != f.itemA || rec.Contents[1].ParentID != parent || rec.Contents[1].Item.Revision != 7 || rec.Contents[1].Item.Qty != 7 {
		t.Fatal(rec, err)
	}
	other, err := f.st.LoadPlayerBootstrapRecovery(ctx, f.killerCharID)
	if err != nil || len(other.Contents) != 0 {
		t.Fatal(other, err)
	}
	if _, err := f.st.SaveItemSnapshot(ctx, f.deathGroundItem(f.itemA, 0)); err != nil {
		t.Fatal(err)
	}
	rec, err = f.st.LoadPlayerBootstrapRecovery(ctx, f.victimID)
	if err != nil || len(rec.Contents) > 0 {
		t.Fatal(rec, err)
	}
	g, err := f.st.LoadGround(ctx, nil, time.Now())
	if err != nil || len(g.Items) != 1 || len(g.Items[0].Contents) != 2 || g.Items[0].Contents[1].Item.ID != child {
		t.Fatal(g, err)
	}
	wrong := GroundPosition{X: 1}
	g, err = f.st.LoadGround(ctx, &wrong, time.Now())
	if err != nil || len(g.Items) > 0 {
		t.Fatal(g, err)
	}
	for range 15 {
		child = add(child)
	}
	g, err = f.st.LoadGround(ctx, nil, time.Now())
	if err == nil || len(g.Items) != 0 {
		t.Fatal("overdeep tree leaked", g)
	}
}
