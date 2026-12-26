package sim

import (
	"encoding/json"
	"testing"
)

func TestDistillPrivateRecipe(t *testing.T) {
	for _, tc := range []struct {
		name string
		roll uint64
		ok   bool
	}{
		{"success", 80, true}, {"roll-equal", 79, false}, {"unknown", 99, false}, {"unlearned", 99, false}, {"missing", 99, false}, {"timeout", 99, false}, {"abort", 99, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tr Transfer
			var notices []string
			deps := EngineDeps{RNG: &scriptRNG{vals: []uint64{0, tc.roll, 24}}, Notice: func(_ EntityID, s string) { notices = append(notices, s) }, PotionRecipe: func(s string) (int32, uint16, bool) { return 4004, 40, s == "Cure disease" }, AutomaticTransfers: func(r Transfer) bool { tr = r; return true }}
			distill := SpellProfile{ID: 159, School: 6, Level: 3, Target: "self", Effect: "distill", Mana: 4, CastMS: 30000}
			target := SpellProfile{ID: 40, School: 1, Level: 2, Target: "player", Effect: "cure_disease", Reagents: []ReagentCost{{ProtoID: 4, Qty: 2}}}
			e, a, b := spellPair(t, deps, distill, target)
			p, _ := e.registry.lookup(a)
			p.durable.Items = []PlayerInventoryItemState{reagentStack(8, 4, 6), reagentStack(6, 4, 7)}
			if tc.name == "missing" {
				p.durable.Items[0].Qty = 4
			}
			if tc.name == "unlearned" {
				p.durable.Spells = p.durable.Spells[:1]
			}
			plan, err := e.BeginCast(a, a, 159)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil || len(notices) != 1 || p.trance == nil {
				t.Fatal(err, notices)
			}
			if tc.name == "timeout" {
				steps(t, e, 599)
				if p.trance == nil {
					t.Fatal("early timeout")
				}
				e.Step()
			} else {
				text := "Cure disease"
				if tc.name == "unknown" {
					text = "Mace"
				}
				speech := ChatRequest{Speaker: ChatViewer{Entity: a}, Channel: ChatSpeech, Text: text, Viewers: []ChatViewer{{Entity: b}}}
				if audience, err := speech.apply(e); err != nil || len(audience) != 0 {
					t.Fatal(audience, err)
				}
			}
			if (tr.ID != 0) != tc.ok || p.trance != nil || len(p.durable.Items) != 2 || p.durable.Items[1].Qty != 7 {
				t.Fatal(tc, p.trance, tr.Moves)
			}
			if !tc.ok {
				return
			}
			if len(tr.Moves) != 3 || tr.Moves[0].Item.ID != 6 || tr.Moves[0].Qty != 7 || tr.Moves[1].Qty != 5 || tr.Moves[2].Item.ProtoID != 4004 {
				t.Fatal(tr.Moves)
			}
			var attrs map[string]any
			if err := json.Unmarshal(tr.Moves[2].Item.Enchants, &attrs); err != nil || attrs["maker"] != float64(1) || attrs["labelled"] != true || attrs["skill"] != float64(80) || attrs["potency"] != float64(58) {
				t.Fatal(attrs, err)
			}
			if tc.name == "abort" {
				if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeAborted); err != nil || len(p.durable.Items) != 2 || p.durable.Items[1].Qty != 7 || p.vitals.Mana >= 20 {
					t.Fatal(p.durable, err)
				}
				return
			}
			if err := e.FinishTransfer(TransferReceipt{ID: tr.ID, Created: []int64{10}}, ChangeCommitted); err != nil || len(p.durable.Items) != 2 || p.durable.Items[0].Qty != 1 || p.durable.Items[1].ID != 10 {
				t.Fatal(p.durable, err)
			}
		})
	}
}
