package content_test

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

const creature = `  - id: 11
    key: shard_mite
    version: 1
    level: 40
    difficulty: 4
    karma: -10
    role: hostile
    attack: bite+cold
    min_damage: 3
    max_damage: 5
    flags: [aggressive, slow, wizard_killer]
    mana: 45
    resists: {weapon: -20, cold: 30}
    spells: {32: 10, 2: 15}
    loot_tid: mite
    enchant_chance: 5
    enchant_strength: 1
    loot: [{item: 1, min: 1, max: 1, chance: 100}]
    spawns: [{x: 24, y: 1, z: 15, radius: 5, count: 3, respawn: 90}]
`

func TestPopulationManifest(t *testing.T) {
	c, err := content.Load(manifest(t, sample+creature))
	if err != nil {
		t.Fatal(err)
	}
	rows := c.Mobs()
	if len(rows) != 2 || rows[0].ID != 11 || rows[1].ID != 81 {
		t.Fatal(rows)
	}
	m := rows[0]
	if m.MinDamage != 3 || m.MaxDamage != 5 || m.EnchantChance != 5 || m.Flags&sim.MobAggressive == 0 || m.Attack.Weapon != uint32(sim.ResistWeaponBite) || m.Attack.Spell != uint32(sim.ResistSpellCold) || m.Spells[0].ID != 2 || m.Spells[1].ID != 32 || len(m.Resists) != 2 || !m.Loot[0].Equipment || m.Spawns[0].Center.Y != 1 {
		t.Fatalf("%+v", m)
	}
	m.Spells[0].ID = 0
	m.Spawns[0].Count = 100
	m.Loot[0].Chance = 0
	if other := c.Mobs()[0]; other.Spells[0].ID != 2 || other.Spawns[0].Count != 3 || other.Loot[0].Chance != 100 {
		t.Fatal(other)
	}
	for _, change := range [][2]string{{"bite+cold", "bite+typo"}, {"slow", "slow,fast"}, {"wizard_killer", "nonsense"}, {"min_damage: 3", "min_damage: 7"}, {"count: 3", "count: 257"}, {"respawn: 90", "respawn: 86401"}, {"enchant_chance: 5", "enchant_chance: 101"}} {
		if _, err := content.Load(manifest(t, sample+strings.Replace(creature, change[0], change[1], 1))); err == nil {
			t.Errorf("accepted %v", change)
		}
	}
}

func TestMobCatalogPG(t *testing.T) {
	ctx := t.Context()
	pg := simtest.StartPostgres18(t)
	migrations, err := store.OpenMigrator(ctx, pg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer migrations.Close()
	if err = migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, pg.DSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	fixture := strings.Replace(sample, "kind: food", "kind: food, bulk: 2", 1) + creature + branches
	c, err := content.Load(manifest(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	if err = c.Verify(ctx, st); err != nil {
		t.Fatal(err)
	}
	d, err := content.Load(manifest(t, strings.Replace(fixture, "max_damage: 5", "max_damage: 6", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Verify(ctx, st); err == nil {
		t.Fatal("drift undetected")
	}
	for _, pair := range [][2]string{{"vault: mainland", "vault: island"}, {"bulk: 2", "bulk: 3"}} {
		changed, err := content.Load(manifest(t, strings.Replace(fixture, pair[0], pair[1], 1)))
		if err != nil {
			t.Fatal(err)
		}
		if changed.Verify(ctx, st) == nil {
			t.Fatal("service drift", pair)
		}
	}
}

const branches = `  - {id: 82, key: port_bank, level: 1, difficulty: 1, version: 3, role: banker, bank: mainland, vault: mainland, flags: [lawful]}
  - {id: 83, key: inland_bank, level: 1, difficulty: 1, version: 1, role: banker, bank: mainland}
  - {id: 84, key: island_vault, level: 1, difficulty: 1, version: 1, role: banker, bank: island, vault: island}
`

func TestServiceCatalog(t *testing.T) {
	text := strings.Replace(sample, "kind: food", "kind: food, bulk: 3", 1) + branches
	c, err := content.Load(manifest(t, text))
	if err != nil {
		t.Fatal(err)
	}
	rows := c.Mobs()
	if len(rows) != 4 || rows[0].Listings[0].ID != 1 || rows[1].Bank != "mainland" || rows[1].Version != 3 || rows[2].Bank != rows[1].Bank || rows[2].Vault != "" || rows[3].Vault != "island" || rows[1].Flags&sim.MobLawful == 0 {
		t.Fatal(rows)
	}
	cfg := c.Commerce()
	coin, ok := cfg.Product(cfg.Coins)
	food, found := cfg.Product(3)
	if !ok || !found || !coin.Currency || coin.Bulk != 1 || food.Bulk != 3 || food.Version != 1 {
		t.Fatal(coin, food)
	}
	for _, id := range []int32{-1, 0, 65538, 8} {
		if _, ok := cfg.Product(id); ok {
			t.Fatal(id)
		}
	}
	for _, change := range [][2]string{{"bank: mainland", "bank: foreign"}, {"role: banker", "role: priest"}, {", bank: mainland}", "}"}, {"bulk: 3", "bulk: 65536"}, {"item: 3", "item: 2"}} {
		if _, err := content.Load(manifest(t, strings.Replace(text, change[0], change[1], 1))); err == nil {
			t.Errorf("accepted %v", change)
		}
	}
}

type lootRoll uint64

func (r lootRoll) Uint64() uint64 { return uint64(r) }

func TestSharedTreasure(t *testing.T) {
	second := strings.NewReplacer("id: 11", "id: 12", "shard_mite", "cave_mite", "level: 40", "level: 45").Replace(creature)
	for _, change := range [][2]string{{"enchant_strength: 1", "enchant_strength: 3"}, {"enchant_chance: 5", "enchant_chance: 1"}, {"chance: 100}", "chance: 101}"}} {
		if _, err := content.Load(manifest(t, sample+creature+strings.Replace(second, change[0], change[1], 1))); err == nil {
			t.Errorf("conflicting TID accepted %s", change[0])
		}
	}
	src := sample + strings.ReplaceAll(creature+second, "item: 1, min: 1, max: 1, chance: 100", "item: 2, coins_by_level: true, chance: 10000")
	c, err := content.Load(manifest(t, src))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		index int
		roll  lootRoll
		want  int32
	}{{0, 0, 40}, {0, 40, 120}, {1, 0, 44}, {1, 45, 134}} {
		m := c.Mobs()[tc.index]
		drops, err := sim.RollLoot(tc.roll, m)
		if err != nil || len(drops) != 1 || drops[0].ProtoID != 2 || drops[0].Qty != tc.want || drops[0].Strength != 0 {
			t.Errorf("level %d, roll %d: %+v %v", m.Level, tc.roll, drops, err)
		}
	}
	for _, bad := range []string{"item: 2, min: 1, coins_by_level: true", "item: 3, coins_by_level: true", "item: 2, coins_by_level: false"} {
		if _, err := content.Load(manifest(t, strings.ReplaceAll(src, "item: 2, coins_by_level: true", bad))); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
