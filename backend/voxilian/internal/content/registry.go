package content

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

// Only concrete validated scalar, map and slice types without custom
// marshalers are admitted here. Encoding failure is a programming error.
func payload(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	if bytes.Equal(b, []byte("null")) {
		return json.RawMessage("{}")
	}
	return b
}

func optional(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

type spellParams struct {
	Target                            string `json:",omitempty"`
	Drain, DrainMS, Hinders           int    `json:",omitempty"`
	FocusBonus                        *int   `json:",omitempty"`
	Key, Requisite, Effect, Damage    string
	Min, Max, Range, Duration, Chance int
	Offered                           bool
	Initial                           int16
	Creation                          *creation `json:",omitempty"`
}

type mobParams struct {
	Exposures                                            []sim.Exposure `json:",omitempty"`
	Bank, Vault                                          string         `json:",omitempty"`
	MinDamage, MaxDamage, EnchantChance, EnchantStrength int            `json:",omitempty"`
	Role, Attack                                         string
	Flags                                                []string
	Mana                                                 int
	Loot                                                 []drop
	Skills, Teach                                        []uint16
	Spawns                                               []spawn
}

// Sort keys to keep the transaction's lock order stable across writers.
// Fields with their own relational columns stay out of JSON payloads.
func (c *Catalog) batch() store.CatalogBatch {
	var b store.CatalogBatch
	for _, id := range slices.Sorted(maps.Keys(c.spells)) {
		s := c.spells[id]
		a := s.Ability
		params := spellParams{Target: s.Target, Drain: s.Drain, DrainMS: s.DrainMS, Hinders: s.Hinders, FocusBonus: s.FocusBonus, Key: a.Record.Key, Requisite: a.Requisite, Effect: s.Effect, Damage: s.Damage, Min: s.Min, Max: s.Max, Range: s.Range, Duration: s.Duration, Chance: a.Chance, Offered: a.Offered, Initial: a.Initial}
		if id == c.creation.FreeSpell {
			params.Creation = &c.creation
		}
		b.Spells = append(b.Spells, store.SpellProtoRecord{ID: int32(id), School: a.School, Level: int16(a.Level), Mana: s.Mana, Exertion: a.Exertion, CastMs: s.CastMS, MinHP: s.MinHP, Outlaw: s.Outlaw, Harmful: s.Harmful, Reagents: payload(s.Reagents), Params: payload(params), Version: a.Record.Version})
	}
	for _, id := range slices.Sorted(maps.Keys(c.skills)) {
		a := c.skills[id]
		params := struct {
			Key, Requisite string
			Chance         int
			Offered        bool
			Initial        int16
		}{a.Record.Key, a.Requisite, a.Chance, a.Offered, a.Initial}
		b.Skills = append(b.Skills, store.SkillProtoRecord{ID: int32(id), Division: a.School, Level: int16(a.Level), Exertion: a.Exertion, Params: payload(params), Version: a.Record.Version})
	}
	for _, id := range slices.Sorted(maps.Keys(c.items)) {
		i := c.items[id]
		params := struct {
			Heat                                                           *armorHeat       `json:",omitempty"`
			UseSpell                                                       uint16           `json:",omitempty"`
			Combat                                                         *combatModifiers `json:",omitempty"`
			Bulk                                                           uint16           `json:",omitempty"`
			Key                                                            string
			Family, Quality                                                int
			Proficiency                                                    uint16
			Hits                                                           int32
			Nutrition, Filling, Mana, Defense, Reduction, SpellMod, School int
			Resists                                                        map[string]int
			Range                                                          int `json:",omitempty"`
		}{i.Heat, i.UseSpell, i.Combat, i.Bulk, i.Record.Key, i.Family, i.Quality, i.Proficiency, i.Hits, i.Nutrition, i.Filling, i.Mana, i.Defense, i.Reduction, i.SpellMod, i.School, i.Resists, i.Range}
		b.Items = append(b.Items, store.ItemProtoRecord{ID: int32(id), Kind: i.kindID(), Slot: optional(i.Slot), Base: payload(params), Version: i.Record.Version})
	}
	for _, id := range slices.Sorted(maps.Keys(c.mobs)) {
		m := c.mobs[id]
		p := mobParams{Exposures: m.Exposures, Bank: m.Bank, Vault: m.Vault, MinDamage: m.MinDamage, MaxDamage: m.MaxDamage, EnchantChance: m.EnchantChance, EnchantStrength: m.EnchantStrength, Role: m.Role, Attack: m.Attack, Flags: m.Flags, Mana: m.Mana, Loot: m.Loot, Skills: m.Skills, Teach: m.Teach, Spawns: m.Spawns}
		r := store.MobProtoRecord{ID: int32(id), Key: m.Record.Key, Level: m.Level, Difficulty: m.Difficulty, Karma: m.Karma, Atk: payload(p), Resists: payload(m.Resists), Spells: payload(m.Spells), LootTID: optional(m.LootTID), Version: m.Record.Version}
		for _, l := range m.Listings {
			r.Listings = append(r.Listings, store.ShopListingRecord{Listing: int32(l.ID), ItemProto: int32(l.Item), Price: int64(l.Price), Qty: int32(l.Qty)})
		}
		slices.SortFunc(r.Listings, func(a, b store.ShopListingRecord) int { return int(a.Listing - b.Listing) })
		b.Mobs = append(b.Mobs, r)
	}
	return b
}

func (c *Catalog) Seed(ctx context.Context, st *store.PGStore, allowDowngrade bool) error {
	if err := st.UpsertCatalogBatch(ctx, c.batch(), allowDowngrade); err != nil {
		return err
	}
	return c.Verify(ctx, st)
}

func equalPayload(db string, source json.RawMessage) bool {
	var a, b any
	x, y := json.NewDecoder(strings.NewReader(db)), json.NewDecoder(bytes.NewReader(source))
	x.UseNumber()
	y.UseNumber()
	return x.Decode(&a) == nil && y.Decode(&b) == nil && reflect.DeepEqual(a, b)
}

// VerifyDeployment is the read-only serve preflight. Only load registry
// rows once the migration history matches the running binary.
func (c *Catalog) VerifyDeployment(ctx context.Context, st *store.PGStore) error {
	if err := st.VerifySchema(ctx); err != nil {
		return err
	}
	return c.Verify(ctx, st)
}

// Verify allows old IDs to remain in the database for persisted objects.
// Never expose anything absent from the current manifest for new grants.
func (c *Catalog) Verify(ctx context.Context, st *store.PGStore) error {
	r, err := st.LoadCatalogRegistry(ctx)
	if err != nil {
		return err
	}
	b := c.batch()
	for _, s := range b.Spells {
		v, ok := r.Spell(s.ID)
		if !ok || v.Version != s.Version || v.School != s.School || v.Level != s.Level || v.Mana != s.Mana || v.Exertion != s.Exertion || v.CastMs != s.CastMs || v.MinHP != s.MinHP || v.Outlaw != s.Outlaw || v.Harmful != s.Harmful || !equalPayload(v.Reagents, s.Reagents) || !equalPayload(v.Params, s.Params) {
			return fmt.Errorf("content: spell %d missing or mismatched", s.ID)
		}
	}
	for _, s := range b.Skills {
		v, ok := r.Skill(s.ID)
		if !ok || v.Version != s.Version || v.Division != s.Division || v.Level != s.Level || v.Exertion != s.Exertion || !equalPayload(v.Params, s.Params) {
			return fmt.Errorf("content: skill %d missing or mismatched", s.ID)
		}
	}
	for _, i := range b.Items {
		v, ok := r.Item(i.ID)
		if !ok || v.Version != i.Version || v.Kind != i.Kind || !reflect.DeepEqual(v.Slot, i.Slot) || !equalPayload(v.Base, i.Base) {
			return fmt.Errorf("content: item %d missing or mismatched", i.ID)
		}
	}
	for _, m := range b.Mobs {
		v, ok := r.Mob(m.ID)
		if !ok || v.Version != m.Version || v.Key != m.Key || v.Level != m.Level || v.Difficulty != m.Difficulty || v.Karma != m.Karma || !reflect.DeepEqual(v.LootTID, m.LootTID) || !equalPayload(v.Atk, m.Atk) || !equalPayload(v.Resists, m.Resists) || !equalPayload(v.Spells, m.Spells) {
			return fmt.Errorf("content: mob %d missing or mismatched", m.ID)
		}
		if len(r.ShopListings(m.ID)) != len(m.Listings) {
			return fmt.Errorf("content: vendor %d listing count mismatch", m.ID)
		}
		for _, l := range m.Listings {
			v, ok := r.ShopListing(m.ID, l.Listing)
			if !ok || v.ItemProto != l.ItemProto || v.Price != l.Price || v.Qty != l.Qty {
				return fmt.Errorf("content: vendor %d listing %d missing or mismatched", m.ID, l.Listing)
			}
		}
	}
	return nil
}
