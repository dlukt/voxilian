package service

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func testGame(t *testing.T) (*game, *fixture) {
	t.Helper()
	f := serviceFixture(t)
	f.cfg.World.Mode = "procedural"
	f.cfg.World.Seed = 611
	return startTestGame(t, f.boot(t)), f
}

func startTestGame(t *testing.T, b *environment) *game {
	t.Helper()
	r, err := assemble(t.Context(), b)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.live.Close)
	g, err := newGame(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = g.shutdown(ctx)
		select {
		case <-g.closed:
		case <-ctx.Done():
			t.Error("incomplete cleanup")
		}
	})
	if err = g.start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return g
}

func playForShutdown(t *testing.T, g *game, f *fixture) (int64, int64) {
	t.Helper()
	ts := httptest.NewServer(g.edge)
	t.Cleanup(ts.Close)
	_, id := g.newCharacterForTest(t, "finch", "Finch")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	c := connectClient(t, ctx, "ws"+strings.TrimPrefix(ts.URL, "http"))
	c.hello(f.token(t, "finch", false))
	c.enter()
	c.move(1, sim.MoveDirRight)
	pos := c.move(2, 0)
	if pos.X <= 0 {
		t.Fatal(pos)
	}
	return id, int64(pos.X)
}

func TestShutdownPlayerWritePG(t *testing.T) {
	for _, release := range []bool{true, false} {
		name := "commit"
		if !release {
			name = "deadline"
		}
		t.Run(name, func(t *testing.T) {
			g, f := testGame(t)
			id, want := playForShutdown(t, g, f)
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			lock, err := pgx.Connect(ctx, g.cfg.PGDSN)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close(context.Background())
			tx, err := lock.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			if _, err = tx.Exec(ctx, "SELECT id FROM characters WHERE id=$1 FOR UPDATE", id); err != nil {
				t.Fatal(err)
			}
			check, err := pgx.Connect(ctx, g.cfg.PGDSN)
			if err != nil {
				t.Fatal(err)
			}
			defer check.Close(context.Background())
			budget := 6 * time.Second
			if !release {
				budget = time.Second
			}
			drain, stop := context.WithTimeout(ctx, budget)
			defer stop()
			result := make(chan error, 1)
			go func() { result <- g.shutdown(drain) }()
			waitFor(t, "server-side save blocked on lock", func() bool {
				var waiting bool
				if err := check.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1::int=ANY(pg_blocking_pids(pid)) AND query ILIKE '%UPDATE characters%')`, int32(lock.PgConn().PID())).Scan(&waiting); err != nil {
					t.Fatal(err)
				}
				return waiting
			})
			if g.availability.Ready() || g.presence.Len() != 1 || g.sessions.GuardCount() != 1 {
				t.Fatal("retirement order")
			}
			assertMetrics(t, g.worldRuntime, "voxilian_ws_sessions 1")
			if release {
				// A concurrent observer's budget cannot shorten the shared
				// deadline chosen by the shutdown coordinator.
				observer, stopObserver := context.WithCancel(ctx)
				stopObserver()
				if err := g.shutdown(observer); !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				select {
				case <-g.owner.done:
					t.Fatal("observer canceled owner")
				default:
				}
			}
			select {
			case <-result:
				t.Fatal("shutdown before final save")
			default:
			}
			if release {
				if err := tx.Rollback(ctx); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err = <-result:
				if release && err != nil || !release && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal(err)
				}
			case <-time.After(budget + time.Second):
				t.Fatal("exceeded shared deadline")
			}
			select {
			case <-g.closed:
			case <-ctx.Done():
				t.Fatal("did not join workers")
			}
			if !release {
				if err := tx.Rollback(ctx); err != nil {
					t.Fatal(err)
				}
				want = 0
			} else if g.sessions.Len() != 0 || g.presence.Len() != 0 || g.saver.TrackedCount() != 0 {
				t.Fatal("reported success before retirement")
			}
			assertMetrics(t, g.worldRuntime, "voxilian_ws_sessions 0")
			if g.sessions.GuardCount() != 0 {
				t.Fatal("held guard after exit")
			}
			next, err := store.Open(ctx, g.cfg.PGDSN, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer next.Close()
			if err = next.ClaimWorld(ctx); err != nil {
				t.Fatal("ownership leak", err)
			}
			saved, err := next.LoadPlayerBootstrapRecovery(ctx, id)
			if err != nil || saved.PosX != want || release != (saved.ExpectedRevision > 0) {
				t.Fatal("recovered a different outcome", saved.PosX, want, saved.ExpectedRevision, err)
			}
			if again := g.shutdown(ctx); (again != nil) == release {
				t.Fatal("changed terminal outcome", again)
			}
		})
	}
}

func TestShutdownJoinsExistingReservation(t *testing.T) {
	g, _ := testGame(t)
	work, err := g.deaths.ReserveImmediateDeath()
	if err != nil {
		t.Fatal(err)
	}
	defer work.CancelImmediateDeathWork()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- g.shutdown(ctx) }()
	waitFor(t, "sealed executor", func() bool {
		permit, err := g.deaths.ReserveImmediateDeath()
		if err != nil {
			return true
		}
		permit.CancelImmediateDeathWork()
		return false
	})
	select {
	case <-result:
		t.Fatal("lost reservation")
	default:
	}
	if pending, err := g.engine.EnqueueResolvePending(ctx); err != nil || pending {
		t.Fatal("owner stopped before workers", err)
	}
	work.CancelImmediateDeathWork()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}
