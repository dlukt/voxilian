package sim

import (
	"fmt"
	"strings"
	"testing"
)

func TestIdentifyAndRevealDiscoveries(t *testing.T) {
	for _, tc := range []struct {
		effect   string
		id       uint16
		strength int
		removed  bool
	}{{"identify", 80, 0, false}, {"reveal", 81, 20, true}, {"reveal", 81, 21, false}} {
		var tr Transfer
		var notices []string
		var trained int
		practice := testTraining(func(PlayerChange) bool { return false })
		practice.Lookup = func(ref AbilityRef) (AbilityProfile, bool) { trained++; return AbilityProfile{}, false }
		e, p, _ := gearFixture(t, EngineDeps{Progression: practice, Notice: func(_ EntityID, s string) { notices = append(notices, s) }, AutomaticTransfers: func(r Transfer) bool { tr = r; return true }}, equipmentSpell(tc.effect, tc.id))
		initial := fmt.Sprintf(`{"hit":9,"damage":3,"private":987654321012345678,"curse":{"power":1,"until":500},"artifice":{"kind":"accuracy","power":%d,"until":900}}`, tc.strength)
		p.durable.Items[0].Enchants = []byte(initial)
		payEquipment(t, e, p, 1, tc.id)
		if tc.id == 80 {
			if tr.ID != 0 || string(p.durable.Items[0].Enchants) != initial {
				t.Fatal("identify changed item")
			}
		} else {
			if len(notices) != 0 || len(tr.Moves) != 1 || trained != 0 {
				t.Fatal(tr.Moves, notices, trained)
			}
			if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(p.durable.Items[0].Enchants), "artifice") == tc.removed {
				t.Fatal(string(p.durable.Items[0].Enchants))
			}
			if !strings.Contains(string(p.durable.Items[0].Enchants), "987654321012345678") {
				t.Fatal("lost unrelated metadata")
			}
			if trained == 0 {
				t.Fatal("no practice on discovery")
			}
			steps(t, e, 40)
			trained = 0
			tr = Transfer{}
			payEquipment(t, e, p, 1, tc.id)
			if tr.ID != 0 || trained != 0 {
				t.Fatal("practiced same discovery", tr, trained)
			}
		}
		if len(notices) == 0 || !strings.Contains(notices[0], "hit +9") || !strings.Contains(notices[0], "cursed") || strings.Contains(notices[0], "98765") {
			t.Fatal(notices)
		}
	}
}
func TestShroudAndFalseDescription(t *testing.T) {
	var tr Transfer
	now := int64(100)
	e, p, _ := gearFixture(t, EngineDeps{DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now }}, AutomaticTransfers: func(r Transfer) bool { tr = r; return true }}, equipmentSpell("artifice", 84), equipmentSpell("shroud", 82), equipmentSpell("curse_weapon", 85), equipmentSpell("mend", 13))
	initial, _ := e.loadout(p)
	for _, spell := range []uint16{84, 82} {
		payEquipment(t, e, p, 1, spell)
		if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		steps(t, e, 40)
	}
	if l, err := e.loadout(p); err != nil || l.hitMod != initial.hitMod || l.damageBonus != initial.damageBonus {
		t.Fatal(l, err)
	}
	if _, err := e.BeginCastItem(p.id, 1, 85); err == nil {
		t.Fatal("cursed through shroud")
	}
	steps(t, e, 40)
	payEquipment(t, e, p, 1, 13)
	if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.gearEffect(p.durable.Items[0], "shroud"); !ok {
		t.Fatal("Mend stripped shroud")
	}
	now += 15 * 3600
	steps(t, e, 40)
	payEquipment(t, e, p, 1, 85)
	if data := string(tr.Moves[0].Item.Enchants); strings.Contains(data, "shroud") || strings.Contains(data, "artifice") {
		t.Fatal(data)
	}
}
