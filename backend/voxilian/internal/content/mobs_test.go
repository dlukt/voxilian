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
	c, err := content.Load(manifest(t, sample+creature))
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	if err = c.Verify(ctx, st); err != nil {
		t.Fatal(err)
	}
	d, err := content.Load(manifest(t, sample+strings.Replace(creature, "max_damage: 5", "max_damage: 6", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Verify(ctx, st); err == nil {
		t.Fatal("drift undetected")
	}
}
