package persist

import (
	"context"
	"errors"
	"io"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/observe"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/jackc/pgx/v5"
)

// Interrupt only connections to the test's own disposable database.
// A separate control session survives to re-enable this database.
type tradeOutage struct {
	conn           *pgx.Conn
	name, database string
}

func isolateTrade(t *testing.T, g *tradeFixture) tradeOutage {
	t.Helper()
	cfg := g.pool.Config().ConnConfig.Copy()
	if !strings.HasPrefix(cfg.Database, "voxtest_") {
		t.Fatal("requires an isolated test database")
	}
	database := cfg.Database
	cfg.Database = "voxtest"
	control, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	o := tradeOutage{control, pgx.Identifier{database}.Sanitize(), database}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = control.Exec(ctx, "ALTER DATABASE "+o.name+" ALLOW_CONNECTIONS true")
		_ = control.Close(ctx)
	})
	return o
}
func (o tradeOutage) down(ctx context.Context) error {
	if _, err := o.conn.Exec(ctx, "ALTER DATABASE "+o.name+" ALLOW_CONNECTIONS false"); err != nil {
		return err
	}
	_, err := o.conn.Exec(ctx, `SELECT pg_terminate_backend(pid,5000) FROM pg_stat_activity
 WHERE datname=$1 AND backend_type='client backend' AND pid<>pg_backend_pid()`, o.database)
	return err
}
func (o tradeOutage) up(t *testing.T) {
	t.Helper()
	if _, err := o.conn.Exec(t.Context(), "ALTER DATABASE "+o.name+" ALLOW_CONNECTIONS true"); err != nil {
		t.Fatal(err)
	}
}

// The underlying Store and commit are real. Drop only the returned
// acknowledgement at the Store boundary and make the DB unreachable.
type missingTradeReceipt struct {
	store  *store.PGStore
	outage tradeOutage
}

func (l missingTradeReceipt) CommitTransfer(ctx context.Context, r store.TransferRequest) (store.TransferResult, error) {
	if _, err := l.store.CommitTransfer(ctx, r); err != nil {
		return store.TransferResult{}, err
	}
	if err := l.outage.down(ctx); err != nil {
		return store.TransferResult{}, err
	}
	return store.TransferResult{}, io.ErrUnexpectedEOF
}

func TestTradeOutageRecoveryPG(t *testing.T) {
	for _, committed := range []bool{false, true} {
		name := "before_commit"
		if committed {
			name = "after_commit"
		}
		t.Run(name, func(t *testing.T) {
			g := liveTraders(t)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			o := isolateTrade(t, g)
			monitor := observe.NewAvailability(observe.NewReadiness(), g.p.store.Ping, time.Now)
			if err := monitor.Check(ctx); err != nil {
				t.Fatal(err)
			}
			g.p.Ready = monitor.Ready
			initial := g.ownership(t, false)
			want := maps.Clone(initial)
			expectedRows := 0
			req := g.terms(t)
			var err error
			if committed {
				g.p.transfers = missingTradeReceipt{g.p.store, o}
				err = g.p.Trade(ctx, req)
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatal(err)
				}
				passLot(t, want, g.bag, g.a, g.b)
				passLot(t, want, g.coins, g.b, g.a)
				expectedRows = 2
			} else {
				// Force the transaction to wait AFTER character and item writes
				// and BEFORE any audit entry can be inserted.
				tx, e := g.pool.Begin(ctx)
				if e != nil {
					t.Fatal(e)
				}
				defer tx.Rollback(context.Background())
				if _, e = tx.Exec(ctx, "LOCK TABLE ledger IN ACCESS EXCLUSIVE MODE"); e != nil {
					t.Fatal(e)
				}
				done := make(chan error, 1)
				go func() { done <- g.p.Trade(ctx, req) }()
				var pid int32
				for {
					e = o.conn.QueryRow(ctx, `SELECT pid FROM pg_stat_activity WHERE datname=$1
       AND wait_event_type='Lock' AND query LIKE '%INSERT INTO ledger%' LIMIT 1`, o.database).Scan(&pid)
					if e == nil {
						break
					}
					if !errors.Is(e, pgx.ErrNoRows) {
						t.Fatal(e)
					}
					select {
					case e := <-done:
						t.Fatal("not blocked", e)
					case <-time.After(5 * time.Millisecond):
					}
				}
				if _, e = o.conn.Exec(ctx, "SELECT pg_terminate_backend($1,5000)", pid); e != nil {
					t.Fatal(e)
				}
				if e = o.down(ctx); e != nil {
					t.Fatal(e)
				}
				err = <-done
				_ = tx.Rollback(ctx)
				g.pool.Reset()
			}
			if !errors.Is(err, sim.ErrPlayerRecoveryRequired) || len(g.events) != 0 {
				t.Fatal(err, len(g.events))
			}
			if err := monitor.Check(ctx); err == nil || monitor.Ready() || !monitor.AllowMovement() {
				t.Fatal("availability", err)
			}
			if err := g.p.Trade(ctx, req); !errors.Is(err, sim.ErrPersistenceUnavailable) {
				t.Fatal(err)
			}
			for _, pid := range []sim.EntityID{g.x, g.y} {
				if _, e := g.e.EnqueuePlayerView(ctx, pid); !errors.Is(e, sim.ErrPlayerRecoveryRequired) {
					t.Fatal(e)
				}
				if e := g.e.EnqueueRemoveEntity(ctx, pid); e != nil {
					t.Fatal(e)
				}
			}
			if err := g.p.Release(ctx, g.a); err == nil {
				t.Fatal("released fenced roots while offline")
			}
			o.up(t)
			if err := monitor.Check(ctx); err != nil {
				t.Fatal(err)
			}
			for _, owner := range []int64{g.a, g.b} {
				if err := g.p.Release(ctx, owner); err != nil {
					t.Fatal(err)
				}
			}
			if g.p.saver.TrackedCount() != 0 {
				t.Fatal("leaked gates")
			}
			g.reconcileLedger(t, initial, want, expectedRows)
			for i, owner := range []int64{g.a, g.b} {
				boot, e := g.p.LoadPlayerBootstrap(ctx, owner)
				if e != nil {
					t.Fatal(e)
				}
				s, e := g.e.EnqueueAddPlayerEntityWithRecovery(ctx, boot)
				if e != nil {
					t.Fatal(e)
				}
				if i == 0 {
					g.x = s.ID
				} else {
					g.y = s.ID
				}
			}
			if got := g.ownership(t, true); !maps.Equal(got, want) {
				t.Fatal("recovered", got, want)
			}
			if err := g.p.Trade(ctx, req); err == nil {
				t.Fatal("replayed after reconnect")
			}
			g.reconcileLedger(t, initial, want, expectedRows)
		})
	}
}
