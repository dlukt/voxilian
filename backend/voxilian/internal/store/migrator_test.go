package store

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/migrations"
)

const latestMigration = 11

// TestMigratorEmbeddedSources proves the binary embeds exactly migrations
// 1–11 with the expected filenames (no SQL contents asserted here).
func TestMigratorEmbeddedSources(t *testing.T) {
	entries, err := migrations.FS.ReadDir(".")
	if err != nil {
		t.Fatalf("embedded FS: %v", err)
	}
	want := map[string]bool{
		"0001_accounts_characters.sql":   false,
		"0002_prototype_catalogs.sql":    false,
		"0003_character_abilities.sql":   false,
		"0004_items_corpses_banks.sql":   false,
		"0005_audit_kills_sanctions.sql": false,
		"0006_death_persistence.sql":     false,
		"0007_mob_corpses.sql":           false,
		"0008_service_ledger.sql":        false,
		"0009_corpse_spells.sql":         false,
		"0010_world_owner.sql":           false,
		"0011_catalog_locks.sql":         false,
	}
	for _, e := range entries {
		if _, ok := want[e.Name()]; !ok {
			t.Fatalf("unexpected embedded file %s", e.Name())
		}
		want[e.Name()] = true
	}
	for name, seen := range want {
		if !seen {
			t.Fatalf("embedded migration %s missing", name)
		}
	}
}

