package sim

import (
	"cmp"
	"encoding/json"
	"slices"
)

type EquipmentKind uint8

const (
	EquipWeapon EquipmentKind = iota + 1
	EquipArmor
	EquipShield
	EquipAmmo
)

type Ammunition uint8

const (
	Arrow Ammunition = iota + 1
	Bolt
)

// Equipment is resolved from the immutable, verified prototype registry.
// Instance bonuses are read from the owner's actual equipped item.
type Equipment struct {
	Heat                         int
	Ammo                         Ammunition
	HitMod, DamageMod, Min, Max  int
	InitialHits                  int32
	Attack                       DamageSignature
	NoDamage                     bool
	NoBlock                      bool
	ReagentRing                  bool
	Kind                         EquipmentKind
	Slot                         string
	Family                       WeaponFamily
	Quality                      WeaponQuality
	Proficiency                  uint16
	Ranged                       bool
	Range                        int
	Defense, Reduction, SpellMod int
	AlwaysReduce                 bool
	Resists                      []ResistanceEntry
}
type EquipmentResolver func(protoID int32) (Equipment, bool)

type bonuses struct {
	Inheritance string          `json:"inheritance"`
	Curse       json.RawMessage `json:"curse"`
	Dedication  json.RawMessage `json:"dedication"`
	MaxHits     int32           `json:"max_hits"`
	Hit         int             `json:"hit"`
	Damage      int             `json:"damage"`
}
type loadout struct {
	inheritance                                string
	dedication                                 string
	form                                       *MobProfile
	heat                                       int
	gort, umbrella                             int
	ammoItem                                   PlayerInventoryItemState
	ammo                                       Equipment
	weaponItem                                 PlayerInventoryItemState
	ringID                                     int64
	armed, shield                              bool
	weapon                                     Equipment
	hitMod, damageBonus, shieldBonus, spellMod int
	defense                                    []DefenseModifier
	resists                                    []ResistanceEntry
}

func (e *Engine) loadout(p *entity) (loadout, error) {
	var result loadout
	result.form = p.morph(e.CurrentTick())
	if result.form != nil {
		result.resists = append(result.resists, result.form.Resists...)
	}
	var worn []PlayerInventoryItemState
	jig := e.jigAt(p)
	for _, item := range p.durable.Items {
		if result.form != nil && item.ProtoID != 2406 {
			continue
		}
		if jig != nil && jig.source != p.id && (item.Slot == "hand" || item.Slot == "offhand") {
			continue
		}
		if item.Slot != "" && item.Slot != "pack" && !e.expired(item) {
			worn = append(worn, item)
		}
	}
	slices.SortFunc(worn, func(a, b PlayerInventoryItemState) int { return cmp.Compare(a.ID, b.ID) })
	seen := make(map[string]bool, len(worn))
	var shield DefenseModifier
	for _, item := range worn {
		if e.equipment == nil || seen[item.Slot] || item.Qty < 1 {
			return loadout{}, ErrActionDenied
		}
		gear, ok := e.equipment(item.ProtoID)
		if !ok || gear.Slot != item.Slot || gear.Reduction < 0 {
			return loadout{}, ErrActionDenied
		}
		seen[item.Slot] = true
		if gear.ReagentRing && gear.Slot == "ring" {
			result.ringID = item.ID
		} else if item.Qty != 1 && gear.Kind != EquipAmmo {
			return loadout{}, ErrActionDenied
		}
		switch gear.Kind {
		case EquipAmmo:
			if item.Slot != "quiver" || gear.Ammo == 0 {
				return loadout{}, ErrActionDenied
			}
			result.ammoItem, result.ammo = item, gear
		case EquipWeapon:
			result.weaponItem = item
			if result.armed {
				return loadout{}, ErrActionDenied
			}
			var enchant bonuses
			if err := json.Unmarshal(item.Enchants, &enchant); err != nil {
				return loadout{}, ErrActionDenied
			}
			if !gear.Ranged {
				switch enchant.Inheritance {
				case "vampirism", "blinding", "paralysis":
					result.inheritance = enchant.Inheritance
				}
			}
			if len(enchant.Curse) > 0 {
				if value, ok := activeAttribute(enchant.Curse, e.equipmentNow()); ok {
					if value.Power > 9 {
						return loadout{}, ErrActionDenied
					}
					enchant.Hit -= 2 * [...]int{50, 0, 100, 50, 0, 100, 50, 150, 100, 0}[value.Power]
					enchant.Damage -= 2 * [...]int{0, 1, 0, 1, 2, 1, 2, 0, 2, 3}[value.Power]
				}
			}
			if len(enchant.Dedication) > 0 {
				if value, ok := activeAttribute(enchant.Dedication, e.equipmentNow()); ok {
					result.dedication = value.Kind
				}
			}
			if enchant.MaxHits > 0 && enchant.MaxHits < gear.InitialHits {
				gear.InitialHits = enchant.MaxHits
			}
			if gear.Ranged {
				if gear.InitialHits < 1 || item.Hits < 0 || gear.Ammo == 0 || gear.HitMod < 0 || gear.HitMod > 1000 {
					return loadout{}, ErrActionDenied
				}
				durability := min(item.Hits, gear.InitialHits)
				result.hitMod += enchant.Hit + int(int64(gear.HitMod)*int64(durability)/int64(gear.InitialHits))
			} else {
				hit, err := WeaponHitModifier(gear.Family, gear.Quality, enchant.Hit)
				if err != nil {
					return loadout{}, err
				}
				family, _ := WeaponFamilyStatsOf(gear.Family)
				quality, _ := WeaponQualityModsOf(gear.Quality)
				if gear.Range == 0 {
					gear.Range = family.Range + quality.RangeMod
				}
				result.hitMod += hit
				result.spellMod += family.SpellMod + quality.SpellMod
			}
			if gear.Range < 1 || gear.Range > 96 {
				return loadout{}, ErrActionDenied
			}
			result.armed = true
			result.weapon = gear
			result.damageBonus += enchant.Damage
		case EquipArmor:
			if gear.Heat < 0 || gear.Heat > 255 || gear.Heat != 0 && gear.Slot != "chest" {
				return loadout{}, ErrActionDenied
			}
			result.heat += gear.Heat
			result.hitMod += gear.HitMod
			result.damageBonus += gear.DamageMod
			result.defense = append(result.defense, DefenseModifier{DefensePower: gear.Defense, DamageReduce: gear.Reduction})
		case EquipShield:
			if gear.NoBlock {
				continue
			}
			if result.shield {
				return loadout{}, ErrActionDenied
			}
			result.shield = true
			result.shieldBonus = gear.Defense
			shield = DefenseModifier{DamageReduce: gear.Reduction, RequiresBlock: !gear.AlwaysReduce}
		default:
			return loadout{}, ErrActionDenied
		}
		result.resists = append(result.resists, gear.Resists...)
		result.spellMod += gear.SpellMod
	}
	if result.shield {
		result.defense = append(result.defense, shield)
	}
	if len(p.conditions) != 0 {
		result.addWards(p, e.CurrentTick())
	}
	return result, nil
}

