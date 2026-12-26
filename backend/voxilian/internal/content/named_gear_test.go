package content_test

import (
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
)

func TestNamedEquipment(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	get := func(id int32) sim.Equipment {
		t.Helper()
		g, ok := c.Equipment(id)
		if !ok {
			t.Fatalf("missing gear %d", id)
		}
		return g
	}
	counts := map[sim.EquipmentKind]int{}
	for id := int32(1); id <= 2599; id++ {
		v, ok := c.Equipment(id)
		if !ok {
			continue
		}
		counts[v.Kind]++
		if v.Kind != sim.EquipAmmo && v.InitialHits <= 0 {
			t.Fatal(id, v)
		}
		if v.Kind == sim.EquipWeapon && (v.Proficiency == 0 || !v.Ranged && v.Attack.Weapon == 0) {
			t.Fatal(id, v)
		}
	}
	if counts[sim.EquipWeapon] != 21 || counts[sim.EquipAmmo] != 5 || counts[sim.EquipShield] != 10 || counts[sim.EquipArmor] != 25 {
		t.Fatal(counts)
	}
	if m := get(1); m.InitialHits != 200 || m.Quality != sim.WeaponQualityLow || c.Starter().Items[0].Hits != 200 {
		t.Fatal(m)
	}
	if w := get(2005); w.Family != sim.WeaponSlash || w.Quality != sim.WeaponQualityHigh || w.Proficiency != 453 || w.InitialHits != 350 {
		t.Fatal(w)
	}
	if w := get(2008); w.Family != sim.WeaponThrust || w.Attack.Weapon != uint32(sim.ResistWeaponSlash) || w.Attack.Spell != uint32(sim.ResistSpellHunterSword) {
		t.Fatal(w)
	}
	if w := get(2010); w.Attack.Spell != uint32(sim.ResistSpellHoly) || w.Attack.Weapon&uint32(sim.ResistWeaponMagic) == 0 {
		t.Fatal(w)
	}
	if !get(2013).NoDamage {
		t.Fatal("quest dagger")
	}
	for i, row := range [][4]int{{96, 0, 0, -25}, {17, 0, 2, -30}, {96, 100, 0, -20}, {50, 0, 0, -25}, {20, 0, 2, 0}, {30, 200, -3, -10}, {96, 0, 0, -25}} {
		bow := get(2101 + int32(i))
		if !bow.Ranged || bow.Proficiency != 456 || [4]int{bow.Range, bow.HitMod, bow.DamageMod, bow.SpellMod} != row || (bow.Ammo == sim.Bolt) != (i == 6) {
			t.Fatal(i, bow)
		}
	}
	if ar := get(2304); ar.Defense != -200 || ar.Reduction != 6 || ar.SpellMod != -30 || len(ar.Resists) != 2 {
		t.Fatal(ar)
	}
	if ar := get(2308); ar.Defense != 5 || len(ar.Resists) != 3 {
		t.Fatal(ar)
	}
	if h := get(2311); h.Defense != 25 || h.Reduction != 1 || h.SpellMod != -5 || h.Resists[0].Tag != sim.ResistSpellAll {
		t.Fatal(h)
	}
	if !get(2406).AlwaysReduce || !get(2408).AlwaysReduce || !get(2407).NoBlock || get(2405).AlwaysReduce || !get(2501).ReagentRing {
		t.Fatal("shield or ring exceptions")
	}
}