func openTestMigrator(t *testing.T) *Migrator {
	t.Helper()
	pg := simtest.StartPostgres18(t)
	m, err := OpenMigrator(context.Background(), pg.DSN)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func tablePresent(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var reg *string
	if err := db.QueryRow(`SELECT to_regclass($1)::text`, "public."+name).Scan(&reg); err != nil {
		t.Fatalf("to_regclass: %v", err)
	}
	return reg != nil
}

func TestMigratorFreshStatus(t *testing.T) {
	m := openTestMigrator(t)
	rep, err := m.Status(context.Background())
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if rep.Current != 0 || rep.Target != latestMigration || rep.Pending() != latestMigration || len(rep.Entries) != latestMigration {
		t.Fatalf("fresh report = %+v", rep)
	}
}

func TestMigratorUpDownUp(t *testing.T) {
	m := openTestMigrator(t)
	ctx := context.Background()

	if err := m.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	rep, err := m.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Current != latestMigration || rep.Target != latestMigration || rep.Pending() != 0 {
		t.Fatalf("after up = %+v", rep)
	}
	for _, tbl := range []string{"accounts", "characters", "spell_protos", "item_instances", "banks", "ledger", "kills", "bans", "mutes", "mob_corpses", "pending_deaths", "item_pk_protections"} {
		if !tablePresent(t, m.db, tbl) {
			t.Fatalf("table %s missing after up", tbl)
		}
	}
	var ext bool
	if err := m.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname='citext')`).Scan(&ext); err != nil || !ext {
		t.Fatalf("citext: %v", err)
	}

	// Idempotent second up.
	if err := m.Up(ctx); err != nil {
		t.Fatalf("second up: %v", err)
	}
	rep, _ = m.Status(ctx)
	if rep.Current != latestMigration || rep.Pending() != 0 {
		t.Fatalf("after second up = %+v", rep)
	}

	// Step through each downgrade and preserve old audit records.
	checkCorpseColumns := func(want int) {
		t.Helper()
		var got int
		if err := m.db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name='corpses' AND column_name IN ('was_good','consumed')`).Scan(&got); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	downOwnerAndCorpses := func() {
		t.Helper()
		views := []string{"service_products", "service_npcs", "service_listings"}
		for _, name := range views {
			if !tablePresent(t, m.db, name) {
				t.Fatal("missing service view", name)
			}
		}
		if err := m.Down(ctx); err != nil {
			t.Fatal(err)
		}
		for _, name := range views {
			if tablePresent(t, m.db, name) {
				t.Fatal("service view survived downgrade", name)
			}
		}
		if !tablePresent(t, m.db, "world_owner") {
			t.Fatal("missing world owner")
		}
		if err := m.Down(ctx); err != nil {
			t.Fatal(err)
		}
		if tablePresent(t, m.db, "world_owner") {
			t.Fatal("world owner survived down")
		}
		checkCorpseColumns(2)
		if err := m.Down(ctx); err != nil {
			t.Fatal(err)
		}
		checkCorpseColumns(0)
	}
	downOwnerAndCorpses()
	if err := m.Down(ctx); err != nil {
		t.Fatal(err)
	}
	rep, _ = m.Status(ctx)
	if rep.Current != 7 || rep.Pending() != latestMigration-7 {
		t.Fatalf("after rollback of service audit = %+v", rep)
	}
	if _, err := m.db.ExecContext(ctx, `WITH a AS (
      INSERT INTO accounts (keycloak_sub) VALUES ('historical') RETURNING id)
      INSERT INTO ledger (kind,actor_account_id,amount) SELECT 1,id,88 FROM a`); err != nil {
		t.Fatal(err)
	}
	checkAudit := func(want int) {
		t.Helper()
		var n int
		if err := m.db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name='ledger'
          AND column_name IN ('service_id','service_scope','listing')`).Scan(&n); err != nil || n != want {
			t.Fatalf("audit columns = %d, want %d, err=%v", n, want, err)
		}
		if err := m.db.QueryRowContext(ctx, `SELECT amount FROM ledger WHERE kind=1`).Scan(&n); err != nil || n != 88 {
			t.Fatalf("historical ledger = %d, err=%v", n, err)
		}
	}
	checkAudit(0)
	if err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	checkAudit(3)
	if _, err := m.db.ExecContext(ctx, `UPDATE ledger SET listing=0`); err == nil {
		t.Fatal("zero listing accepted")
	}
	downOwnerAndCorpses()
	if err := m.Down(ctx); err != nil {
		t.Fatal(err)
	}
	checkAudit(0)
	if err := m.Down(ctx); err != nil {
		t.Fatalf("down: %v", err)
	}
	rep, _ = m.Status(ctx)
	if rep.Current != 6 || rep.Pending() != latestMigration-6 {
		t.Fatalf("after down = %+v", rep)
	}
	if tablePresent(t, m.db, "mob_corpses") {
		t.Fatal("mob_corpses survives down")
	}
	for _, table := range []string{"ledger", "pending_deaths", "item_pk_protections"} {
		if !tablePresent(t, m.db, table) {
			t.Fatalf("%s lost by down", table)
		}
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("re-up: %v", err)
	}
	rep, _ = m.Status(ctx)
	if rep.Current != latestMigration || rep.Pending() != 0 {
		t.Fatalf("after re-up = %+v", rep)
	}
}

// TestMigratorNoWorkingDirectory proves embedded execution outside any
// repo/module directory (the runtime image ships only the binary).
func TestMigratorNoWorkingDirectory(t *testing.T) {
	if testing.Short() {
		t.Skip("needs container")
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	if err := os.Chdir(empty); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(cwd) }()

	m := openTestMigrator(t)
	ctx := context.Background()
	if err := m.Up(ctx); err != nil {
		t.Fatalf("up outside repo: %v", err)
	}
	rep, err := m.Status(ctx)
	if err != nil || rep.Current != latestMigration || len(rep.Entries) != latestMigration {
		t.Fatalf("report = %+v, err = %v", rep, err)
	}
}

func TestWorldOwnerMigration(t *testing.T) {
	m := openTestMigrator(t)
	if err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	var first, second string
	claim := func(dest *string) {
		if err := m.db.QueryRowContext(t.Context(), "INSERT INTO world_owner DEFAULT VALUES ON CONFLICT(singleton) DO UPDATE SET epoch=excluded.epoch RETURNING epoch").Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	claim(&first)
	if _, err := m.db.ExecContext(t.Context(), "INSERT INTO world_owner(singleton) VALUES(false)"); err == nil {
		t.Fatal("second key accepted")
	}
	if _, err := m.db.ExecContext(t.Context(), "INSERT INTO world_owner DEFAULT VALUES"); err == nil {
		t.Fatal("duplicate accepted")
	}
	if _, err := m.db.ExecContext(t.Context(), "UPDATE world_owner SET epoch=NULL"); err == nil {
		t.Fatal("missing epoch accepted")
	}
	claim(&second)
	if first == second || first == "" || second == "" {
		t.Fatal("empty or reused ownership identity")
	}
}
