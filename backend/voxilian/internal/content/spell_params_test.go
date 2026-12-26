package content_test

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

func TestSpellParameters(t *testing.T) {
	for _, fields := range []string{"target: vendor", "drain: 1", "drain_ms: 500", "drain: -1, drain_ms: 5", "drain: 2, drain_ms: -10", "focus_bonus: -1", "focus_bonus: 200", "hinders: 2"} {
		v := strings.Replace(sample, "effect: heal", "effect: heal, "+fields, 1)
		if _, err := content.Load(manifest(t, v)); err == nil {
			t.Error(fields)
		}
	}
	src := strings.Replace(sample, "effect: heal", "effect: heal, target: player, focus_bonus: 0", 1)
	c, err := content.Load(manifest(t, src))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := c.SpellProfile(2)
	if !ok || s.FocusBonus == nil || *s.FocusBonus != 0 || s.Target != "player" {
		t.Fatal(s)
	}
	*s.FocusBonus = 99
	t2, _ := c.SpellProfile(2)
	if *t2.FocusBonus != 0 {
		t.Fatal("mutable profile")
	}
}

func TestSpellDrainRegistryPG(t *testing.T) {
	src := strings.Replace(sample, "school: 1, level: 1, initial: 10, offered: true, effect: heal", "school: 6, level: 1, target: room, effect: truth, drain: 3, drain_ms: 5000, hinders: 5", 1)
	c, err := content.Load(manifest(t, src))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := c.SpellProfile(2)
	if !ok || s.Drain != 3 || s.DrainMS != 5000 || s.Hinders != 5 || s.Target != "room" {
		t.Fatal(s)
	}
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
	if err = c.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	if err = c.Verify(ctx, st); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{{"hinders: 5", "hinders: 1"}, {"drain_ms: 5000", "drain_ms: 1000"}, {"drain: 3", "drain: 4"}} {
		bad, err := content.Load(manifest(t, strings.Replace(src, change[0], change[1], 1)))
		if err != nil {
			t.Fatal(err)
		}
		if err = bad.Verify(ctx, st); err == nil {
			t.Fatal(change)
		}
	}
}

func TestRecipeIngredients(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	for id := int32(1001); id <= 1026; id++ {
		version := int32(1)
		if id == 1022 {
			version = 2
		}
		if prod, ok := c.Commerce().Product(id); !ok || prod.Currency || prod.Version != version {
			t.Fatal(id, prod)
		}
	}
}

func TestUnknownSpellEffect(t *testing.T) {
	if _, err := content.Load(manifest(t, strings.Replace(sample, "effect: heal", "effect: heall", 1))); err == nil {
		t.Error("accepted a misspelled effect")
	}
}
