package content

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
	"gopkg.in/yaml.v3"
)

var keyPattern = regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$")

func readFile(path string) (file, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return file{}, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var f file
	if err := dec.Decode(&f); err != nil {
		return file{}, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return file{}, errors.New("expected exactly one YAML document")
	}
	if f.Format != 1 {
		return file{}, fmt.Errorf("unknown format %d", f.Format)
	}
	return f, nil
}

// Load reads each module once and then validates references against the
// complete set. File order does not determine the meaning of any ID.
func Load(dir string) (*Catalog, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	c := &Catalog{spells: make(map[uint16]spell), skills: make(map[uint16]ability), items: make(map[uint16]item), mobs: make(map[uint16]mob)}
	keys := make(map[string]bool)
	hasProfile := false
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		f, err := readFile(path)
		if err != nil {
			return nil, fmt.Errorf("content: %s: %w", path, err)
		}
		if f.Creation != nil {
			if hasProfile {
				return nil, fmt.Errorf("content: %s: duplicate creation profile", path)
			}
			c.creation = *f.Creation
			hasProfile = true
		}
		for _, s := range f.Spells {
			if err := add(path, "spell", keys, c.spells, s.Ability.Record, s); err != nil {
				return nil, err
			}
		}
		for _, s := range f.Skills {
			if err := add(path, "skill", keys, c.skills, s.Record, s); err != nil {
				return nil, err
			}
		}
		for _, i := range f.Items {
			if err := add(path, "item", keys, c.items, i.Record, i); err != nil {
				return nil, err
			}
		}
		for _, m := range f.Mobs {
			if err := add(path, "mob", keys, c.mobs, m.Record, m); err != nil {
				return nil, err
			}
		}
	}
	if !hasProfile {
		return nil, errors.New("content: missing creation profile")
	}
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("content: %w", err)
	}
	c.policy = character.NewNamePolicy(c.creation.Blocked, c.creation.Reserved)
	return c, nil
}

func add[T any](path, kind string, keys map[string]bool, rows map[uint16]T, r record, row T) error {
	_, dup := rows[r.ID]
	key := kind + "/" + r.Key
	if r.ID == 0 || r.Version < 1 || !keyPattern.MatchString(r.Key) || dup || keys[key] {
		return fmt.Errorf("content: %s: invalid or duplicate %s id=%d version=%d", path, key, r.ID, r.Version)
	}
	keys[key] = true
	rows[r.ID] = row
	return nil
}

func (a ability) valid(spell bool) bool {
	if spell && (a.School < 1 || a.School > 6) || !spell && a.School != 7 {
		return false
	}
	special := !spell && a.Level == 50 && (a.Record.ID == 422 && a.Exertion == 500 || a.Record.ID == 431 && a.Exertion == 2000)
	if a.Level < 1 || a.Level > 6 && (spell || a.Level != 50) || a.Exertion < 0 || a.Exertion > 100 && !special || a.Chance < 0 || a.Chance > 100 {
		return false
	}
	if a.Initial < 0 || a.Initial > 99 || a.Offered && (a.Level > 2 || a.Initial == 0) {
		return false
	}
	return slices.Contains([]string{"", "might", "intellect", "stamina", "agility", "mysticism", "aim"}, a.Requisite)
}

