package content

import (
	"fmt"
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/sim"
)

var weaponTags = map[string]sim.ResistanceTag{
	"weapon": sim.ResistWeaponAll, "mundane": sim.ResistWeaponNonMagic, "magic": sim.ResistWeaponMagic,
	"hit": sim.ResistWeaponHit, "bludgeon": sim.ResistWeaponBludgeon, "pierce": sim.ResistWeaponPierce,
	"thrust": sim.ResistWeaponThrust, "slash": sim.ResistWeaponSlash, "whip": sim.ResistWeaponWhip,
	"claw": sim.ResistWeaponClaw, "bite": sim.ResistWeaponBite, "sting": sim.ResistWeaponSting,
	"acid_weapon": sim.ResistWeaponAcid, "unarmed": sim.ResistWeaponUnarmed, "punch": sim.ResistWeaponPunch,
	"kick": sim.ResistWeaponKick, "nerudite": sim.ResistWeaponNerudite, "silver": sim.ResistWeaponSilver,
}
var spellTags = map[string]sim.ResistanceTag{
	"spell": sim.ResistSpellAll, "fire": sim.ResistSpellFire, "shock": sim.ResistSpellShock,
	"cold": sim.ResistSpellCold, "holy": sim.ResistSpellHoly, "unholy": sim.ResistSpellUnholy,
	"acid": sim.ResistSpellAcid, "quake": sim.ResistSpellQuake, "hunter": sim.ResistSpellHunterSword,
}

func resistances(values map[string]int) ([]sim.ResistanceEntry, error) {
	var entries []sim.ResistanceEntry
	for _, key := range slices.Sorted(maps.Keys(values)) {
		tag, magic := spellTags[key]
		if !magic {
			tag = weaponTags[key]
		}
		if tag == 0 || values[key] < -1000 || values[key] > 1000 {
			return nil, fmt.Errorf("invalid resistance %q", key)
		}
		entries = append(entries, sim.ResistanceEntry{IsSpell: magic, Tag: tag, Value: values[key]})
	}
	return entries, nil
}
func (i item) validateEquipment() error {
	if _, err := resistances(i.Resists); err != nil {
		return err
	}
	if i.Reduction < 0 || i.Reduction > 1000 || i.Defense < -1000 || i.Defense > 1000 || i.SpellMod < -100 || i.SpellMod > 100 || i.Range < 0 || i.Range > 100 {
		return fmt.Errorf("invalid modifiers")
	}
	switch i.Kind {
	case "weapon":
		if i.Slot != "hand" || (i.Proficiency == 456 && i.Range == 0) {
			return fmt.Errorf("invalid weapon slot or range")
		}
	case "shield":
		if i.Slot != "offhand" {
			return fmt.Errorf("invalid shield slot")
		}
	case "armor":
		if !slices.Contains([]string{"chest", "head", "legs", "feet", "neck", "ring", "hands", "back"}, i.Slot) {
			return fmt.Errorf("invalid armor slot")
		}
	default:
		if i.Slot != "" {
			return fmt.Errorf("unexpected equipment slot")
		}
	}
	return nil
}

// Equipment returns a detached value including its own resistance slice.
func (c *Catalog) Equipment(protoID int32) (sim.Equipment, bool) {
	if protoID <= 0 || protoID > 65535 {
		return sim.Equipment{}, false
	}
	row := c.items[uint16(protoID)]
	var kind sim.EquipmentKind
	switch row.Kind {
	case "weapon":
		kind = sim.EquipWeapon
	case "shield":
		kind = sim.EquipShield
	case "armor":
		kind = sim.EquipArmor
	default:
		return sim.Equipment{}, false
	}
	entries, _ := resistances(row.Resists)
	return sim.Equipment{
		Kind: kind, Slot: row.Slot, Family: sim.WeaponFamily(row.Family), Quality: sim.WeaponQuality(row.Quality),
		Proficiency: row.Proficiency, Ranged: row.Proficiency == 456, Range: min(row.Range, 96),
		Defense: row.Defense, Reduction: row.Reduction, SpellMod: row.SpellMod,
		AlwaysReduce: row.Record.Key == "soldier_shield", ReagentRing: row.Record.Key == "reagent_ring", Resists: entries,
	}, true
}
