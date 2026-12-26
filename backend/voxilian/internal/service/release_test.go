package service

import (
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

func TestAssembleRejectsChangedDeployment(t *testing.T) {
	ctx := t.Context()
	f := serviceFixture(t)
	dsn := simtest.StartDedicatedPostgres18(t).DSN
	f.cfg.PGDSN = dsn
	f.migrate(t)
	f.seed(t)
	control, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close(ctx)
	exec := func(t *testing.T, sql string) {
		t.Helper()
		if _, err := control.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, "CREATE ROLE game LOGIN PASSWORD 'test-pass'")
	owner, err := store.Open(ctx, dsn, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if err = owner.GrantRuntimeRole(ctx, "game"); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("game", "test-pass")
	f.cfg.PGDSN = u.String()
	f.cfg.PGRuntimeRole = "game"
	for _, change := range []string{"access", "catalog", "schema"} {
		t.Run(change, func(t *testing.T) {
			b, err := bootstrap(ctx, f.cfg, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			defer b.close()
			switch change {
			case "access":
				exec(t, "REVOKE INSERT ON ledger FROM game")
				defer exec(t, "GRANT INSERT ON ledger TO game")
			case "catalog":
				exec(t, "UPDATE shop_listings SET price=price+1 WHERE listing=2201")
				defer exec(t, "UPDATE shop_listings SET price=price-1 WHERE listing=2201")
			case "schema":
				// Keep privileges valid so this isolates the migration check.
				exec(t, "DELETE FROM goose_db_version WHERE version_id=1")
			}
			r, err := assemble(ctx, b)
			if r != nil {
				r.live.Close()
			}
			if err == nil || r != nil || b.availability.Ready() {
				t.Fatal("changed deployment admitted", err)
			}
			if change == "schema" && !errors.Is(err, store.ErrIncompatibleSchema) {
				t.Fatal(err)
			}
			if change == "access" && !errors.Is(err, store.ErrRuntimeRole) {
				t.Fatal(err)
			}
			if change == "catalog" && !strings.Contains(err.Error(), "content verification failed") {
				t.Fatal(err)
			}
		})
	}
}