func (c *Catalog) validate() error {
	p := c.creation
	if strings.TrimSpace(p.Hometown) == "" || len(p.Spawn) != 3 {
		return errors.New("invalid hometown or spawn_mm")
	}
	if _, err := world.CellForPosition(world.Vec3{X: float64(p.Spawn[0]) / 1000, Y: float64(p.Spawn[1]) / 1000, Z: float64(p.Spawn[2]) / 1000}); err != nil {
		return err
	}
	free := c.spells[p.FreeSpell]
	if free.Ability.Record.Key != "blink" || free.Ability.Offered || free.Ability.Initial == 0 || free.Effect != "blink" {
		return errors.New("invalid free spell")
	}
	mace, coins := c.items[p.Mace], c.items[p.Coins]
	if mace.Kind != "weapon" || mace.Record.Key != "mace" || mace.Slot != "hand" || coins.Record.Key != "coins" || coins.Kind != "currency" {
		return errors.New("invalid starter items")
	}
	for _, s := range c.spells {
		if s.Ability.Offered && !s.live() {
			return fmt.Errorf("spell %q: cannot offer an inactive spell", s.Ability.Record.Key)
		}
		if s.Ability.Record.ID == slitherbolt || !s.validParams() || !s.Ability.valid(true) || s.Mana < 0 || s.CastMS < 0 || s.MinHP < 0 || s.Min < 0 || s.Max < s.Min || s.Range < 0 || s.Duration < 0 || s.Duration > 86400 || s.Range > 96 || s.Max > 65535 || s.CastMS > 3600000 || (s.Damage != "" && spellTags[s.Damage] == 0) {
			return fmt.Errorf("invalid spell %q", s.Ability.Record.Key)
		}
		for id, qty := range s.Reagents {
			if qty == 0 || c.items[id].Kind != "reagent" {
				return fmt.Errorf("spell %q: invalid reagent %d", s.Ability.Record.Key, id)
			}
		}
	}
	for _, s := range c.skills {
		if !s.valid(false) {
			return fmt.Errorf("invalid skill %q", s.Record.Key)
		}
	}
	c.potions = make(map[string]uint16)
	for _, i := range c.items {
		if (i.Record.ID == sim.ManaCrystalID) != (i.Record.Key == "mana_crystal") || i.Record.ID == sim.ManaCrystalID && (i.Kind != "misc" || i.Hits != 0 || i.UseSpell != 0) {
			return errors.New("invalid or displaced mana crystal")
		}
		if i.Kind == "potion" && i.UseSpell != 0 {
			key := c.spells[i.UseSpell].Ability.Record.Key
			if key == "" || c.potions[key] != 0 {
				return fmt.Errorf("invalid or ambiguous potion recipe for spell %d", i.UseSpell)
			}
			c.potions[key] = i.Record.ID
		}
		if i.kindID() < 0 || len(i.Slot) > 1024 || i.Hits < 0 || i.Family < 0 || i.Family > 2 || i.Quality < 0 || i.Quality > 3 {
			return fmt.Errorf("invalid item %q", i.Record.Key)
		}
		if err := c.cacheEquipment(i); err != nil {
			return fmt.Errorf("item %q: %w", i.Record.Key, err)
		}
		if i.School < 0 || i.School > 7 || i.School != 0 && i.Kind != "potion" {
			return fmt.Errorf("invalid potion school %q", i.Record.Key)
		}
		if link, known := c.CastProfile(i.UseSpell); i.UseSpell != 0 && (!link.Executable() || i.School != 0 || (i.Kind != "potion" && i.Kind != "misc") || !known) {
			return fmt.Errorf("item %q: invalid spell effect", i.Record.Key)
		}
		edible := i.Kind == "food" || i.Kind == "reagent" && (i.Nutrition != 0 || i.Filling != 0 || i.Mana != 0)
		if edible && (i.Nutrition < 0 || i.Nutrition > 200 || i.Filling < 0 || i.Filling > 100 || i.Mana < 0 || i.Mana > 65535 || i.Nutrition+i.Mana == 0) {
			return fmt.Errorf("invalid food %q", i.Record.Key)
		}
		if i.Proficiency != 0 && c.skills[i.Proficiency].Record.ID == 0 {
			return fmt.Errorf("item %q: unknown proficiency", i.Record.Key)
		}
	}
	if err := c.validateAmmunition(); err != nil {
		return err
	}
	for _, m := range c.mobs {
		if err := c.validateMob(m); err != nil {
			return fmt.Errorf("mob %q: %w", m.Record.Key, err)
		}
	}
	return c.validatePopulation()
}

func (c *Catalog) validateMob(m mob) error {
	if _, err := resistances(m.Resists); err != nil {
		return err
	}
	if m.Level < 1 || m.Difficulty < 1 || m.Mana < 0 || !slices.Contains([]string{"", "hostile", "vendor", "banker", "priest", "trainer"}, m.Role) {
		return errors.New("invalid role, rating or mana")
	}
	if len(m.Listings) > 0 && m.Role != "vendor" {
		return errors.New("only vendors may have listings")
	}
	ids := make(map[uint16]bool)
	for _, l := range m.Listings {
		if l.Item == sim.ManaCrystalID || l.ID == 0 || ids[l.ID] || l.Qty == 0 || l.Price == 0 || c.items[l.Item].Record.ID == 0 || c.items[l.Item].Kind == "currency" {
			return fmt.Errorf("invalid listing %d", l.ID)
		}
		ids[l.ID] = true
	}
	for id, chance := range m.Spells {
		sp, known := c.CastProfile(id)
		cost, err := sp.MobManaCost()
		if chance < 1 || chance > 100 || !known || err != nil || cost > m.Mana {
			return fmt.Errorf("invalid cast %d", id)
		}
	}
	if (len(m.Teach) > 0 || len(m.Skills) > 0) && m.Role != "trainer" {
		return errors.New("only trainers may have lessons")
	}
	for _, id := range m.Teach {
		if c.spells[id].Ability.Record.ID == 0 {
			return fmt.Errorf("unknown spell %d", id)
		}
	}
	for _, id := range m.Skills {
		if c.skills[id].Record.ID == 0 {
			return fmt.Errorf("unknown skill %d", id)
		}
	}
	if m.Role == "trainer" {
		lessons := c.Lessons(m.Record.ID)
		if len(lessons) == 0 || len(lessons) > 1024 {
			return errors.New("invalid trainer roster size")
		}
		for _, ref := range lessons {
			id := ref.Listing()
			a, ok := c.Ability(ref)
			if id == 0 || ids[id] || !ok || a.Excluded || a.Requisite == "" {
				return errors.New("invalid trainer roster")
			}
			ids[id] = true
		}
	}
	if (m.LootTID == "") != (len(m.Loot) == 0) {
		return errors.New("loot requires a table name and entries")
	}
	for _, d := range m.Loot {
		if d.Item == sim.ManaCrystalID || c.items[d.Item].Record.ID == 0 || d.CoinsByLevel && d.Item != c.creation.Coins {
			return fmt.Errorf("invalid drop %d", d.Item)
		}
	}
	for _, s := range m.Spawns {
		if s.Radius < 0 || s.Radius > 96 || s.Count < 1 || s.Count > 256 || s.Respawn <= 0 {
			return errors.New("invalid spawn bounds")
		}
	}
	return nil
}
