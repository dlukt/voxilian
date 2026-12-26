// Package content validates the versioned Voxilian catalog and exposes
// immutable creation and gameplay lookups. Source files are never read
// from the owner loop.
package content

import (
	"slices"
	"strings"

	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/sim"
)

type record struct {
	ID      uint16
	Key     string
	Version int32
}
type ability struct {
	Record    record `yaml:",inline"`
	School    int16
	Level     uint8
	Exertion  int32
	Requisite string
	Chance    int
	Offered   bool
	Initial   int16
}

type spell struct {
	Target     string
	Drain      int
	DrainMS    int `yaml:"drain_ms"`
	Hinders    int
	FocusBonus *int    `yaml:"focus_bonus"`
	Ability    ability `yaml:",inline"`
	Mana       int32
	CastMS     int32 `yaml:"cast_ms"`
	MinHP      int32 `yaml:"min_hp"`
	Outlaw     bool
	Harmful    bool
	Reagents   map[uint16]uint16
	Effect     string
	Min, Max   int
	Range      int
	Duration   int
	Damage     string
}
type item struct {
	Heat                         *armorHeat
	UseSpell                     uint16 `yaml:"use_spell"`
	Combat                       *combatModifiers
	Bulk                         uint16
	Range                        int
	Record                       record `yaml:",inline"`
	Kind                         string
	Slot                         string
	Family                       int
	Quality                      int
	Proficiency                  uint16
	Hits                         int32
	Nutrition, Filling, Mana     int
	Defense, Reduction, SpellMod int
	Resists                      map[string]int
	School                       int
}

type listing struct {
	ID, Item uint16
	Price    uint32
	Qty      uint16
}
type drop struct {
	CoinsByLevel bool `yaml:"coins_by_level" json:",omitempty"`
	Item         uint16
	Min, Max     uint16
	Chance       int
}
type spawn struct {
	X, Y, Z                int
	Radius, Count, Respawn int
}
type mob struct {
	Exposures         []sim.Exposure
	Bank, Vault       string
	MinDamage         int    `yaml:"min_damage"`
	MaxDamage         int    `yaml:"max_damage"`
	EnchantChance     int    `yaml:"enchant_chance"`
	EnchantStrength   int    `yaml:"enchant_strength"`
	Record            record `yaml:",inline"`
	Level, Difficulty int16
	Karma             int32
	Role              string
	Attack            string
	Flags             []string
	Mana              int
	Spells            map[uint16]int
	Resists           map[string]int
	LootTID           string `yaml:"loot_tid"`
	Loot              []drop
	Listings          []listing
	Skills, Teach     []uint16
	Spawns            []spawn
}

type creation struct {
	Hometown          string
	Spawn             []int64 `yaml:"spawn_mm"`
	FreeSpell         uint16  `yaml:"free_spell"`
	Mace, Coins       uint16
	Blocked, Reserved []string
}
type file struct {
	Format   int
	Creation *creation
	Spells   []spell
	Skills   []ability
	Items    []item
	Mobs     []mob
}

// Catalog is constructed once, then shared by reference. No maps,
// slices or pointers in a gameplay result alias mutable registry data.
type Catalog struct {
	potions   map[string]uint16
	equipment map[uint16]sim.Equipment
	spells    map[uint16]spell
	skills    map[uint16]ability
	items     map[uint16]item
	mobs      map[uint16]mob
	creation  creation
	policy    character.NamePolicy
}

var _ character.Content = (*Catalog)(nil)

func (a ability) spec() character.AbilitySpec {
	return character.AbilitySpec{ID: a.Record.ID, Level: a.Level, InitialAbility: a.Initial, School: a.School, Offered: a.Offered}
}
func (c *Catalog) Spell(id uint16) (character.AbilitySpec, bool) {
	row, ok := c.spells[id]
	return row.Ability.spec(), ok
}
func (c *Catalog) Skill(id uint16) (character.AbilitySpec, bool) {
	row, ok := c.skills[id]
	return row.spec(), ok
}

