package content

import (
	"fmt"
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/sim"
	"gopkg.in/yaml.v3"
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

type armorHeat uint8

func (h *armorHeat) UnmarshalYAML(n *yaml.Node) error {
	if n.ShortTag() != "!!int" {
		return fmt.Errorf("heat must be an integer")
	}
	return n.Decode((*uint8)(h))
}

func (c *Catalog) cacheEquipment(i item) error {
	heat := 0
	if i.Heat != nil {
		if i.Kind != "armor" || i.Slot != "chest" {
			return fmt.Errorf("heat requires chest armor")
		}
		heat = int(*i.Heat)
	}
	entries, err := resistances(i.Resists)
	if err != nil {
		return err
	}
	if i.Reduction < 0 || i.Reduction > 1000 || i.Defense < -1000 || i.Defense > 1000 || i.SpellMod < -100 || i.SpellMod > 100 || i.Range < 0 || i.Range > 100 {
		return fmt.Errorf("invalid modifiers")
	}
	var kind sim.EquipmentKind
	switch i.Kind {
	case "weapon":
		kind = sim.EquipWeapon
		if i.Slot != "hand" || (i.Proficiency == 456 && i.Range == 0) {
			return fmt.Errorf("invalid weapon slot or range")
		}
	case "ammo":
		kind = sim.EquipAmmo
		if i.Slot != "quiver" || i.Range != 0 || i.Proficiency != 0 || i.SpellMod != 0 || i.Defense != 0 || i.Reduction != 0 || len(i.Resists) > 0 {
			return fmt.Errorf("invalid ammunition slot or modifiers")
		}
	case "shield":
		kind = sim.EquipShield
		if i.Slot != "offhand" {
			return fmt.Errorf("invalid shield slot")
		}
	case "armor":
		kind = sim.EquipArmor
		if !slices.Contains([]string{"chest", "head", "legs", "feet", "neck", "ring", "hands", "back"}, i.Slot) {
			return fmt.Errorf("invalid armor slot")
		}
	default:
		if i.Slot != "" || i.Combat != nil {
			return fmt.Errorf("unexpected equipment slot")
		}
		return nil
	}
	eq := sim.Equipment{Heat: heat, InitialHits: i.Hits,
		Kind: kind, Slot: i.Slot, Family: sim.WeaponFamily(i.Family), Quality: sim.WeaponQuality(i.Quality),
		Proficiency: i.Proficiency, Ranged: i.Proficiency == 456, Range: min(i.Range, 96),
		Defense: i.Defense, Reduction: i.Reduction, SpellMod: i.SpellMod,
		AlwaysReduce: slices.Contains([]string{"soldier_shield", "duke_shield", "princess_shield", "rebel_shield"}, i.Record.Key),
		NoBlock:      i.Record.Key == "torch",
		ReagentRing:  i.Record.Key == "reagent_ring",
		Resists:      entries,
	}
	if err := i.Combat.project(&eq); err != nil {
		return err
	}
	if c.equipment == nil {
		c.equipment = make(map[uint16]sim.Equipment)
	}
	c.equipment[i.Record.ID] = eq
	return nil
}

// Equipment returns a detached value including its own resistance slice.
func (c *Catalog) Equipment(protoID int32) (sim.Equipment, bool) {
	if protoID <= 0 || protoID > 65535 {
		return sim.Equipment{}, false
	}
	eq, ok := c.equipment[uint16(protoID)]
	eq.Resists = slices.Clone(eq.Resists)
	return eq, ok
}
