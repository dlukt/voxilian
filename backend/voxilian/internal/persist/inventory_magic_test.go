package persist

import (
	"encoding/json"
	"testing"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestInventoryMagicSettlementPG(t *testing.T) {
	for _, tc := range []struct {
		name   string
		spell  uint16
		kind   int16
		victim store.NewCharacterItem
		qty    int
		stacks int
	}{
		{"remove", 31, 8, store.NewCharacterItem{ProtoID: 1, Qty: 1, Hits: 200, Slot: "hand", Enchants: []byte(`{"curse":{"until":50000,"power":3}}`)}, 1, 1},
		{"brittle", 58, 21, store.NewCharacterItem{ProtoID: 1, Qty: 1, Hits: 200, Slot: "hand"}, 1, 1},
		{"shatter", 57, 22, store.NewCharacterItem{ProtoID: 2, Qty: 100, Slot: "pack"}, -10, 1},
		{"swap", 55, 23, store.NewCharacterItem{ProtoID: 1, Qty: 1, Hits: 175, Slot: "hand"}, 8, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var items []store.NewCharacterItem
			switch tc.spell {
			case 31:
				items = []store.NewCharacterItem{{ProtoID: 1007, Qty: 1, Slot: "pack"}}
			case 58:
				items = []store.NewCharacterItem{{ProtoID: 1013, Qty: 3, Slot: "pack"}, {ProtoID: 1016, Qty: 2, Slot: "pack"}}
			case 57:
				items = []store.NewCharacterItem{{ProtoID: 1016, Qty: 3, Slot: "pack"}, {ProtoID: 1018, Qty: 3, Slot: "pack"}}
			case 55:
				items = []store.NewCharacterItem{{ProtoID: 1003, Qty: 1, Slot: "pack"}, {ProtoID: 1016, Qty: 1, Slot: "pack"}, {ProtoID: 1026, Qty: 1, Slot: "pack"}, {ProtoID: 3, Qty: 7, Slot: "pack"}}
			}
			g := playCasterPG(t, []uint16{tc.spell}, items)
			v := testDeathVitals(t)
			v.HP, v.MaxHP, v.BaseMaxHP, v.MaxMana, v.Mana = 50, 50, 50, 100, 100
			raw, _ := json.Marshal(v)
			karma := 60
			if tc.spell == 55 {
				karma = -60
			}
			if _, err := g.pool.Exec(g.ctx, "UPDATE characters SET karma=$2,vitals=$3 WHERE id=$1", g.cid, karma, raw); err != nil {
				t.Fatal(err)
			}
			caster := g.reload(t)
			acct, err := g.p.store.EnsureAccount(g.ctx, "recipient", nil)
			if err != nil {
				t.Fatal(err)
			}
			cid, err := g.p.store.CreateCharacter(g.ctx, store.NewCharacter{AccountID: acct, Name: "Eider", Hometown: "Saltwind", PosX: 1000, Flags: sim.FlagOutlaw, Might: 25, Agility: 25, Intellect: 25, Aim: 25, Stamina: 25, Mysticism: 25, Face: []byte("{}"), Vitals: raw, Advancement: []byte("{}"), Items: []store.NewCharacterItem{tc.victim}})
			if err != nil {
				t.Fatal(err)
			}
			peer, err := g.p.LoadPlayerBootstrap(g.ctx, cid)
			if err != nil {
				t.Fatal(err)
			}
			b, err := g.e.EnqueueAddPlayerEntityWithRecovery(g.ctx, peer)
			if err != nil {
				t.Fatal(err)
			}
			if err = g.p.Cast(g.ctx, g.id, b.ID, tc.spell); err != nil {
				t.Fatal(err)
			}
			g.step(t, 180)
			if err = g.e.EnqueueRemoveEntity(g.ctx, b.ID); err != nil {
				t.Fatal(err)
			}
			if err = g.p.Release(g.ctx, cid); err != nil {
				t.Fatal(err)
			}
			after := g.reload(t)
			other, err := g.p.LoadPlayerBootstrap(g.ctx, cid)
			if err != nil || len(other.Durable.Items) != 1 || after.Vitals.Mana >= 100 {
				t.Fatal(err, other.Durable, after.Vitals)
			}
			it := other.Durable.Items[0]
			if tc.spell != 55 && it.ID != peer.Durable.Items[0].ID {
				t.Fatal(it)
			}
			switch tc.spell {
			case 31:
				if it.Slot != "pack" || string(it.Enchants) != string(peer.Durable.Items[0].Enchants) {
					t.Fatal(it)
				}
			case 58:
				if it.Slot != "hand" || it.Hits != 189 {
					t.Fatal(it)
				}
			case 57:
				if it.Qty != 90 {
					t.Fatal(it)
				}
			case 55:
				if len(after.Durable.Items) != 1 || it.ID != caster.Durable.Items[3].ID || it.Qty != 7 || after.Durable.Items[0].ID != peer.Durable.Items[0].ID || after.Durable.Items[0].Slot != "pack" || after.Durable.Items[0].Hits != 175 {
					t.Fatal(it, after.Durable.Items)
				}
			}
			var count, qty, linked int
			err = g.pool.QueryRow(g.ctx, "SELECT count(*),coalesce(sum(qty),0),count(cpty_character_id) FROM ledger WHERE kind=$1", tc.kind).Scan(&count, &qty, &linked)
			if err != nil || count != tc.stacks || qty != tc.qty || tc.spell != 31 && linked != count {
				t.Fatal(count, qty, linked, err)
			}
		})
	}
}
