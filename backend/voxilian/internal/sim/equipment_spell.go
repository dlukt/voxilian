package sim

import (
	"encoding/json"

	"github.com/dlukt/voxilian/internal/world"
)

// Rebuilt at release. The validated target never aliases the owner's
// inventory, and unrecognized instance keys survive an edit exactly.
type equipmentTarget struct {
	now     int64
	item    PlayerInventoryItemState
	gear    Equipment
	attrs   map[string]json.RawMessage
	maximum int32
}

func (e *Engine) equipmentTarget(a *entity, c *pendingCast) (*equipmentTarget, error) {
	if c.item <= 0 || c.spell.Target != "equipment" || c.spell.Harmful || c.target != a.id || e.equipment == nil || e.automaticTransfers == nil ||
		e.collision.VolumeFlagsAt(a.position)&world.NoMagic != 0 || e.magicBlocked(a, c.power) {
		return nil, ErrActionDenied
	}
	v := a.view()
	it := v.direct(c.item)
	if it == nil || it.Qty != 1 || e.expired(*it) {
		return nil, ErrActionDenied
	}
	gear, ok := e.equipment(it.ProtoID)
	if !ok || gear.Kind < EquipWeapon || gear.Kind > EquipShield || it.Slot != "pack" && it.Slot != gear.Slot {
		return nil, ErrActionDenied
	}
	t := &equipmentTarget{now: e.equipmentNow(), item: *it, gear: gear, maximum: gear.InitialHits}
	if json.Unmarshal(it.Enchants, &t.attrs) != nil || t.attrs == nil {
		return nil, ErrActionDenied
	}
	if data, ok := t.attrs["max_hits"]; ok {
		if json.Unmarshal(data, &t.maximum) != nil || t.maximum < 1 || t.maximum > gear.InitialHits {
			return nil, ErrActionDenied
		}
	}
	if t.now >= 0 {
		for _, key := range [...]string{"glow", "dedication", "curse"} {
			if _, ok := activeAttribute(t.attrs[key], t.now); !ok {
				delete(t.attrs, key)
			}
		}
	}
	switch c.spell.Effect {
	case "enchant_weapon", "holy_weapon", "unholy_weapon":
		if !t.enchantable() || gear.Kind != EquipWeapon || gear.Attack.Weapon&uint32(ResistWeaponMagic) != 0 || gear.Attack.Spell != 0 || t.attrs["dedication"] != nil {
			return nil, ErrActionDenied
		}
	case "curse_weapon":
		if !t.enchantable() || gear.Kind != EquipWeapon || t.attrs["curse"] != nil {
			return nil, ErrActionDenied
		}
	case "glow":
		if !t.enchantable() || t.gear.Kind != EquipWeapon || it.Hits <= 0 {
			return nil, ErrActionDenied
		}
		if c.glow == 0 {
			upper := 20 + c.power/3
			c.glow, _ = rollBounded(e.rng, upper/2, upper)
		}
		if old, ok := activeAttribute(t.attrs["glow"], t.now); ok && old.Power >= c.glow {
			return nil, ErrActionDenied
		}
	case "mend":
		if !t.canMend() {
			return nil, ErrActionDenied
		}
	default:
		return nil, ErrActionDenied
	}
	return t, nil
}

func (t *equipmentTarget) canMend() bool {
	if t.item.Hits <= 0 || t.item.Hits >= t.maximum {
		return false
	}
	switch t.item.ProtoID {
	case 2008, 2013, 2322, 2406, 2407, 2408, 2409, 2410:
		return false
	}
	switch t.gear.Slot {
	case "hand", "hands", "head", "offhand", "chest":
		return true
	}
	return false
}

func (e *Engine) castEquipment(a *entity, c *pendingCast) error {
	t := c.equipment
	switch c.spell.Effect {
	case "curse_weapon":
		strength, _ := rollBounded(e.rng, c.power/20, c.power/10)
		extra, _ := rollBounded(e.rng, 1, 3600)
		seconds := min(25, max(1, (c.power+1)/4))*3600 + extra
		if err := t.setEffect("curse", itemEffect{Power: strength}, seconds); err != nil {
			return err
		}
	case "enchant_weapon", "holy_weapon", "unholy_weapon":
		if err := t.setEffect("dedication", itemEffect{Kind: c.spell.Effect, Power: c.power}, e.enchantmentSeconds(c.power)); err != nil {
			return err
		}
	case "glow":
		if err := t.setEffect("glow", itemEffect{Power: c.glow}, e.enchantmentSeconds(c.power)); err != nil {
			return err
		}
	case "mend":
		t.item.Hits = int32(int64(t.maximum) * int64(min(95, 75+c.power/5)) / 100)
		t.attrs["max_hits"], _ = json.Marshal(t.item.Hits)
	default:
		return ErrActionDenied
	}
	data, err := json.Marshal(t.attrs)
	if err != nil {
		return err
	}
	t.item.Enchants = data
	plan := e.spellItems(a, a)
	if err := plan.modify(0, t.item); err != nil {
		return err
	}
	return e.beginSpellTransfer(a, c, plan)
}
