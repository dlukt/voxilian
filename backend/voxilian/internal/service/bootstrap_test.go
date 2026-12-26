package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jwk"

	"github.com/dlukt/voxilian/internal/config"
	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

func TestMain(m *testing.M) { simtest.RunWithPostgres(m) }

type fixture struct {
	cfg     config.Config
	key     *rsa.PrivateKey
	fetches atomic.Int32
	fail    atomic.Bool
}

func isolatedConfig(t *testing.T) config.Config {
	t.Helper()
	return testConfig(simtest.StartPostgres18(t))
}

func testConfig(pg *simtest.Postgres) config.Config {
	cfg := config.Defaults()
	cfg.WSBind = "127.0.0.1:0"
	cfg.WorldConstantsPath = "../../world.toml"
	cfg.SeedDataDir = "../../seed"
	cfg.PGDSN = pg.DSN
	cfg.WorkerID = 37
	return cfg
}

func serviceFixture(t *testing.T) *fixture {
	t.Helper()
	return fixtureOn(t, simtest.StartPostgres18(t))
}

func fixtureOn(t *testing.T, pg *simtest.Postgres) *fixture {
	t.Helper()
	f := &fixture{cfg: testConfig(pg)}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f.key = key
	pub, err := jwk.PublicKeyOf(key)
	if err != nil {
		t.Fatal(err)
	}
	if err = pub.Set(jwk.KeyIDKey, "test"); err != nil {
		t.Fatal(err)
	}
	if err = pub.Set(jwk.AlgorithmKey, jwa.RS256()); err != nil {
		t.Fatal(err)
	}
	set := jwk.NewSet()
	if err = set.AddKey(pub); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.fetches.Add(1)
		if r.URL.Path != "/keys" || f.fail.Load() {
			http.Error(w, "key-fetch-secret", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(set)
	}))
	t.Cleanup(server.Close)
	f.cfg.OIDC.Issuer = server.URL + "/realms/voxilian"
	f.cfg.OIDC.JWKSURL = server.URL + "/keys"
	return f
}

func (f *fixture) migrate(t *testing.T) {
	t.Helper()
	m, err := store.OpenMigrator(t.Context(), f.cfg.PGDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) seed(t *testing.T) {
	t.Helper()
	c, err := content.Load(f.cfg.SeedDataDir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), f.cfg.PGDSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err = c.Seed(t.Context(), st, false); err != nil {
		t.Fatal(err)
	}
}

func TestBootstrapRollback(t *testing.T) {
	ctx := t.Context()
	f := serviceFixture(t)
	control, err := pgx.Connect(ctx, f.cfg.PGDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close(ctx)
	released := func() {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			var n int
			if err := control.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend'").Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("retained %d connections", n)
			}
			time.Sleep(time.Millisecond)
		}
	}
	var out bytes.Buffer
	failed := func(c config.Config, stage string) error {
		t.Helper()
		env, err := bootstrap(ctx, c, &out)
		if err == nil || env != nil || !strings.Contains(err.Error(), stage) {
			t.Fatalf("expected %s failure, got %v", stage, err)
		}
		for _, secret := range []string{"key-fetch-secret", "dsn-secret", f.cfg.PGDSN} {
			if strings.Contains(err.Error()+out.String(), secret) {
				t.Fatal("sensitive diagnostic")
			}
		}
		released()
		return err
	}
	broken := f.cfg
	broken.PGDSN = "postgres://dsn-secret@%zz"
	failed(broken, "database")
	broken.WorldConstantsPath = "missing"
	failed(broken, "world")
	broken.OIDC.Issuer = ""
	failed(broken, "config")
	if err := failed(f.cfg, "migration"); !errors.Is(err, store.ErrIncompatibleSchema) {
		t.Fatal(err)
	}
	f.migrate(t)
	broken = f.cfg
	for _, role := range []string{"dsn-secret", "vox"} {
		broken.PGRuntimeRole = role
		if err := failed(broken, "runtime database permissions"); !errors.Is(err, store.ErrRuntimeRole) {
			t.Fatal(err)
		}
	}
	failed(f.cfg, "content")
	if f.fetches.Load() != 0 {
		t.Fatal("fetched keys before local checks")
	}
	f.seed(t)
	f.fail.Store(true)
	failed(f.cfg, "keys")
	f.fail.Store(false)
	for _, mode := range []uint8{world.ModeClassic, world.ModeProcedural} {
		if mode == world.ModeProcedural {
			f.cfg.World = config.WorldConfig{Mode: "procedural", Seed: 1<<63 + 5}
		}
		b, err := bootstrap(ctx, f.cfg, &out)
		if err != nil {
			t.Fatal(err)
		}
		if b.world.Info() != (world.Info{Mode: mode, Version: world.Version, Seed: f.cfg.World.Seed}) || !b.keys.Ready() || b.availability.Ready() || b.characters == nil || b.catalog == nil || b.rng == nil || b.clock == nil {
			t.Fatal("incomplete or prematurely ready service")
		}
		id, err := b.ids.Next()
		_, worker, _ := id.Split()
		if err != nil || int(worker) != f.cfg.WorkerID {
			t.Fatal(worker, err)
		}
		if err = b.availability.Check(ctx); err != nil || !b.availability.Ready() {
			t.Fatal(err)
		}
		b.close()
		if b.availability.Ready() {
			t.Fatal("closed service ready")
		}
		released()
	}
	if f.fetches.Load() != 3 {
		t.Fatal(f.fetches.Load())
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := bootstrap(canceled, f.cfg, &out); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
