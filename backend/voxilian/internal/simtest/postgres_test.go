package simtest

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestPostgres18Reachable starts a real postgres:18-alpine container,
// connects, and asserts major version 18. No schema or migrations.
func TestPostgres18Reachable(t *testing.T) {
	pg := StartPostgres18(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, pg.DSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	var version string
	if err := conn.QueryRow(ctx, "show server_version").Scan(&version); err != nil {
		t.Fatalf("server_version: %v", err)
	}
	t.Logf("postgres server_version = %s", version)
	if !strings.HasPrefix(version, "18") {
		t.Fatalf("major version = %q, want 18.x", version)
	}
	var one int
	if err := conn.QueryRow(ctx, "select 1").Scan(&one); err != nil || one != 1 {
		t.Fatalf("select 1 = %d, %v", one, err)
	}
}

func TestMain(m *testing.M) { RunWithPostgres(m) }

func TestDatabaseIsolation(t *testing.T) {
	a, b := StartPostgres18(t), StartPostgres18(t)
	if a.ctr != b.ctr || a.DSN == b.DSN {
		t.Fatal("expected independent databases in a single test container")
	}
	ctx := t.Context()
	for _, pg := range []*Postgres{a, b} {
		conn, err := pgx.Connect(ctx, pg.DSN)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, "CREATE TABLE isolation_probe (k int primary key); INSERT INTO isolation_probe VALUES (1)"); err != nil {
			t.Fatal(err)
		}
	}
}
