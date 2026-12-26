package content_test

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
)

func TestSupplies(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int32]sim.Food{
		1022: {Nutrition: 5, Filling: 15}, 3001: {Nutrition: 20, Filling: 40}, 3002: {Nutrition: 30, Filling: 50}, 3003: {Nutrition: 50, Filling: 25}, 3004: {Nutrition: 9, Filling: 30}, 3020: {Nutrition: 200},
	} {
		if food, ok := c.Food(id); !ok || food != want {
			t.Errorf("%d: %+v", id, food)
		}
	}
	if _, ok := c.Food(4); ok || !c.Container(3101) || !c.Container(3102) {
		t.Fatal("inventory types")
	}
	for item, want := range map[int32]uint16{4004: 40, 4005: 37, 4014: 77, 4104: 14, 4208: 47, 4210: 1} {
		sp, ok := c.ItemSpell(item)
		if !ok || sp.ID != want {
			t.Fatal(item, sp)
		}
		if _, ok = c.ForgetSchool(item); ok {
			t.Fatal("spell consumable confused with school potion")
		}
	}
	var count int
	for id := int32(4001); id <= 4215; id++ {
		if _, ok := c.ItemSpell(id); ok {
			count++
		}
	}
	if count != 49 {
		t.Fatal(count)
	}
	if v, ok := c.Commerce().Product(4208); !ok || v.Hits != 4 || v.Bulk != 5 {
		t.Fatal(v)
	}
	for _, item := range []string{"kind: potion, use_spell: 99", "kind: potion, school: 1, use_spell: 2", "kind: food, nutrition: 10, use_spell: 2", "kind: reagent, nutrition: 201", "kind: reagent, filling: 1"} {
		src := strings.Replace(sample, "kind: food, nutrition: 10, filling: 24", item, 1)
		if _, err = content.Load(manifest(t, src)); err == nil {
			t.Errorf("accepted %s", item)
		}
	}
}

func TestMonsterAndItemSpellBoundary(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := c.CastProfile(117)
	if !ok || s.School != 0 || s.ID != 117 || s.Level != 5 || s.Range != 32 || s.Mana != 10 || s.Effect != "attack" || !s.Harmful || s.Damage != sim.ResistSpellShock|sim.ResistSpellUnholy || s.Min != 12 || s.Max != 19 {
		t.Fatal(s)
	}
	if wand, ok := c.ItemSpell(4213); !ok || wand.ID != 117 {
		t.Fatal(wand)
	}
	_, learnable := c.Ability(sim.AbilityRef{ID: 117, Spell: true})
	_, player := c.SpellProfile(117)
	if _, ok := c.Spell(117); ok || player || learnable {
		t.Fatal("monster attack entered school roster")
	}
	src := sample + strings.Replace(creature, "32: 10", "117: 40", 1)
	if _, err := content.Load(manifest(t, src)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(src, "mana: 45", "mana: 8", 1),
		strings.Replace(sample, "id: 2, key: salve", "id: 117, key: salve", 1),
		strings.Replace(src, "117: 40", "3000: 40", 1),
	} {
		if _, err := content.Load(manifest(t, bad)); err == nil {
			t.Error("accepted invalid caster or player spell")
		}
	}
}

func TestPotionRecipes(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	for word, proto := range map[string]int32{"Detect Evil": 4008, "  cure   POISON ": 4005, "cure_disease": 4004, "super_strength": 4028} {
		product, spell, ok := c.PotionRecipe(word)
		linked, valid := c.ItemSpell(product)
		if !ok || !valid || product != proto || spell != linked.ID {
			t.Fatal(word, product, spell, linked)
		}
	}
	for _, key := range []string{"", "blink", "heal", "distill", "shadow_rift", "slitherbolt", "cure_disease_potion"} {
		if _, _, ok := c.PotionRecipe(key); ok {
			t.Fatal(key)
		}
	}
	if v, ok := c.Commerce().Product(3060); !ok || v.Currency || v.Hits != 0 {
		t.Fatal(v, ok)
	}
	for _, m := range c.Mobs() {
		for _, l := range m.Listings {
			if l.Item == 3060 {
				t.Fatal("crystal for sale")
			}
		}
	}
	for _, extra := range []string{
		"  - {id: 5, key: one, version: 1, kind: potion, use_spell: 2}\n  - {id: 6, key: other, version: 1, kind: potion, use_spell: 2}\n",
		"  - {id: 5, key: one, version: 1, kind: potion, use_spell: 117}\n",
		"  - {id: 3060, key: stray, version: 1, kind: misc}\n",
	} {
		if _, err := content.Load(manifest(t, strings.Replace(sample, "items:\n", "items:\n"+extra, 1))); err == nil {
			t.Fatal(extra)
		}
	}
}
