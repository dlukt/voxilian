package store

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/simtest"
)

func TestRuntimeRolePG(t *testing.T) {
	pg := simtest.StartDedicatedPostgres18(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	m, err := OpenMigrator(ctx, pg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	exec := func(sql string) {
		t.Helper()
		if _, err := m.db.ExecContext(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	open := func(role string) *PGStore {
		t.Helper()
		u, err := url.Parse(pg.DSN)
		if err != nil {
			t.Fatal(err)
		}
		if role != "" {
			u.User = url.UserPassword(role, "test-pass")
		}
		st, err := Open(ctx, u.String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(st.Close)
		return st
	}
	owner := open("")
	if err = owner.GrantRuntimeRole(ctx, "game"); !errors.Is(err, ErrIncompatibleSchema) {
		t.Fatalf("unmigrated: %v", err)
	}
	if err = m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	// A new game table must be classified before its migration ships.
	var missing []string
	err = owner.pool.QueryRow(ctx, `SELECT ARRAY(
   SELECT relname::text FROM pg_class WHERE relnamespace='public'::regnamespace
    AND relkind IN ('r','p','v','m') AND NOT relname=ANY($1::text[]))`, runtimeRelations()).Scan(&missing)
	if err != nil || len(missing) != 0 {
		t.Fatalf("unclassified game relations: %v, %v", missing, err)
	}
	exec(`CREATE ROLE game LOGIN PASSWORD 'test-pass';
 CREATE ROLE observer NOLOGIN;
 CREATE ROLE "Odd""Name" LOGIN PASSWORD 'test-pass';
 CREATE ROLE delegate LOGIN PASSWORD 'test-pass';
 CREATE ROLE "PUBLIC" LOGIN;
 REVOKE USAGE ON SCHEMA public FROM PUBLIC;
 REVOKE CONNECT ON DATABASE voxtest FROM PUBLIC`)
	for _, role := range []string{"", "PUBLIC", "public", "vox", "observer", "game\x00other", strings.Repeat("x", 64), "nonexistent_secret", "game, delegate"} {
		if err = owner.GrantRuntimeRole(ctx, role); !errors.Is(err, ErrRuntimeRole) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("invalid role %q: %v", role, err)
		}
	}
	// A late post-grant failure must roll back even CONNECT and USAGE.
	exec("GRANT UPDATE (kind) ON ledger TO game")
	if err = owner.GrantRuntimeRole(ctx, "game"); !errors.Is(err, ErrRuntimeRole) {
		t.Fatalf("over-granted: %v", err)
	}
	var leaked bool
	err = m.db.QueryRowContext(ctx, `SELECT has_table_privilege('game','characters','UPDATE')
 OR has_schema_privilege('game','public','USAGE') OR has_database_privilege('game',current_database(),'CONNECT')
 OR has_table_privilege('delegate','ledger','SELECT')`).Scan(&leaked)
	if err != nil || leaked {
		t.Fatalf("partial grant: %v, %v", leaked, err)
	}
	exec("REVOKE UPDATE (kind) ON ledger FROM game")
	for _, role := range []string{"game", "game", `Odd"Name`} {
		if err = owner.GrantRuntimeRole(ctx, role); err != nil {
			t.Fatalf("grant: %v", err)
		}
	}
	game := open("game")
	odd := open(`Odd"Name`)
	for role, st := range map[string]*PGStore{"game": game, `Odd"Name`: odd} {
		if err = st.VerifyRuntimeRole(ctx, role); err != nil {
			t.Fatalf("verify: %v", err)
		}
		if err = st.VerifySchema(ctx); err != nil {
			t.Fatal(err)
		}
	}
	setRole, err := Open(ctx, pg.DSN+"&role=game", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer setRole.Close()
	for _, st := range []*PGStore{owner, odd, setRole} {
		if err = st.VerifyRuntimeRole(ctx, "game"); !errors.Is(err, ErrRuntimeRole) {
			t.Fatalf("wrong identity: %v", err)
		}
	}
	if err = game.GrantRuntimeRole(ctx, `Odd"Name`); !errors.Is(err, ErrRuntimeRole) {
		t.Fatalf("non-owner grant: %v", err)
	}
	exec("GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO delegate WITH GRANT OPTION")
	exec("GRANT USAGE ON SCHEMA public TO delegate WITH GRANT OPTION; GRANT CONNECT ON DATABASE voxtest TO delegate WITH GRANT OPTION")
	if err = open("delegate").GrantRuntimeRole(ctx, "game"); !errors.Is(err, ErrRuntimeRole) {
		t.Fatalf("delegated grants are not ownership: %v", err)
	}
	for _, change := range [][2]string{
		{"REVOKE UPDATE ON characters FROM game", "GRANT UPDATE ON characters TO game"},
		{"REVOKE SELECT ON service_products FROM game", "GRANT SELECT ON service_products TO game"},
		{"GRANT DELETE ON kills TO PUBLIC", "REVOKE DELETE ON kills FROM PUBLIC"},
		{"GRANT TRUNCATE ON ledger TO game", "REVOKE TRUNCATE ON ledger FROM game"},
		{"GRANT UPDATE(price) ON shop_listings TO game", "REVOKE UPDATE(price) ON shop_listings FROM game"},
		{"GRANT SELECT ON kills TO game WITH GRANT OPTION", "REVOKE GRANT OPTION FOR SELECT ON kills FROM game"},
		{"GRANT CREATE ON DATABASE voxtest TO game", "REVOKE CREATE ON DATABASE voxtest FROM game"},
		{"GRANT CREATE ON SCHEMA public TO game", "REVOKE CREATE ON SCHEMA public FROM game"},
		{"GRANT UPDATE ON SEQUENCE accounts_id_seq TO game", "REVOKE UPDATE ON SEQUENCE accounts_id_seq FROM game"},
		{"GRANT observer TO game WITH INHERIT FALSE", "REVOKE observer FROM game"},
		{"ALTER ROLE game CREATEDB", "ALTER ROLE game NOCREATEDB"},
		{"ALTER ROLE game BYPASSRLS", "ALTER ROLE game NOBYPASSRLS"},
		{"ALTER ROLE game NOLOGIN", "ALTER ROLE game LOGIN"},
	} {
		exec(change[0])
		if err = game.VerifyRuntimeRole(ctx, "game"); !errors.Is(err, ErrRuntimeRole) {
			t.Fatalf("%s: %v", change[0], err)
		}
		exec(change[1])
		if err = game.VerifyRuntimeRole(ctx, "game"); err != nil {
			t.Fatalf("%s: %v", change[1], err)
		}
	}
	if err = game.ClaimWorld(ctx); err != nil {
		t.Fatal(err)
	}
	if err = owner.GrantRuntimeRole(ctx, "game"); !errors.Is(err, ErrWorldInUse) {
		t.Fatalf("live world: %v", err)
	}
}
