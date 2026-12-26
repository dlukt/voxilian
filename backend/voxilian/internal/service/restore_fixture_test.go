//go:build unix

package service

import (
	"context"
	"crypto/rand"
	"io"
	"net/netip"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// The two servers share only the backup volume. A fresh archive is
// created by Docker for each run. Its mount on the clone is read-only.
// There is no flag or environment variable for a database or backup.
type archiveCluster struct {
	volume, secret, source, target string
	primary                        *postgres.PostgresContainer
}

func newArchiveCluster(t *testing.T, ctx context.Context) *archiveCluster {
	t.Helper()
	docker, err := testcontainers.NewDockerClientWithOpts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = docker.Close() })
	result, err := docker.VolumeCreate(ctx, client.VolumeCreateOptions{Labels: testcontainers.GenericLabels()})
	if err != nil || result.Volume.Name == "" {
		t.Fatal("creating isolated backup volume", err)
	}
	lab := &archiveCluster{volume: result.Volume.Name, secret: rand.Text()}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := docker.VolumeRemove(cleanup, lab.volume, client.VolumeRemoveOptions{}); err != nil {
			t.Error("backup cleanup", err)
		}
	})
	lab.primary, lab.source = lab.start(t, ctx, false)
	return lab
}

func (l *archiveCluster) start(t *testing.T, ctx context.Context, recovery bool) (*postgres.PostgresContainer, string) {
	t.Helper()
	storage := testcontainers.VolumeMount(l.volume, "/backup")
	storage.ReadOnly = recovery
	common := []testcontainers.ContainerCustomizer{
		postgres.WithUsername("fixture"), postgres.WithPassword(l.secret), postgres.WithDatabase("world"),
		testcontainers.WithMounts(storage),
		testcontainers.WithHostConfigModifier(func(h *container.HostConfig) {
			h.PortBindings = network.PortMap{network.MustParsePort("5432/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
		}),
	}
	if !recovery {
		common = append(common, testcontainers.WithEntrypoint("sh", "-ec", `
   mkdir /backup/wal
   chown postgres:postgres /backup /backup/wal
   exec docker-entrypoint.sh "$@"
  `, "source"),
			testcontainers.WithCmd("postgres", "-c", "fsync=on", "-c", "archive_mode=on",
				"-c", "archive_command=test ! -f /backup/wal/%f && cp %p /backup/wal/%f.part && mv /backup/wal/%f.part /backup/wal/%f"),
			postgres.BasicWaitStrategies())
	} else {
		common = append(common, testcontainers.WithEntrypoint("sh", "-ec", `
    test ! -e "$PGDATA/PG_VERSION"
    gosu postgres pg_verifybackup /backup/base
    mkdir -p "$PGDATA"
    cp -a /backup/base/. "$PGDATA/"
    touch "$PGDATA/recovery.signal"
    exec docker-entrypoint.sh "$@"
  `, "clone"),
			testcontainers.WithCmd("postgres", "-c", "fsync=on", "-c", "archive_mode=off", "-c", "hot_standby=off",
				"-c", "restore_command=cp /backup/wal/%f %p", "-c", "recovery_target_name=after_first_purchase", "-c", "recovery_target_action=promote"),
			testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections"), wait.ForListeningPort("5432/tcp")))
	}
	pg, err := postgres.Run(ctx, "postgres:18-alpine", common...)
	testcontainers.CleanupContainer(t, pg)
	if err != nil {
		t.Fatal("starting isolated PostgreSQL", err)
	}
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal("test connection unavailable")
	}
	return pg, dsn
}

func (l *archiveCluster) backup(t *testing.T, ctx context.Context) {
	t.Helper()
	code, out, err := l.primary.Exec(ctx, []string{"pg_basebackup", "-U", "fixture", "-D", "/backup/base", "-c", "fast", "-X", "stream", "-w"}, tcexec.WithUser("postgres"), tcexec.Multiplexed())
	if err != nil {
		t.Fatal("starting base backup", err)
	}
	if code != 0 {
		msg, _ := io.ReadAll(io.LimitReader(out, 1024))
		t.Fatalf("base backup failed (%d): %s", code, msg)
	}
}

func (l *archiveCluster) admin(t *testing.T, ctx context.Context) *pgx.Conn {
	t.Helper()
	db, err := pgx.Connect(ctx, l.source)
	if err != nil {
		t.Fatal("archive control connection failed")
	}
	return db
}

func (l *archiveCluster) mark(t *testing.T, ctx context.Context) {
	t.Helper()
	db := l.admin(t, ctx)
	defer db.Close(context.Background())
	if err := db.QueryRow(ctx, `SELECT pg_walfile_name(pg_create_restore_point('after_first_purchase'))`).Scan(&l.target); err != nil {
		t.Fatal(err)
	}
}

func (l *archiveCluster) restore(t *testing.T, ctx context.Context) string {
	t.Helper()
	db := l.admin(t, ctx)
	defer db.Close(context.Background())
	var last string
	if err := db.QueryRow(ctx, `SELECT pg_walfile_name(pg_switch_wal())`).Scan(&last); err != nil {
		t.Fatal(err)
	}
	for _, seg := range []string{l.target, last} {
		for {
			var done bool
			err := db.QueryRow(ctx, `SELECT (pg_stat_file('/backup/wal/'||$1::text,true)).size=pg_size_bytes(current_setting('wal_segment_size')) IS TRUE`, seg).Scan(&done)
			if err != nil {
				t.Fatal("archive segment check", err)
			}
			if done {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal("archive incomplete", ctx.Err())
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	_, url := l.start(t, ctx, true)
	clone, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal("recovered cluster not reachable")
	}
	defer clone.Close(context.Background())
	var promoted bool
	if err = clone.QueryRow(ctx, `SELECT NOT pg_is_in_recovery() AND timeline_id>1 FROM pg_control_checkpoint()`).Scan(&promoted); err != nil || !promoted {
		t.Fatal("not on an independent timeline", err)
	}
	return url
}
