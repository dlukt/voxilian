package store

import (
	"context"
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/simtest"
)

func TestServeSchemaPG(t *testing.T) {
	ctx := t.Context()
	db := simtest.StartPostgres18(t)
	st, err := Open(ctx, db.DSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m, err := OpenMigrator(ctx, db.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	check := func(stage string, compatible bool) {
		t.Helper()
		err := st.VerifySchema(ctx)
		if compatible && err != nil || !compatible && !errors.Is(err, ErrIncompatibleSchema) {
			t.Fatalf("%s: %v", stage, err)
		}
		if n := st.pool.Stat().AcquiredConns(); n != 0 {
			t.Fatalf("%s retained %d connections", stage, n)
		}
	}
	check("empty", false)
	if tablePresent(t, m.db, "goose_db_version") {
		t.Fatal("serving initialized the database")
	}
	if err = m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	check("current", true)
	if err = m.Down(ctx); err != nil {
		t.Fatal(err)
	}
	check("behind", false)
	if err = m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	check("restored", true)
	run := func(query string) {
		t.Helper()
		if _, err := m.db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	run("DELETE FROM goose_db_version WHERE version_id=2")
	check("missing early migration", false)
	run("INSERT INTO goose_db_version(version_id,is_applied) VALUES(2,false)")
	check("unapplied", false)
	run("UPDATE goose_db_version SET is_applied=true WHERE version_id=2")
	check("unordered complete set", true)
	run("INSERT INTO goose_db_version(version_id,is_applied) VALUES(99,true)")
	check("newer binary already migrated", false)
	var rows int
	if err = m.db.QueryRowContext(ctx, "SELECT count(*) FROM goose_db_version WHERE version_id=99").Scan(&rows); err != nil || rows != 1 {
		t.Fatal("history changed", rows, err)
	}
	run("DELETE FROM goose_db_version WHERE version_id=99")
	check("compatible again", true)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err = st.VerifySchema(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err = st.Ping(ctx); err != nil {
		t.Fatal("pool no longer usable", err)
	}
}
