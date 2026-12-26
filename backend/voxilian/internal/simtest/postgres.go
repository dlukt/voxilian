package simtest

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

// Postgres is always backed by a disposable container, never a DSN
// provided by the developer's environment.
type Postgres struct {
	ctr *postgres.PostgresContainer
	DSN string
}

// ContainerIdentity locates the disposable database for local resource
// measurements. The caller must also verify the container's cgroup ID.
func (pg *Postgres) ContainerIdentity(ctx context.Context) (int, string, error) {
	state, err := pg.ctr.State(ctx)
	if err != nil {
		return 0, "", err
	}
	if state == nil || !state.Running || state.Pid <= 0 {
		return 0, "", fmt.Errorf("database container is not running")
	}
	return state.Pid, pg.ctr.GetContainerID(), nil
}

type cluster struct {
	mu     sync.Mutex
	server *Postgres
	next   uint64
}

var shared *cluster

// RunWithPostgres is for TestMain in database-heavy test packages.
// Start the server lazily so pure tests work without a Docker daemon.
// Each call to StartPostgres18 still gets a pristine database, even
// inside parallel subtests and repeated test runs in one process.
func RunWithPostgres(m *testing.M) {
	shared = new(cluster)
	code := m.Run()
	if shared.server != nil {
		if err := shared.server.terminate(); err != nil {
			fmt.Fprintf(os.Stderr, "simtest: terminate postgres: %v\n", err)
			code = 1
		}
	}
	os.Exit(code)
}

func (pg *Postgres) terminate() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return pg.ctr.Terminate(ctx)
}

// databaseCommand runs only fixed DDL built from an internal counter
// in the disposable cluster. It cannot reach the user's PostgreSQL.
func (pg *Postgres) databaseCommand(sql string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	code, out, err := pg.ctr.Exec(ctx, []string{"psql", "-X", "-U", "vox", "-d", "voxtest", "-v", "ON_ERROR_STOP=1", "-c", sql})
	if err != nil {
		return err
	}
	if code != 0 {
		b, _ := io.ReadAll(io.LimitReader(out, 1024))
		return fmt.Errorf("psql: exit %d: %s", code, b)
	}
	return nil
}

func (c *cluster) reserve(t *testing.T) (*Postgres, string) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.server == nil {
		c.server = startCluster(t)
	}
	c.next++
	return c.server, fmt.Sprintf("voxtest_%d", c.next)
}

// StartPostgres18 returns an isolated database and registers cleanup.
func StartPostgres18(t *testing.T) *Postgres {
	t.Helper()
	if shared == nil {
		return StartDedicatedPostgres18(t)
	}
	server, name := shared.reserve(t)
	u, err := url.Parse(server.DSN)
	if err != nil {
		t.Fatal("simtest: invalid container connection string")
	}
	if err := server.databaseCommand("CREATE DATABASE " + name + " TEMPLATE template0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.databaseCommand("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Errorf("simtest: drop database: %v", err)
		}
	})
	u.Path = "/" + name
	return &Postgres{ctr: server.ctr, DSN: u.String()}
}

// StartDedicatedPostgres18 is for tests that change cluster-wide state
// such as role membership or server availability.
func StartDedicatedPostgres18(t *testing.T) *Postgres {
	t.Helper()
	return dedicated(t)
}

// StartDurablePostgres18 opts out of the module's test-only fsync
// shortcut. Always isolate these settings from package-level clusters.
func StartDurablePostgres18(t *testing.T) *Postgres {
	t.Helper()
	return dedicated(t, testcontainers.WithCmd("postgres", "-c", "fsync=on", "-c", "full_page_writes=on", "-c", "synchronous_commit=on"))
}

func dedicated(t *testing.T, opts ...testcontainers.ContainerCustomizer) *Postgres {
	t.Helper()
	pg := startCluster(t, opts...)
	t.Cleanup(func() {
		if err := pg.terminate(); err != nil {
			t.Errorf("simtest: terminate postgres: %v", err)
		}
	})
	return pg
}

func startCluster(t *testing.T, opts ...testcontainers.ContainerCustomizer) *Postgres {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	base := []testcontainers.ContainerCustomizer{postgres.WithDatabase("voxtest"), postgres.WithUsername("vox"), postgres.WithPassword("voxtest"), postgres.BasicWaitStrategies()}
	ctr, err := postgres.Run(ctx, "postgres:18-alpine", append(base, opts...)...)
	if err != nil {
		t.Fatalf("simtest: start postgres:18-alpine: %v", err)
	}
	pg := &Postgres{ctr: ctr}
	pg.DSN, err = ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		_ = pg.terminate()
		t.Fatalf("simtest: postgres connection string: %v", err)
	}
	return pg
}
