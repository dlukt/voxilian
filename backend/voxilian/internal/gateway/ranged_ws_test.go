package gateway

import (
	"testing"

	"github.com/dlukt/voxilian/internal/persist"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/jackc/pgx/v5"
)

func TestRangedQuiverWebSocketPG(t *testing.T) {
	g := newPairGameWithEquipment(t, false, func(a *store.NewCharacter) {
		a.Items[0] = store.NewCharacterItem{ProtoID: 2101, Qty: 1, Hits: 200, Slot: "hand"}
		a.Items = append(a.Items, store.NewCharacterItem{ProtoID: 2201, Qty: 2, Slot: "pack"})
	})
	arrows := lastItems(t, g.attacker)[2201]
	if arrows.Qty != 2 {
		t.Fatal(arrows)
	}
	before := g.saver.TrackedCount()
	fire := proto.Attack{Target: g.target}
	sendIntent(t, g.left, 103, 1, fire.Encode)
	expectDenial(t, g.attacker, 1, proto.ErrorCodeActionDenied)
	sendIntent(t, g.left, 105, 2, proto.Use{Kind: proto.UseKindItem, ID: arrows.Item}.Encode)
	eventually(t, "quiver equipped", func() bool { return g.attacker.count(211) == 2 })
	if it := lastItems(t, g.attacker)[2201]; it.Slot != "quiver" || it.Qty != 2 {
		t.Fatal(it)
	}
	g.advance()
	sendIntent(t, g.left, 103, 3, fire.Encode)
	eventually(t, "first shot", func() bool { return g.attacker.count(211) == 3 && g.victim.count(210) == 1 })
	if it := lastItems(t, g.attacker)[2201]; it.Item != arrows.Item || it.Qty != 1 || it.Slot != "quiver" {
		t.Fatal(it)
	}
	ctx := t.Context()
	v, err := persist.LoadPlayerBootstrap(ctx, g.st, g.a)
	if err != nil {
		t.Fatal(err)
	}
	var item int64
	for _, i := range v.Durable.Items {
		if i.ProtoID == 2201 && i.Slot == "quiver" && i.Qty == 1 {
			item = i.ID
		}
	}
	if item == 0 {
		t.Fatal("missing durable last arrow")
	}
	g.advance()
	sendIntent(t, g.left, 103, 4, fire.Encode)
	eventually(t, "last shot", func() bool { return g.attacker.count(206) == 1 && g.victim.count(210) == 2 })
	if g.saver.TrackedCount() != before-1 {
		t.Fatal("spent quiver still tracked")
	}
	sendIntent(t, g.left, 105, 5, proto.Use{Kind: proto.UseKindItem, ID: arrows.Item}.Encode)
	expectDenial(t, g.attacker, 2, proto.ErrorCodeInvalidHandle)
	g.advance()
	sendIntent(t, g.left, 103, 6, fire.Encode)
	expectDenial(t, g.attacker, 3, proto.ErrorCodeActionDenied)
	v, err = persist.LoadPlayerBootstrap(ctx, g.st, g.a)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range v.Durable.Items {
		if it.ID == item {
			t.Fatal("spent arrows returned")
		}
	}
	db, err := pgx.Connect(ctx, g.dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	var qty, count int
	if err = db.QueryRow(ctx, `SELECT sum(qty), count(*) FROM ledger WHERE item_id=$1 AND actor_character_id=$2 AND kind=$3`, item, g.a, store.LedgerConsumption).Scan(&qty, &count); err != nil || qty != -2 || count != 2 {
		t.Fatal(qty, count, err)
	}
	if g.victim.count(210) != 2 || g.victim.count(211) != 1 || g.victim.count(206) != 0 {
		t.Fatal("extra effect or leaked inventory")
	}
}
