package content_test

import (
	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"slices"
	"testing"
)

func bestiaryBatch(t *testing.T, first, last uint16) map[uint16]sim.MobProfile {
	t.Helper()
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	profiles := map[uint16]sim.MobProfile{}
	for _, p := range c.Mobs() {
		if p.ID < first || p.ID > last {
			continue
		}
		profiles[p.ID] = p
		if !p.Hostile() || p.Version < 1 || p.Validate() != nil {
			t.Fatalf("invalid creature %+v", p)
		}
		summoned := slices.Contains([]uint16{1009, 1014, 1021, 1049}, p.ID)
		if summoned {
			if len(p.Spawns) != 0 || len(p.Loot) != 0 || p.Flags&sim.MobNoAdvancement == 0 {
				t.Errorf("rewarding or autonomous summon %d", p.ID)
			}
		} else if len(p.Spawns) == 0 {
			t.Errorf("no spawn for %d", p.ID)
		}
		for _, s := range p.Spawns {
			if s.Center.X*s.Center.X+s.Center.Z*s.Center.Z < float64((24+s.Radius)*(24+s.Radius)) || s.Center.Y != 0 {
				t.Errorf("invalid placement %d: %+v", p.ID, s)
			}
		}
		var total int
		for _, drop := range p.Loot {
			total += drop.Chance
		}
		if len(p.Loot) > 0 && total != 10000 {
			t.Errorf("TID %s sums to %d", p.LootTID, total)
		}
		for _, cast := range p.Spells {
			sp, ok := c.CastProfile(cast.ID)
			cost, err := sp.MobManaCost()
			if !ok || err != nil || cost > p.Mana {
				t.Errorf("unavailable spell %d on %d", cast.ID, p.ID)
			}
		}
	}
	if len(profiles) != int(last-first+1) {
		t.Fatalf("missing profiles %d–%d: got %d", first, last, len(profiles))
	}
	return profiles
}

func TestBestiaryAntToFlytrap(t *testing.T) {
	b := bestiaryBatch(t, 1001, 1023)
	ant := b[1001]
	if ant.Level != 40 || ant.Karma != -10 || ant.Difficulty != 4 || ant.Flags != sim.MobAggressive|sim.MobSlow|sim.MobWizardKiller || ant.LootTID != "wimpy_medium" || ant.Attack.Weapon != uint32(sim.ResistWeaponBite) {
		t.Fatal(ant)
	}
	shaman := b[1004]
	if shaman.Attack.Spell != uint32(sim.ResistSpellQuake) || shaman.Attack.Weapon != uint32(sim.ResistWeaponPierce) || shaman.Mana != 14 || !slices.Equal(shaman.Spells, []sim.MobSpell{{ID: 14, Chance: 10}, {ID: 47, Chance: 40}, {ID: 57, Chance: 5}, {ID: 68, Chance: 30}, {ID: 75, Chance: 15}}) {
		t.Fatal(shaman)
	}
	if b[1006].Flags&sim.MobUndead == 0 || b[1018].Flags&sim.MobImmobile == 0 || b[1021].Flags&sim.MobIllusion == 0 {
		t.Fatal("lost inherited or summon traits")
	}
	spider := b[1012]
	if spider.LootTID != "black_spider" || sim.ResolveResistance(spider.Resists, sim.DamageSignature{Spell: uint32(sim.ResistSpellAll)}) != 75 {
		t.Fatal(spider)
	}
}

func TestBestiaryFrogmanToPrincessTroop(t *testing.T) {
	b := bestiaryBatch(t, 1024, 1046)
	ghost := b[1026]
	if ghost.Flags&(sim.MobFast|sim.MobUndead|sim.MobIncorporeal) != sim.MobFast|sim.MobUndead|sim.MobIncorporeal || !slices.Equal(ghost.Spells, []sim.MobSpell{{ID: 5, Chance: 25}}) || sim.ResolveResistance(ghost.Resists, sim.DamageSignature{Weapon: uint32(sim.ResistWeaponNonMagic)}) != 90 {
		t.Fatal(ghost)
	}
	rat := b[1027]
	if rat.LootTID != "rat" || !slices.ContainsFunc(rat.Loot, func(d sim.LootEntry) bool { return d.Item == 2 && d.CoinsByLevel && d.Chance == 1000 }) {
		t.Fatal(rat)
	}
	lich := b[1034]
	if lich.Level != 200 || lich.Difficulty != 9 || lich.Karma != -100 || lich.Attack.Spell != uint32(sim.ResistSpellUnholy) || lich.EnchantChance != 10 || lich.EnchantStrength != 10 || lich.Flags&sim.MobHyperAggro == 0 {
		t.Fatal(lich)
	}
	orc := b[1043]
	if orc.LootTID != "orc" || orc.Loot[0].Item != 1014 || orc.Loot[0].Chance != 4000 {
		t.Fatal(orc)
	}
	wizard := b[1045]
	if wizard.Mana != 19 || !slices.Equal(wizard.Spells, []sim.MobSpell{{ID: 39, Chance: 10}, {ID: 68, Chance: 5}, {ID: 102, Chance: 10}, {ID: 117, Chance: 40}, {ID: 168, Chance: 35}}) {
		t.Fatal(wizard)
	}
}
