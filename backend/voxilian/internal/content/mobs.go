package content

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

var mobTraits = map[string]sim.MobTraits{
	"aggressive": sim.MobAggressive, "flee": sim.MobFlee, "switch": sim.MobSwitch, "regroup": sim.MobRegroup,
	"immobile": sim.MobImmobile, "wizard_killer": sim.MobWizardKiller, "hyperaggro": sim.MobHyperAggro,
	"optimal_range": sim.MobOptimalRange, "karma_aggro": sim.MobKarmaAggro, "undead": sim.MobUndead,
	"no_advancement": sim.MobNoAdvancement, "illusion": sim.MobIllusion, "lawful": sim.MobLawful,
	"slow": sim.MobSlow, "fast": sim.MobFast, "incorporeal": sim.MobIncorporeal,
	"revenant":    sim.MobRevenant,
	"guard":       sim.MobGuard,
	"chief_spear": sim.MobChiefSpear, "ice_spear": sim.MobIceSpear, "rock": sim.MobRock,
	"lich": sim.MobLich, "king": sim.MobLupoggKing,
	"unsilenceable": sim.MobUnsilenceable,
	"web_immune":    sim.MobWebImmune,
	"morphable":     sim.MobMorphable,
}

func (c *Catalog) profile(m mob) (sim.MobProfile, error) {
	p := sim.MobProfile{Key: m.Record.Key, Exposures: slices.Clone(m.Exposures), Bank: m.Bank, Vault: m.Vault, Version: m.Record.Version, ID: m.Record.ID, Role: m.Role, Level: int(m.Level), Difficulty: int(m.Difficulty), Karma: int(m.Karma), Mana: m.Mana, MinDamage: m.MinDamage, MaxDamage: m.MaxDamage, LootTID: m.LootTID, EnchantChance: m.EnchantChance, EnchantStrength: m.EnchantStrength, Lessons: c.Lessons(m.Record.ID)}
	for _, name := range m.Flags {
		flag, ok := mobTraits[name]
		if !ok || p.Flags&flag != 0 {
			return p, fmt.Errorf("unknown or duplicate trait %q", name)
		}
		p.Flags |= flag
	}
	if m.Attack == "" {
		m.Attack = "hit"
	}
	var err error
	if p.Attack, err = attackSignature(m.Attack); err != nil {
		return p, err
	}
	if p.Resists, err = resistances(m.Resists); err != nil {
		return p, err
	}
	for _, id := range slices.Sorted(maps.Keys(m.Spells)) {
		p.Spells = append(p.Spells, sim.MobSpell{ID: id, Chance: m.Spells[id]})
	}
	for _, row := range m.Loot {
		it := c.items[row.Item]
		p.Loot = append(p.Loot, sim.LootEntry{CoinsByLevel: row.CoinsByLevel, Item: row.Item, Min: row.Min, Max: row.Max, Chance: row.Chance, Hits: it.Hits, Equipment: it.Kind == "weapon" || it.Kind == "armor" || it.Kind == "shield"})
	}
	for _, s := range m.Spawns {
		p.Spawns = append(p.Spawns, sim.SpawnDisc{Center: world.Vec3{X: float64(s.X), Y: float64(s.Y), Z: float64(s.Z)}, Radius: s.Radius, Count: s.Count, Respawn: s.Respawn})
	}
	for _, l := range m.Listings {
		p.Listings = append(p.Listings, sim.ShopListing{ID: l.ID, Item: l.Item, Qty: l.Qty, Price: l.Price})
	}
	slices.SortFunc(p.Listings, func(a, b sim.ShopListing) int { return cmp.Compare(a.ID, b.ID) })
	return p, p.Validate()
}

func (c *Catalog) validatePopulation() error {
	tids := make(map[string]mob)
	slots := 0
	for _, id := range slices.Sorted(maps.Keys(c.mobs)) {
		m := c.mobs[id]
		if _, err := c.profile(m); err != nil {
			return fmt.Errorf("mob %q: %w", m.Record.Key, err)
		}
		if m.LootTID != "" {
			if other, ok := tids[m.LootTID]; ok && (other.EnchantChance != m.EnchantChance || other.EnchantStrength != m.EnchantStrength || !slices.Equal(other.Loot, m.Loot)) {
				return fmt.Errorf("conflicting loot table %q", m.LootTID)
			}
			tids[m.LootTID] = m
		}
		for _, s := range m.Spawns {
			slots += s.Count
			if slots > sim.MaxPopulation {
				return fmt.Errorf("too many population slots: %d", slots)
			}
		}
	}
	return nil
}

// Mobs returns a fresh, ID-ordered projection of the validated source.
func (c *Catalog) Mobs() []sim.MobProfile {
	out := make([]sim.MobProfile, 0, len(c.mobs))
	for _, id := range slices.Sorted(maps.Keys(c.mobs)) {
		p, _ := c.profile(c.mobs[id])
		out = append(out, p)
	}
	return out
}
