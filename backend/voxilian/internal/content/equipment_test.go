package content_test

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
)

func TestVerifiedEquipment(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	if gear, ok := c.Equipment(1); !ok || gear.Family != sim.WeaponBludgeon || gear.Quality != sim.WeaponQualityLow || gear.Proficiency != 452 || gear.Slot != "hand" {
		t.Fatalf("starter mace: %+v", gear)
	}
	if _, ok := c.Equipment(2); ok {
		t.Fatal("currency equipped")
	}
	body := strings.Replace(sample, "spells:", "  - {id: 4, key: scale, version: 1, kind: armor, slot: chest, reduction: 3, resists: {fire: -10, pierce: 20}}\nspells:", 1)
	c, err = content.Load(manifest(t, body))
	if err != nil {
		t.Fatal(err)
	}
	gear, ok := c.Equipment(4)
	if !ok || len(gear.Resists) != 2 || gear.Resists[0].Tag != sim.ResistSpellFire || !gear.Resists[0].IsSpell || gear.Resists[1].Tag != sim.ResistWeaponPierce {
		t.Fatalf("resists %+v", gear)
	}
	gear.Resists[0].Value = 75
	if next, _ := c.Equipment(4); next.Resists[0].Value != -10 {
		t.Fatal("mutable registry")
	}
	for _, bad := range []string{strings.Replace(body, "pierce:", "typo:", 1), strings.Replace(body, "reduction: 3", "reduction: -1", 1), strings.Replace(body, "slot: chest", "slot: pack", 1)} {
		if _, err := content.Load(manifest(t, bad)); err == nil {
			t.Fatalf("invalid armor accepted: %s", bad)
		}
	}
}
