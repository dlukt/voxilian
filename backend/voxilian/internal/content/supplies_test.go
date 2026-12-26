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
	for item, want := range map[int32]uint16{4004: 40, 4005: 37, 4104: 14, 4208: 47, 4210: 1} {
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
	if count != 47 {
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
