package content_test

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

func rangedManifest() string {
	v := strings.Replace(sample, "spells:", `  - {id: 6, key: bow, version: 1, hits: 125, kind: weapon, slot: hand, proficiency: 456, range: 100, combat: {ammo: arrow, hit: 100, damage: -3}}
  - {id: 7, key: fire_arrow, version: 1, kind: ammo, slot: quiver, combat: {ammo: arrow, attack: pierce+fire, min: 2, max: 6}}
spells:`, 1)
	return strings.Replace(v, "mobs:", "  - {id: 456, key: archery, version: 1, school: 7, level: 2}\nmobs:", 1)
}

func TestRangedMetadata(t *testing.T) {
	src := rangedManifest()
	c, err := content.Load(manifest(t, src))
	if err != nil {
		t.Fatal(err)
	}
	gear, ok := c.Equipment(6)
	if !ok || gear.Ammo != sim.Arrow || gear.Range != 96 || gear.HitMod != 100 || gear.DamageMod != -3 || gear.InitialHits != 125 {
		t.Fatal(gear)
	}
	ammo, ok := c.Equipment(7)
	if !ok || ammo.Kind != sim.EquipAmmo || ammo.Ammo != sim.Arrow || ammo.Slot != "quiver" || ammo.Attack.Weapon != uint32(sim.ResistWeaponPierce) || ammo.Attack.Spell != uint32(sim.ResistSpellFire) || ammo.Min != 2 || ammo.Max != 6 {
		t.Fatal(ammo)
	}
	for _, change := range [][2]string{
		{"hits: 125", "hits: 0"}, {"hit: 100", "hit: 10001"}, {"damage: -3", "damage: -1001"},
		{"range: 100", "range: 0"}, {"range: 100", "range: 101"}, {"proficiency: 456", "proficiency: 421"},
		{"ammo: arrow", "ammo: ball"}, {"ammo: arrow", "ammo: bolt"}, {"slot: quiver", "slot: hand"},
		{"pierce+fire", "unknown"}, {"pierce+fire", "pierce+pierce"}, {"pierce+fire", "fire"}, {"min: 2", "min: 7"}, {"min: 2", "min: 0"}, {"max: 6", "max: 65536"},
		{"kind: currency", "kind: currency, combat: {attack: pierce}"},
	} {
		if _, err := content.Load(manifest(t, strings.Replace(src, change[0], change[1], 1))); err == nil {
			t.Errorf("accepted %v", change)
		}
	}
}

func TestRangedRegistryPG(t *testing.T) {
	ctx := t.Context()
	pg := simtest.StartPostgres18(t)
	m, err := store.OpenMigrator(ctx, pg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, pg.DSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	src := rangedManifest()
	c, err := content.Load(manifest(t, src))
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	if err = c.Verify(ctx, st); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{{"damage: -3", "damage: -2"}, {"pierce+fire", "pierce+shock"}, {"max: 6", "max: 9"}, {"hit: 100", "hit: 1"}} {
		bad, err := content.Load(manifest(t, strings.Replace(src, change[0], change[1], 1)))
		if err != nil {
			t.Fatal(err)
		}
		if err = bad.Verify(ctx, st); err == nil {
			t.Error(change)
		}
	}
}