func (c *Catalog) Starter() character.StarterProfile {
	p := c.creation
	mace := c.items[p.Mace]
	blink, _ := c.Spell(p.FreeSpell)
	return character.StarterProfile{Spells: []character.AbilitySpec{blink},
		Items: []character.StarterItem{
			{ProtoID: int32(p.Mace), Qty: 1, Hits: mace.Hits, Slot: mace.Slot},
			{ProtoID: int32(p.Coins), Qty: 500, Slot: "pack"},
		},
		Hometown: p.Hometown, PosX: p.Spawn[0], PosY: p.Spawn[1], PosZ: p.Spawn[2],
	}
}
func (c *Catalog) NamePolicy() character.NamePolicy { return c.policy }
func (c *Catalog) Food(id int32) (sim.Food, bool) {
	if id < 1 || id > 65535 {
		return sim.Food{}, false
	}
	row, ok := c.items[uint16(id)]
	if !ok || (row.Kind != "food" && (row.Kind != "reagent" || row.Nutrition+row.Mana == 0)) {
		return sim.Food{}, false
	}
	return sim.Food{Nutrition: row.Nutrition, Filling: row.Filling, Mana: row.Mana}, true
}

type Counts struct{ Spells, Skills, Items, Mobs, Listings int }

func (c *Catalog) Counts() Counts {
	n := Counts{Spells: len(c.spells), Skills: len(c.skills), Items: len(c.items), Mobs: len(c.mobs)}
	for _, m := range c.mobs {
		n.Listings += len(m.Listings)
	}
	return n
}

// The index is the persisted item_protos.kind value. Append only.
var kinds = []string{"currency", "weapon", "armor", "shield", "ammo", "reagent", "food", "potion", "container", "misc"}

func (i item) kindID() int16 { return int16(slices.Index(kinds, i.Kind)) }

// Container resolves immutable prototype metadata for the owner.
func (c *Catalog) Container(id int32) bool {
	return id > 0 && id <= 65535 && c.items[uint16(id)].Kind == "container"
}

// Commerce resolves all merchandise metadata from the same immutable
// versioned source as character creation and the vendor's roster.
func (c *Catalog) Commerce() sim.Commerce {
	prices := make(map[uint16]uint32)
	for _, vendor := range c.mobs {
		for _, l := range vendor.Listings {
			unit := max(1, l.Price/uint32(l.Qty))
			if old := prices[l.Item]; old == 0 || unit < old {
				prices[l.Item] = unit
			}
		}
	}
	return sim.Commerce{Coins: int32(c.creation.Coins), Product: func(id int32) (sim.Product, bool) {
		if id <= 0 || id > 65535 {
			return sim.Product{}, false
		}
		it, ok := c.items[uint16(id)]
		if !ok {
			return sim.Product{}, false
		}
		price := prices[uint16(id)]
		if it.Kind == "currency" {
			price = 1
		} else if price == 0 {
			price = max(10, uint32(it.Bulk))
		}
		return sim.Product{UnitPrice: price, Currency: it.Kind == "currency", Version: it.Record.Version, Hits: it.Hits, Bulk: max(1, it.Bulk)}, true
	}}
}

// ItemSpell resolves a validated recipe for a spell-bearing consumable.
// Permanent school-forgetting potions have a separate, exclusive policy.
func (c *Catalog) ItemSpell(proto int32) (sim.SpellProfile, bool) {
	if proto < 1 || proto > 65535 {
		return sim.SpellProfile{}, false
	}
	return c.CastProfile(c.items[uint16(proto)].UseSpell)
}

// PotionRecipe resolves only learnable spells linked to a single
// validated potion. No user-provided number can name a prototype.
func (c *Catalog) PotionRecipe(name string) (proto int32, spellID uint16, ok bool) {
	key := strings.ToLower(strings.Join(strings.Fields(name), "_"))
	id, ok := c.potions[key]
	if !ok {
		return 0, 0, false
	}
	return int32(id), c.items[id].UseSpell, true
}
