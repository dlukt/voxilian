//go:build unix

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/simtest"
)

type loadDatabase struct {
	Version                                  string
	VersionNumber                            int
	Fsync, FullPageWrites, SynchronousCommit string
}

func (d loadDatabase) valid() bool {
	return d.VersionNumber/10000 == 18 && d.Fsync == "on" && d.FullPageWrites == "on" && d.SynchronousCommit == "on"
}

func inspectLoadDatabase(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (loadDatabase, error) {
	var d loadDatabase
	err := q.QueryRow(ctx, `SELECT current_setting('server_version'),current_setting('server_version_num')::integer,
 current_setting('fsync'),current_setting('full_page_writes'),current_setting('synchronous_commit')`).Scan(&d.Version, &d.VersionNumber, &d.Fsync, &d.FullPageWrites, &d.SynchronousCommit)
	if err == nil && !d.valid() {
		err = errors.New("load database requires PostgreSQL 18 with durable commits")
	}
	return d, err
}

func loadDatabaseSettings(t *testing.T, ctx context.Context, f *fixture) loadDatabase {
	t.Helper()
	db, err := pgx.Connect(ctx, f.cfg.PGDSN)
	if err != nil {
		t.Fatal("load database unavailable")
	}
	defer db.Close(ctx)
	info, err := inspectLoadDatabase(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestLoadDatabasePG(t *testing.T) {
	ctx := t.Context()
	pg := simtest.StartDurablePostgres18(t)
	db, err := pgx.Connect(ctx, pg.DSN)
	if err != nil {
		t.Fatal("database unavailable")
	}
	defer db.Close(ctx)
	info, err := inspectLoadDatabase(ctx, db)
	if err != nil || !info.valid() {
		t.Fatal(info, err)
	}
	t.Logf("database settings %+v", info)
	for _, key := range []string{"fsync", "wal", "version"} {
		changed := info
		switch key {
		case "fsync":
			changed.Fsync = "off"
		case "wal":
			changed.FullPageWrites = "off"
		case "version":
			changed.VersionNumber = 170000
		}
		if changed.valid() {
			t.Error("allowed", key)
		}
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SET LOCAL synchronous_commit=off"); err != nil {
		t.Fatal(err)
	}
	if changed, err := inspectLoadDatabase(ctx, tx); err == nil || changed.valid() {
		t.Fatal("accepted asynchronous WAL", changed)
	}
}
