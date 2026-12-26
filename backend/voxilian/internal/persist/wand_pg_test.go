package persist

import (
	"encoding/json"
	"testing"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestCommittedMagicItemsPG(t *testing.T) {
	g := playCasterPG(t, nil, []store.NewCharacterItem{
		{ProtoID: 1, Qty: 1, Hits: 187, Slot: "hand"},
		{ProtoID: 4209, Qty: 1, Hits: 2, Slot: "pack"},
		{ProtoID: 4207, Qty: 1, Hits: 1, Slot: "pack"},
		{ProtoID: 4108, Qty: 2, Slot: "pack"},
		{ProtoID: 4215, Qty: 1, Hits: 1, Slot: "pack"},
	})
	v := testDeathVitals(t)
	v.HP = 10
	raw, _ := json.Marshal(v)
	if _, err := g.pool.Exec(g.ctx, "UPDATE characters SET vitals=$2,flags=$3 WHERE id=$1", g.cid, raw, sim.FlagOutlaw|sim.FlagPKEnabled); err != nil {
		t.Fatal(err)
	}
	boot := g.reload(t)
	mace, identify, heal, scroll, staff := boot.Durable.Items[0], boot.Durable.Items[1], boot.Durable.Items[2], boot.Durable.Items[3], boot.Durable.Items[4]
	for n := int32(1); n >= 0; n-- {
		if err := g.p.UseWand(g.ctx, sim.WandAction{Actor: g.id, Item: identify.ID, Gear: mace.ID}); err != nil {
			t.Fatal(err)
		}
		boot = g.reload(t)
		if len(boot.Durable.Items) != 4+int(n) || n == 1 && (boot.Durable.Items[1].ID != identify.ID || boot.Durable.Items[1].Hits != 1) || boot.Durable.Items[0].Hits != 187 {
			t.Fatal(n, boot.Durable.Items)
		}
	}
	if err := g.p.UseWand(g.ctx, sim.WandAction{Actor: g.id, Item: identify.ID, Gear: mace.ID}); err == nil {
		t.Fatal("retired wand")
	}
	if err := g.p.UseItem(g.ctx, g.id, heal.ID, false); err != nil {
		t.Fatal(err)
	}
	live := g.step(t, 0)
	if live.Status.Vitals.HP != 12 || live.Status.Vitals.Mana != v.Mana || live.Status.Vitals.Vigor != v.Vigor {
		t.Fatal(live.Status)
	}
	boot = g.reload(t)
	if it := boot.Durable.Items[1]; it.ID != heal.ID || it.Hits != 0 {
		t.Fatal(it)
	}
	if err := g.p.UseItem(g.ctx, g.id, heal.ID, false); err == nil {
		t.Fatal("reused spent special")
	}
	if err := g.p.UseItem(g.ctx, g.id, scroll.ID, false); err != nil {
		t.Fatal(err)
	}
	boot = g.reload(t)
	if it := boot.Durable.Items[2]; it.ID != scroll.ID || it.Qty != 1 || boot.Vitals.Stomach != 0 {
		t.Fatal(it, boot.Vitals)
	}
	if err := g.p.UseItem(g.ctx, g.id, staff.ID, false); err != nil {
		t.Fatal(err)
	}
	boot = g.reload(t)
	if it := boot.Durable.Items[3]; it.ID != staff.ID || it.Hits != 0 || boot.Vitals.Mana != v.Mana || len(boot.Durable.Spells) > 0 {
		t.Fatal(it, boot.Vitals)
	}
	var edits, retired, consumed int
	err := g.pool.QueryRow(g.ctx, `SELECT
 count(*) FILTER(WHERE kind=21),
 count(*) FILTER(WHERE kind=22 AND item_id=$1 AND qty=-1),
 count(*) FILTER(WHERE kind=1 AND item_id=$2 AND qty=-1)
 FROM ledger WHERE actor_character_id=$3`, identify.ID, scroll.ID, g.cid).Scan(&edits, &retired, &consumed)
	if err != nil || edits != 3 || retired != 1 || consumed != 1 {
		t.Fatal(err, edits, retired, consumed)
	}
}
