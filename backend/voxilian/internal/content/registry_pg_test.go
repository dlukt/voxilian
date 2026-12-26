package content_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/persist"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

func TestRegistryRoundTripAndCreationPG(t *testing.T) {
	ctx := t.Context()
	pg := simtest.StartPostgres18(t)
	migrations, err := store.OpenMigrator(ctx, pg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer migrations.Close()
	st, err := store.Open(ctx, pg.DSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	source, err := content.Load(manifest(t, sample))
	if err != nil {
		t.Fatal(err)
	}
	if err := source.VerifyDeployment(ctx, st); !errors.Is(err, store.ErrIncompatibleSchema) {
		t.Fatal("expected a schema error before reading content", err)
	}
	if err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := source.VerifyDeployment(ctx, st); err == nil || errors.Is(err, store.ErrIncompatibleSchema) {
		t.Fatal("empty DB accepted")
	}
	for range 2 {
		if err := source.Seed(ctx, st, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := source.VerifyDeployment(ctx, st); err != nil {
		t.Fatal(err)
	}
	svc, err := character.NewService(source, source.NamePolicy(), st)
	if err != nil {
		t.Fatal(err)
	}
	account, err := st.EnsureAccount(ctx, "creator", nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := svc.Create(ctx, account, character.CreateRequest{Name: "Nord", Stats: [6]uint8{20, 20, 20, 20, 20, 20}, SpellIDs: []uint16{2}, SkillIDs: []uint16{421}})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := persist.LoadPlayerBootstrap(ctx, st, id)
	if err != nil {
		t.Fatal(err)
	}
	if boot.Durable.Karma != 20 || len(boot.Durable.Spells) != 2 || boot.Durable.Spells[1].ID != 32 || len(boot.Durable.Items) != 2 || boot.Durable.Items[1].Qty != 500 || boot.Position.Z != -0.25 {
		t.Fatalf("profile: %+v", boot)
	}
	changed := strings.Replace(sample, "price: 5", "price: 6", 1)
	bad, err := content.Load(manifest(t, changed))
	if err != nil {
		t.Fatal(err)
	}
	if err := bad.VerifyDeployment(ctx, st); err == nil {
		t.Fatal("listing drift undetected")
	}
	if err := bad.Seed(ctx, st, false); !errors.Is(err, store.ErrCatalogVersionConflict) {
		t.Fatalf("same version drift = %v", err)
	}
	newer, err := content.Load(manifest(t, strings.ReplaceAll(changed, "version: 1", "version: 2")))
	if err != nil {
		t.Fatal(err)
	}
	if err := newer.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	if err := source.Seed(ctx, st, false); !errors.Is(err, store.ErrCatalogVersionRollback) {
		t.Fatalf("version rollback = %v", err)
	}
	if err := source.Seed(ctx, st, true); err != nil {
		t.Fatal(err)
	}
}
