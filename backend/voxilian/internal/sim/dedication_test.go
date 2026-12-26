package sim

import "testing"

func TestWeaponDedicationAndExpiry(t *testing.T) {
	for _, tc := range []struct {
		key  string
		id   uint16
		kind ResistanceTag
	}{
		{"enchant_weapon", 61, ResistWeaponMagic}, {"holy_weapon", 60, ResistSpellHoly}, {"unholy_weapon", 59, ResistSpellUnholy},
	} {
		for _, ranged := range []bool{false, true} {
			now := int64(100)
			var tr Transfer
			deps := EngineDeps{DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now }}, AutomaticTransfers: func(r Transfer) bool { tr = r; return true }}
			if ranged {
				deps.Equipment = rangedEquipment
			}
			e, p, _ := gearFixture(t, deps, equipmentSpell(tc.key, tc.id))
			if ranged {
				p.durable.Items = []PlayerInventoryItemState{gearItem(10, "hand"), gearItem(13, "quiver")}
			}
			initial, _ := e.loadout(p)
			original := initial.signature(ResistWeaponBludgeon)
			id := p.durable.Items[0].ID
			plan := payEquipment(t, e, p, id, tc.id)
			if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
				t.Fatal(err)
			}
			want := original
			if tc.id == 61 {
				want.Weapon = want.Weapon&^uint32(ResistWeaponNonMagic) | uint32(ResistWeaponMagic)
			} else {
				want.Spell |= uint32(tc.kind)
			}
			if l, err := e.loadout(p); err != nil || l.signature(ResistWeaponBludgeon) != want {
				t.Fatal(tc, ranged, l.signature(ResistWeaponBludgeon), want, err)
			}
			if got, _ := e.equipment(p.durable.Items[0].ProtoID); got.Attack != initial.weapon.Attack {
				t.Fatal("mutated prototype")
			}
			steps(t, e, 40)
			if _, err := e.BeginCastItem(p.id, id, tc.id); err == nil {
				t.Fatal("stacked dedication")
			}
			now += int64((plan.Power/3 + 1) * 3600)
			if l, err := e.loadout(p); err != nil || l.signature(ResistWeaponBludgeon) != original {
				t.Fatal(tc, ranged, l, err)
			}
		}
	}
}
func TestIntrinsicElementBlocksAllDedications(t *testing.T) {
	for _, sig := range []DamageSignature{{Weapon: uint32(ResistWeaponMagic)}, {Spell: uint32(ResistSpellHoly)}} {
		e, p, _ := gearFixture(t, EngineDeps{Equipment: func(id int32) (Equipment, bool) { gear, ok := testEquipment(id); gear.Attack = sig; return gear, ok }, AutomaticTransfers: func(Transfer) bool { return false }}, equipmentSpell("unholy_weapon", 59))
		if _, err := e.BeginCastItem(p.id, 1, 59); err == nil {
			t.Fatal(sig)
		}
	}
}
