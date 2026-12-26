package content_test

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestShippedServicePopulation(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[sim.AbilityRef]uint16{}
	counts := map[string]int{}
	slots := map[world.Vec3]bool{}
	scopes := map[string]bool{}
	var services []sim.MobProfile
	for _, m := range c.Mobs() {
		if m.Hostile() {
			continue
		}
		services = append(services, m)
		if m.Flags&sim.MobImmobile == 0 || len(m.Spawns) != 1 || m.Spawns[0].Count != 1 || m.Spawns[0].Radius != 0 || slots[m.Spawns[0].Center] {
			t.Fatalf("invalid service position %d", m.ID)
		}
		slots[m.Spawns[0].Center] = true
		counts[m.Role]++
		if m.Role == "banker" && m.Vault == m.Bank {
			scopes[m.Bank] = true
		}
		for _, ref := range m.Lessons {
			info, ok := c.Ability(ref)
			if !ok || info.Excluded || seen[ref] != 0 || m.Role != "trainer" || info.School == 7 && ref.Spell {
				t.Errorf("invalid lesson %v with %d", ref, m.ID)
			}
			seen[ref] = m.ID
		}
	}
	if counts["trainer"] != 8 || counts["priest"] < 1 || !scopes["mainland"] || !scopes["island"] {
		t.Fatal(counts, scopes)
	}
	if len(seen) != 158 || seen[sim.AbilityRef{ID: 147, Spell: true}] != 2008 {
		t.Fatal("lessons", len(seen))
	}
	for id := uint16(1); id <= 457; id++ {
		ref := sim.AbilityRef{ID: id, Spell: id < 400}
		a, ok := c.Ability(ref)
		if (ok && !a.Excluded) != (seen[ref] != 0) {
			t.Errorf("training coverage %v", ref)
		}
	}
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: sim.NewSystemClock(), RNG: rand.New(rand.NewPCG(1234, 100)), Collision: openGround{},
		RunGate:     sim.RunGateFunc(func(sim.EntityID) bool { return true }),
		Progression: sim.Progression{Lookup: c.Ability, Available: c.Available},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.InstallPopulation(services); err != nil || e.Population().Active != len(services) {
		t.Fatal(e.Population(), err)
	}
}

func TestInactiveSpellsCannotBeOffered(t *testing.T) {
	raw := strings.Replace(sample, "school: 1, level: 1, initial: 10, offered: true, effect: heal", "school: 6, level: 1, requisite: intellect, target: room, initial: 10, offered: true, effect: truth, drain: 3, drain_ms: 5000, hinders: 5", 1)
	if _, err := content.Load(manifest(t, raw)); err == nil {
		t.Fatal("creation offered a data-only spell")
	}
	hidden := strings.Replace(raw, "offered: true, effect: truth", "effect: truth", 1)
	c, err := content.Load(manifest(t, hidden))
	if err != nil || c.Available(6, 1) != 0 {
		t.Fatal(err)
	}
	trainer := strings.Split(hidden, "mobs:")[0] + "mobs:\n  - {id: 20, key: tutor, version: 1, level: 1, difficulty: 1, role: trainer, teach: [2], spawns: [{count: 1, respawn: 10}]}\n"
	if _, err = content.Load(manifest(t, trainer)); err == nil {
		t.Fatal("trainer offered a data-only spell")
	}
}

func TestLessonsOnlyOnTrainers(t *testing.T) {
	for _, roster := range []string{"teach: [2]", "skills: [421]"} {
		src := strings.Replace(sample, "role: vendor", "role: vendor\n    "+roster, 1)
		if _, err := content.Load(manifest(t, src)); err == nil {
			t.Error("vendor silently accepted", roster)
		}
	}
}

func TestShippedStock(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	sold := map[uint16]bool{}
	vendors := 0
	for _, m := range c.Mobs() {
		if m.Role != "vendor" {
			continue
		}
		vendors++
		for _, l := range m.Listings {
			item, ok := c.Commerce().Product(int32(l.Item))
			if !ok || item.Currency || l.ID != l.Item || l.Price == 0 || l.Qty == 0 {
				t.Fatal(m.ID, l)
			}
			sold[l.Item] = true
		}
	}
	if vendors != 5 || c.Counts().Listings != 97 {
		t.Fatal(vendors, c.Counts())
	}
	for id := uint16(1001); id <= 1026; id++ {
		if !sold[id] {
			t.Errorf("no reagent %d", id)
		}
	}
	for _, id := range []uint16{1, 3, 4, 2101, 2107, 2201, 2202, 2203, 2204, 2205, 2301, 2401, 3001, 3101, 3102, 3103} {
		if !sold[id] {
			t.Errorf("no stock %d", id)
		}
	}
}

func TestPrizePricesUseUnitLots(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	commerce := c.Commerce()
	for id, want := range map[int32]uint32{1: 50, 2: 1, 3: 25, 2201: 10, 2203: 30, 3055: 800, 3059: 30} {
		if p, ok := commerce.Product(id); !ok || p.UnitPrice != want {
			t.Fatal(id, p, ok)
		}
	}
}
