package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Closing the client socket does not acknowledge server-side cleanup.
// Wait on a fresh transaction from the independent control connection.
// Its exclusive lock ends with this statement. The real operations
// below still use the same fail-fast path as production.
func (f *claimFixture) waitRelease(t *testing.T) {
	t.Helper()
	if _, err := f.control.Exec(f.ctx, "SELECT pg_advisory_xact_lock(1448627278,1)"); err != nil {
		t.Fatalf("world lock not released: %v", err)
	}
}

func TestReleaseOfflinePG(t *testing.T) {
	f := newClaimFixture(t)
	ctx := f.ctx
	m, err := OpenMigrator(ctx, f.control.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	seed := func() error { return f.second.UpsertCatalogBatch(ctx, seedBatch(), false) }
	if err = f.first.ClaimWorld(ctx); err != nil {
		t.Fatal(err)
	}
	if err = seed(); !errors.Is(err, ErrWorldInUse) {
		t.Fatalf("seed while running: %v", err)
	}
	if err = m.Down(ctx); !errors.Is(err, ErrWorldInUse) {
		t.Fatalf("rollback while running: %v", err)
	}
	if _, err = m.Status(ctx); err != nil {
		t.Fatal(err)
	}
	if err = m.Up(ctx); err != nil {
		t.Fatal("current schema check", err)
	}
	f.first.Close()
	f.waitRelease(t)
	if err = seed(); err != nil {
		t.Fatal(err)
	}
	// A normal SQL error must also unlock the still-healthy session.
	if _, err = f.control.Exec(ctx, "CREATE VIEW keep_listing AS SELECT * FROM service_listings"); err != nil {
		t.Fatal(err)
	}
	if err = m.Down(ctx); err == nil || errors.Is(err, ErrWorldInUse) {
		t.Fatal("expected dependency failure", err)
	}
	if _, err = f.control.Exec(ctx, `DO $$ BEGIN
  IF NOT pg_try_advisory_xact_lock(1448627278,1) THEN
   RAISE EXCEPTION 'deployment lock leaked on rollback';
  END IF;
 END $$; DROP VIEW keep_listing`); err != nil {
		t.Fatal(err)
	}
	if err = m.Down(ctx); err != nil {
		t.Fatal(err)
	}
	if err = f.second.ClaimWorld(ctx); err != nil {
		t.Fatal(err)
	}
	if err = m.Up(ctx); !errors.Is(err, ErrWorldInUse) {
		t.Fatalf("pending upgrade while running: %v", err)
	}
	f.second.Close()
	f.waitRelease(t)
	if err = m.Up(ctx); err != nil {
		t.Fatal(err)
	}
}

// Hold a relation so the real migration or seed is inside its writing
// transaction. Admission must fail until that exact connection releases
// the deployment lock, including after cancellation.
func TestReleaseExcludesClaimPG(t *testing.T) {
	for _, op := range []string{"rollback", "seed"} {
		t.Run(op, func(t *testing.T) {
			f := newClaimFixture(t)
			ctx := f.ctx
			m, err := OpenMigrator(ctx, f.control.Config().ConnString())
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			tx, err := f.control.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			if _, err = tx.Exec(ctx, "LOCK TABLE service_listings, spell_protos IN ACCESS EXCLUSIVE MODE"); err != nil {
				t.Fatal(err)
			}
			work, cancel := context.WithCancel(ctx)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				if op == "rollback" {
					done <- m.Down(work)
					return
				}
				done <- f.second.UpsertCatalogBatch(work, seedBatch(), false)
			}()
			for {
				var blocked bool
				err = m.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
   WHERE datname=current_database() AND $1::int=ANY(pg_blocking_pids(pid)))`, int32(f.control.PgConn().PID())).Scan(&blocked)
				if err != nil {
					t.Fatal(err)
				}
				if blocked {
					break
				}
				select {
				case err = <-done:
					t.Fatalf("operation exited before blocking: %v", err)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-time.After(5 * time.Millisecond):
				}
			}
			if err = f.first.ClaimWorld(ctx); !errors.Is(err, ErrWorldInUse) {
				t.Fatalf("claim during %s: %v", op, err)
			}
			cancel()
			select {
			case err = <-done:
				if err == nil {
					t.Fatal("canceled operation succeeded")
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if err = tx.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			f.waitRelease(t)
			if err = f.first.ClaimWorld(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
}
