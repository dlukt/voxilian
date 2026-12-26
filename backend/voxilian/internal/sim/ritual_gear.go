package sim

import (
	"encoding/json"
	"math"
)

func (it PlayerInventoryItemState) bonded() bool {
	if len(it.Enchants) <= 2 {
		return false
	}
	var flags struct {
		Bond bool `json:"bond"`
	}
	return json.Unmarshal(it.Enchants, &flags) == nil && flags.Bond
}

func (t *equipmentTarget) ritualReady(key string) bool {
	if !t.enchantable() || t.item.madeUntil() != 0 {
		return false
	}
	switch key {
	case "bond":
		return t.attrs["bond"] == nil
	case "blood_inheritance":
		return t.gear.Kind == EquipWeapon && !t.gear.Ranged && len(t.attrs) == 0
	}
	return false
}

func (t *equipmentTarget) applyRitual(key string, rng RNG) error {
	if !t.ritualReady(key) {
		return ErrActionDenied
	}
	if key == "bond" {
		t.attrs["bond"] = json.RawMessage("true")
		return nil
	}
	roll, err := rollBounded(rng, 1, 10)
	if err != nil {
		return err
	}
	if roll <= 3 {
		kind := [...]string{"", "vampirism", "blinding", "paralysis"}[roll]
		t.attrs["inheritance"], _ = json.Marshal(kind)
	} else {
		// Use the same curse representation, lock and penalty table as
		// Curse Weapon, with no expiry within the UTC timestamp range.
		t.attrs["curse"], _ = json.Marshal(itemEffect{Power: inheritancePower(t.item.ProtoID, rng), Until: math.MaxInt64})
	}
	return nil
}

func inheritancePower(proto int32, rng RNG) int {
	n := 1
	switch proto {
	case 1, 2004:
		n = 3
	case 2001, 2002:
		n = 2
	}
	best := 0
	for range n {
		roll, _ := RollD100(rng)
		best = max(best, roll)
	}
	for power, limit := range [...]int{19, 36, 51, 64, 75, 84, 91, 96, 99, 100} {
		if best < limit {
			return power
		}
	}
	return 0
}