func (l loadout) defenseRating(p *entity, canParry bool) (int, error) {
	cap := DefenseCapability{HasWeapon: l.armed && !l.weapon.Ranged && p.touch == nil, ParryCostOK: true, AttackCanParry: canParry, HasShield: l.shield, BlockCostOK: true, AttackCanBlock: true, DodgeCostOK: true, AttackCanDodge: true}
	parry, err := ResolveParryComponent(p.skill(402), cap)
	if err != nil {
		return 0, err
	}
	block, err := ResolveBlockComponent(p.skill(404), l.shieldBonus, cap)
	if err != nil {
		return 0, err
	}
	dodge, err := ResolveDodgeComponent(p.skill(401), cap)
	if err != nil {
		return 0, err
	}
	mods, err := ResolveDefensePowerModifier(l.defense)
	if err != nil {
		return 0, err
	}
	if l.form != nil {
		return l.form.formRating(mods)
	}
	return PlayerDefense(PlayerDefenseInput{Parry: parry, Block: block, Dodge: dodge, Agility: p.combat.Agility, BaseMaxHP: p.vitals.BaseMaxHP, ExtraMods: mods})
}

func (p *entity) victim() VictimSnapshot {
	return VictimSnapshot{HP: p.vitals.HP, BaseMaxHP: p.vitals.BaseMaxHP, Outlaw: p.durable.Flags&FlagOutlaw != 0, Murderer: p.durable.Flags&FlagMurderer != 0}
}

func (l loadout) mitigate(rng RNG, source, p *entity, damage int, sig DamageSignature) (int, BlockOutcome, error) {
	var block BlockOutcome
	if sig.Weapon != 0 && l.shield {
		roll, err := RollBlock(rng, p.skill(404), p.combat.Agility, l.shieldBonus)
		if err != nil {
			return 0, block, err
		}
		block = roll
	}
	class := ClassifyDamageClass(sig.Weapon, sig.Spell)
	after, err := ApplyDefenseModifiers(rng, damage, class, l.defense, block.Succeeded)
	if err != nil {
		return 0, block, err
	}
	adjusted, err := l.magicalReduction(rng, source, after.FinalDamage, class)
	if err != nil {
		return 0, block, err
	}
	resisted, err := ApplyResistance(adjusted, ResolveResistance(l.resists, sig))
	if err != nil {
		return 0, block, err
	}
	final, err := ApplyPlayerDamageCaps(resisted, p.victim(), false)
	return final, block, err
}

// Compose a new signature for each blow. In particular a paid shot
// uses its captured ammunition and the weapon's current enchantment.
func (l loadout) signature(fallback ResistanceTag) DamageSignature {
	sig := l.weapon.Attack
	if l.weapon.Ranged {
		sig = l.ammo.Attack
	} else if sig == (DamageSignature{}) {
		sig.Weapon = uint32(fallback)
	}
	switch l.dedication {
	case "enchant_weapon":
		sig.Weapon = sig.Weapon&^uint32(ResistWeaponNonMagic) | uint32(ResistWeaponMagic)
	case "holy_weapon":
		sig.Spell |= uint32(ResistSpellHoly)
	case "unholy_weapon":
		sig.Spell |= uint32(ResistSpellUnholy)
	}
	return sig
}
