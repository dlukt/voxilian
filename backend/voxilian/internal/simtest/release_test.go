package simtest_test

import (
	"crypto/x509"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

func TestReleaseDatabaseTLS(t *testing.T) {
	ctx := t.Context()
	lab := simtest.NewReleaseLab(t)
	db := lab.Postgres(t)
	ctrl, err := pgx.Connect(ctx, db.Owner)
	if err != nil {
		t.Fatal("owner connection failed")
	}
	defer ctrl.Close(ctx)
	var tls, admin, fsync bool
	if err = ctrl.QueryRow(ctx, `SELECT ssl,rolsuper,current_setting('fsync')::boolean FROM pg_stat_ssl, pg_roles
  WHERE pid=pg_backend_pid() AND rolname=current_user`).Scan(&tls, &admin, &fsync); err != nil || !tls || admin || !fsync {
		t.Fatalf("SSL %t superuser %t fsync %t: %v", tls, admin, fsync, err)
	}
	bad := strings.Replace(db.Owner, "127.0.0.1", "localhost", 1)
	if c, err := pgx.Connect(ctx, bad); err == nil {
		c.Close(ctx)
		t.Fatal("wrong hostname accepted")
	} else {
		var mismatch x509.HostnameError
		if !errors.As(err, &mismatch) {
			t.Fatal("wrong host did not reach hostname verification")
		}
	}
	owner := store.Database{DSN: db.Owner, RequireVerifiedTLS: true}
	m, err := owner.OpenMigrator(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := owner.Open(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err = st.GrantRuntimeRole(ctx, simtest.GameRole); err != nil {
		t.Fatal(err)
	}
	game, err := (store.Database{DSN: db.Game, RequireVerifiedTLS: true}).Open(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	if err = game.VerifyRuntimeRole(ctx, simtest.GameRole); err != nil {
		t.Fatal(err)
	}
	for _, dsn := range []string{db.InternalGame, db.InternalOwner} {
		u, err := url.Parse(dsn)
		if err != nil || u.Host != "db.test:5432" || u.Query().Get("sslmode") != "verify-full" || u.Query().Get("sslrootcert") != simtest.ContainerCA {
			t.Fatal("incorrect internal service connection")
		}
	}
}
