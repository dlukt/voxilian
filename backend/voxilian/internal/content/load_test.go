package content_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/content"
)

const sample = `format: 1
creation:
  hometown: Harbor
  spawn_mm: [0, 0, -250]
  free_spell: 32
  mace: 1
  coins: 2
  blocked: [Unwelcome]
  reserved: [System]
items:
  - {id: 1, key: mace, version: 1, kind: weapon, slot: hand, quality: 1}
  - {id: 2, key: coins, version: 1, kind: currency}
  - {id: 3, key: apple, version: 1, kind: food, nutrition: 10, filling: 24}
spells:
  - {id: 32, key: blink, version: 1, school: 5, level: 1, initial: 15, effect: blink}
  - {id: 2, key: salve, version: 1, school: 1, level: 1, initial: 10, offered: true, effect: heal, mana: 3}
skills:
  - {id: 421, key: slash, version: 1, school: 7, level: 1, initial: 10, offered: true}
mobs:
  - id: 81
    key: grocer
    version: 1
    level: 1
    difficulty: 1
    role: vendor
    listings: [{id: 1, item: 3, price: 5, qty: 1}]
`

func manifest(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.yaml"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}
func TestCreationMetadata(t *testing.T) {
	c, err := content.Load(manifest(t, sample))
	if err != nil {
		t.Fatal(err)
	}
	start := c.Starter()
	if start.Hometown != "Harbor" || start.PosZ != -250 || len(start.Spells) != 1 || start.Spells[0].ID != 32 || len(start.Items) != 2 || start.Items[1].Qty != 500 {
		t.Fatalf("profile %+v", start)
	}
	start.Spells[0].ID = 9
	start.Items[0].Qty = 900
	if got := c.Starter(); got.Spells[0].ID != 32 || got.Items[0].Qty != 1 {
		t.Fatal("mutable profile")
	}
	if a, ok := c.Spell(2); !ok || !a.Offered || a.School != character.SchoolShalille || a.InitialAbility != 10 {
		t.Fatalf("ability: %+v", a)
	}
	if a, ok := c.Skill(421); !ok || !a.Offered || a.Level != 1 {
		t.Fatalf("skill: %+v", a)
	}
	if _, err := c.NamePolicy().Normalize("SYSTEM"); !errors.Is(err, character.ErrNameUnavailable) {
		t.Fatalf("reserved: %v", err)
	}
	if food, ok := c.Food(3); !ok || food.Nutrition != 10 || food.Filling != 24 {
		t.Fatalf("food %+v", food)
	}
}
func TestManifestRejectsInvalidInput(t *testing.T) {
	for _, bad := range [][2]string{
		{"format: 1", "format: 2"}, {"id: 32", "id: 65536"}, {"id: 2, key: coins", "id: 1, key: coins"},
		{"key: coins", "key: mace"}, {"id: 81", "id: 0"}, {"version: 1", "version: 0"}, {"quality: 1", "quallity: 1"},
		{"free_spell: 32", "free_spell: 2"}, {"mace: 1", "mace: 3"}, {"spawn_mm: [0, 0, -250]", "spawn_mm: [0]"},
		{"item: 3", "item: 51"}, {"qty: 1", "qty: 0"}, {"price: 5", "price: 4294967296"},
		{"initial: 10", "initial: 100"}, {"school: 1, level: 1", "school: 1, level: 3"},
		{"hometown: Harbor", "hometown: ''"}, {"filling: 24", "filling: 101"}, {"effect: heal", "effect: heal, reagents: {999: 2}"},
		{"role: vendor", "role: trainer"}, {"format: 1", "format: 1\n---\nformat: 1"},
	} {
		body := strings.Replace(sample, bad[0], bad[1], 1)
		if _, err := content.Load(manifest(t, body)); err == nil {
			t.Errorf("accepted %q", bad[1])
		}
	}
	dir := manifest(t, sample)
	if err := os.WriteFile(filepath.Join(dir, "z.yaml"), []byte(sample), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := content.Load(dir); err == nil {
		t.Fatal("duplicate profile")
	}
	if _, err := content.Load(t.TempDir()); err == nil {
		t.Fatal("empty catalog")
	}
}

func TestCastProfile(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	p, ok := c.SpellProfile(2)
	if !ok || p.ID != 2 || p.Mana != 3 || p.CastMS != 600 || p.School != 1 || p.Effect != "heal" || len(p.Reagents) != 1 || p.Reagents[0].ProtoID != 4 {
		t.Fatalf("profile %+v", p)
	}
	p.Reagents[0].Qty = 0
	if again, _ := c.SpellProfile(2); again.Reagents[0].Qty != 1 {
		t.Fatal("mutable reagents")
	}
	if _, ok := c.SpellProfile(0); ok {
		t.Fatal("unknown ID")
	}
}

func TestTrainerCatalog(t *testing.T) {
	text := strings.ReplaceAll(sample, "initial: 10", "requisite: might, initial: 10")
	text += "  - {id: 82, key: tutor, version: 1, level: 1, difficulty: 1, role: trainer, teach: [2], skills: [421]}\n"
	c, err := content.Load(manifest(t, text))
	if err != nil {
		t.Fatal(err)
	}
	if c.Available(1, 1) != 1 || c.Available(5, 1) != 0 || c.Available(7, 1) != 1 || len(c.Lessons(81)) != 0 {
		t.Fatal("availability")
	}
	refs := c.Lessons(82)
	if len(refs) != 2 || refs[0].Listing() != 2 || refs[1].Listing() != 32768+421 {
		t.Fatal(refs)
	}
	refs[0].ID = 0
	if c.Lessons(82)[0].ID != 2 {
		t.Fatal("mutable roster")
	}
	for _, change := range []string{"teach: [32]", "teach: [2,2]", "teach: [9]"} {
		if _, err := content.Load(manifest(t, strings.Replace(text, "teach: [2]", change, 1))); err == nil {
			t.Fatal(change)
		}
	}
}
