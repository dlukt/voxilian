package persist

import (
	"encoding/json"
	"testing"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestGearCirclePG(t *testing.T) {
	for _, tc := range []struct {
		label       string
		spell       uint16
		karma       int32
		ticks       int
		ingredients []store.NewCharacterItem
	}{
		{"bond", 145, 100, 21000, []store.NewCharacterItem{{ProtoID: 1004, Qty: 50, Slot: "pack"}, {ProtoID: 1011, Qty: 1, Slot: "pack"}, {ProtoID: 1015, Qty: 50, Slot: "pack"}}},
		{"blood_inheritance", 146, -100, 11000, []store.NewCharacterItem{{ProtoID: 1008, Qty: 2, Slot: "pack"}, {ProtoID: 1014, Qty: 1, Slot: "pack"}, {ProtoID: 1021, Qty: 2, Slot: "pack"}}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			items := append([]store.NewCharacterItem{{ProtoID: 1, Qty: 1, Hits: 200, Slot: "pack"}, {ProtoID: 3103, Qty: 1, Slot: "pack"}}, tc.ingredients...)
			g := playCasterPG(t, []uint16{tc.spell}, items)
			// Supply a large mana pool to sustain all three real channels
			// through the complete threshold without altering the clock rate.
			v := testDeathVitals(t)
			v.HP, v.MaxHP, v.BaseMaxHP, v.MaxMana, v.Mana, v.Vigor = 100, 100, 100, 200, 200, 200
			raw, _ := json.Marshal(v)
			if _, err := g.pool.Exec(g.ctx, "UPDATE characters SET karma=$2,vitals=$3 WHERE id=$1", g.cid, tc.karma, raw); err != nil {
				t.Fatal(err)
			}
			before := g.reload(t)
			weapon, prism := before.Durable.Items[0], before.Durable.Items[1]
			if err := g.p.MoveItem(g.ctx, sim.ItemAction{Kind: sim.DropItem, Actor: g.id, Item: prism.ID, Qty: 1}); err != nil {
				t.Fatal(err)
			}
			if err := g.p.CastItem(g.ctx, g.id, weapon.ID, tc.spell); err != nil {
				t.Fatal(err)
			}
			first := g.step(t, 410)
			if len(first.Durable.Items) != 1 || first.Status.Vitals.Mana >= 200 {
				t.Fatal(first)
			}
			var recipient sim.EntityID
			var recipientCID int64
			for _, name := range []string{"Spruce", "Thistle"} {
				acct, err := g.p.store.EnsureAccount(g.ctx, name, nil)
				if err != nil {
					t.Fatal(err)
				}
				cid, err := g.p.store.CreateCharacter(g.ctx, store.NewCharacter{AccountID: acct, Name: name, Hometown: "Saltwind", PosX: 1000, Might: 25, Agility: 25, Intellect: 25, Aim: 25, Stamina: 25, Mysticism: 25, Face: []byte("{}"), Vitals: raw, Karma: tc.karma, Advancement: []byte("{}"), Items: tc.ingredients, Spells: []store.NewCharacterAbility{{ID: int32(tc.spell), Ability: 80}}})
				if err != nil {
					t.Fatal(err)
				}
				boot, err := g.p.LoadPlayerBootstrap(g.ctx, cid)
				if err != nil {
					t.Fatal(err)
				}
				helper, err := g.e.EnqueueAddPlayerEntityWithRecovery(g.ctx, boot)
				if err != nil {
					t.Fatal(err)
				}
				if err = g.p.Cast(g.ctx, helper.ID, 0, tc.spell); err != nil {
					t.Fatal(err)
				}
				recipient, recipientCID = helper.ID, cid
			}
			after := g.step(t, tc.ticks)
			type properties struct {
				Bond        bool
				Inheritance string
			}
			var msg properties
			if len(after.Durable.Items) != 1 || json.Unmarshal(after.Durable.Items[0].Enchants, &msg) != nil || msg.Bond != (tc.spell == 145) || (msg.Inheritance == "vampirism") != (tc.spell == 146) {
				t.Fatal(after)
			}
			if err := g.e.EnqueueSetGifts(g.ctx, recipient, true); err != nil {
				t.Fatal(err)
			}
			if err := g.p.MoveItem(g.ctx, sim.ItemAction{Kind: sim.GiveItem, Actor: g.id, Target: recipient, Item: weapon.ID, Qty: 1}); err != nil {
				t.Fatal(err)
			}
			if err := g.e.EnqueueRemoveEntity(g.ctx, recipient); err != nil {
				t.Fatal(err)
			}
			if err := g.p.Release(g.ctx, recipientCID); err != nil {
				t.Fatal(err)
			}
			recovered, err := g.p.LoadPlayerBootstrap(g.ctx, recipientCID)
			if err != nil || len(recovered.Durable.Items) != 1 {
				t.Fatal(err, recovered.Durable)
			}
			item := recovered.Durable.Items[0]
			var stored properties
			if item.ID != weapon.ID || item.Hits != weapon.Hits || json.Unmarshal(item.Enchants, &stored) != nil || msg != stored {
				t.Fatal(item)
			}
			var edits, ingredients, payers int
			if err = g.pool.QueryRow(g.ctx, "SELECT count(*) FILTER(WHERE kind=21),count(*) FILTER(WHERE qty<0),count(DISTINCT actor_character_id) FILTER(WHERE qty<0) FROM ledger").Scan(&edits, &ingredients, &payers); err != nil || edits != 1 || ingredients != 9 || payers != 3 {
				t.Fatal(err, edits, ingredients, payers)
			}
		})
	}
}
