package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestEquippedAttackAndDefenseModifiers(t *testing.T) {
	lookup := func(proto int32) (Equipment, bool) {
		switch proto {
		case 5:
			return Equipment{Slot: "hands", Kind: EquipArmor, HitMod: 20, DamageMod: 1, Defense: 15}, true
		case 6:
			return Equipment{Slot: "offhand", Kind: EquipShield, NoBlock: true}, true
		case 7:
			return Equipment{Slot: "hand", Kind: EquipWeapon, Proficiency: 451, NoDamage: true}, true
		case 8:
			return Equipment{Slot: "hand", Kind: EquipWeapon, Proficiency: 451, Quality: WeaponQualityNormal, Family: WeaponThrust, Attack: DamageSignature{Weapon: uint32(ResistWeaponSlash)}}, true
		case 9:
			return Equipment{Slot: "chest", Kind: EquipArmor, Resists: []ResistanceEntry{{Tag: ResistWeaponSlash, Value: 100}}}, true
		}
		return testEquipment(proto)
	}
	for _, hand := range []int64{7, 8} {
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Equipment: lookup})
		a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{gearItem(5, "hands"), gearItem(6, "offhand"), gearItem(hand, "hand")}})
		b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{Flags: FlagOutlaw, Items: []PlayerInventoryItemState{gearItem(9, "chest")}})
		p, _ := e.combatPlayer(a)
		l, err := e.loadout(p)
		if err != nil || l.shield || l.damageBonus != 1 {
			t.Fatal(l, err)
		}
		out, err := e.PlayerAttack(a, b)
		if hand == 7 {
			if !errors.Is(err, ErrActionDenied) {
				t.Fatal("quest weapon attack", out, err)
			}
		} else if err != nil || l.hitMod != 145 || !out.Hit.Landed || out.Raw <= 0 || out.Applied > 1 {
			t.Fatal("wrong signature or bonuses", out, l, err)
		}
	}
}
