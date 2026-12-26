package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/simtest"
)

type claimFixture struct {
	ctx           context.Context
	first, second *PGStore
	control       *pgx.Conn
}

func newClaimFixture(t *testing.T) *claimFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	pg := simtest.StartPostgres18(t)
	m, err := OpenMigrator(ctx, pg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	open := func() *PGStore {
		st, err := Open(ctx, pg.DSN, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(st.Close)
		return st
	}
	conn, err := pgx.Connect(ctx, pg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return &claimFixture{ctx, open(), open(), conn}
}

func (f *claimFixture) epoch(t *testing.T) string {
	t.Helper()
	var epoch string
	if err := f.control.QueryRow(f.ctx, "SELECT epoch FROM world_owner").Scan(&epoch); err != nil {
		t.Fatal(err)
	}
	return epoch
}

// Only connections to this test's disposable database holding the
// world lock can be interrupted. Keep one backend to test partial loss.
func (f *claimFixture) dropSessions(t *testing.T, except uint32) int {
	t.Helper()
	rows, err := f.control.Query(f.ctx, `SELECT pg_terminate_backend(pid,5000) FROM pg_locks
 WHERE locktype='advisory' AND database=(SELECT oid FROM pg_database WHERE datname=current_database())
 AND classid=1448627278 AND objid=1 AND objsubid=2 AND granted AND pid<>$1`, int32(except))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var stopped bool
		if err := rows.Scan(&stopped); err != nil || !stopped {
			t.Fatal("could not end test session", err)
		}
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWorldClaimLifecycle(t *testing.T) {
	f := newClaimFixture(t)
	ctx, a, b := f.ctx, f.first, f.second
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := a.ClaimWorld(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := a.ClaimWorld(ctx); err != nil {
		t.Fatal(err)
	}
	first := f.epoch(t)
	deny := func() {
		t.Helper()
		if err := b.ClaimWorld(ctx); !errors.Is(err, ErrWorldInUse) || f.epoch(t) != first {
			t.Fatal("double claim", err)
		}
	}
	deny()
	if err := a.ClaimWorld(ctx); !errors.Is(err, ErrWorldInUse) {
		t.Fatal("changed live identity", err)
	}
	// No pool session is required for protection while the owner is idle.
	a.pool.Reset()
	deny()
	conn, err := a.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if n := f.dropSessions(t, conn.Conn().PgConn().PID()); n < 1 {
		t.Fatal("missing dedicated connection")
	}
	// Losing the control connection cannot free the active writer.
	deny()
	conn.Release()
	a.pool.Reset()
	// A restored primary with this epoch permits the same process to
	// open fresh, independently guarded connections.
	for i := 0; ; i++ {
		if err = a.Ping(ctx); err == nil {
			break
		}
		if i >= 3 {
			t.Fatal(err)
		}
	}
	if f.epoch(t) != first {
		t.Fatal("replaced identity on reconnect")
	}
	deny()
	a.Close()
	for {
		err = b.ClaimWorld(ctx)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrWorldInUse) || ctx.Err() != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if f.epoch(t) == first {
		t.Fatal("stale claim reused")
	}
}

func TestReplacedWorldCannotWrite(t *testing.T) {
	f := newClaimFixture(t)
	ctx, a, b := f.ctx, f.first, f.second
	if err := a.ClaimWorld(ctx); err != nil {
		t.Fatal(err)
	}
	old := f.epoch(t)
	if n := f.dropSessions(t, 0); n < 2 {
		t.Fatal("unprotected pool", n)
	}
	if err := b.ClaimWorld(ctx); err != nil {
		t.Fatal(err)
	}
	// An ordinary game query must be fenced on reconnect, independent of
	// whether a readiness probe has observed the loss yet.
	for range 4 {
		if _, err := a.EnsureAccount(ctx, "stale", nil); err == nil {
			t.Fatal("stale write accepted")
		}
	}
	select {
	case <-a.OwnershipLost():
	case <-time.After(2 * time.Second):
		t.Fatal("silent replacement")
	}
	if err := a.Ping(ctx); !errors.Is(err, ErrWorldReplaced) {
		t.Fatal(err)
	}
	if _, err := b.AccountID(ctx, "stale"); !errors.Is(err, ErrAccountMissing) {
		t.Fatal(err)
	}
	if f.epoch(t) == old {
		t.Fatal("missing new epoch")
	}
	b.Close()
	if err := a.ClaimWorld(ctx); !errors.Is(err, ErrWorldReplaced) {
		t.Fatal("reclaimed after losing authority", err)
	}
	if _, err := a.EnsureAccount(ctx, "still-stale", nil); err == nil {
		t.Fatal("resumed without recovery")
	}
}
