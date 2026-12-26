//go:build unix

package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

// Tests observe the server waiting in PostgreSQL before signaling or
// releasing a write. Poll on a separate connection so PostgreSQL's
// transaction snapshot of pg_stat_activity cannot mask progress.
type blockedWrite struct {
	locker, observer *pgx.Conn
	tx               pgx.Tx
}

func controlDB(t *testing.T, ctx context.Context, dsn string) *pgx.Conn {
	t.Helper()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("opening test database")
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	return db
}

func holdWrite(t *testing.T, ctx context.Context, e executable, lockSQL string) *blockedWrite {
	t.Helper()
	b := &blockedWrite{locker: controlDB(t, ctx, e.dsn), observer: controlDB(t, ctx, e.dsn)}
	tx, err := b.locker.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b.tx = tx
	t.Cleanup(func() { _ = b.tx.Rollback(context.Background()) })
	if _, err = tx.Exec(ctx, lockSQL); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *blockedWrite) await(t *testing.T, ctx context.Context, sql string) {
	t.Helper()
	waitFor(t, "blocked "+sql, func() bool {
		var waiting bool
		err := b.observer.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
   WHERE datname=current_database() AND $1::int=ANY(pg_blocking_pids(pid))
   AND query ILIKE '%'||$2::text||'%')`, int32(b.locker.PgConn().PID()), sql).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		return waiting
	})
}

func (b *blockedWrite) release(t *testing.T, ctx context.Context) {
	t.Helper()
	if err := b.tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
}

// Wait for PostgreSQL, including sessions that noticed the client's
// exit only after a row lock was released.
func waitForWorldRelease(t *testing.T, ctx context.Context, db *pgx.Conn) {
	t.Helper()
	if _, err := db.Exec(ctx, "SELECT pg_advisory_xact_lock(1448627278,1)"); err != nil {
		t.Fatal("world still owned", err)
	}
}

func compiledPlayer(t *testing.T, ctx context.Context, f *fixture, p *binaryProcess, sub, name string, create bool) (*binaryClient, proto.Position) {
	t.Helper()
	c := connectClient(t, ctx, "ws://"+p.address+"/ws")
	c.hello(f.token(t, sub, false))
	if create {
		c.create(name)
	}
	c.list(name)
	pos := c.enter()
	return c, pos
}

func TestCompiledDrainPG(t *testing.T) {
	if os.Getenv("VOXILIAN_DRAIN_DRILL") != "1" {
		t.Skip("set VOXILIAN_DRAIN_DRILL=1 for the compiled SIGTERM drill")
	}
	for _, release := range []bool{true, false} {
		name := "commit"
		if !release {
			name = "deadline"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			defer cancel()
			f := readyForRun(t)
			f.cfg.ShutdownTimeoutSeconds = 3
			const budget = 3 * time.Second
			game := compileGame(t, f.cfg)
			p := game.start(t)
			c, initial := compiledPlayer(t, ctx, f, p, "finch", "Finch", true)
			c.move(1, sim.MoveDirRight)
			dirty := c.move(2, 0)
			if dirty == initial {
				t.Fatal("expected unsaved movement")
			}
			b := holdWrite(t, ctx, game, "SELECT id FROM characters WHERE name='Finch' FOR UPDATE")
			start := time.Now()
			if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			b.await(t, ctx, "UPDATE characters")
			closed := make(chan struct{})
			go func() {
				defer close(closed)
				for {
					if _, _, err := c.conn.Read(ctx); err != nil {
						return
					}
				}
			}()
			probe, stop := context.WithTimeout(ctx, time.Second)
			defer stop()
			if err := c.conn.Ping(probe); err != nil {
				t.Fatal("closed before flush", err)
			}
			// A healthy existing socket must not admit new work either.
			c.send(proto.OpcodeBuy, proto.Buy{Vendor: c.fletcher(), Listing: 2201, Qty: 1}.Encode)
			late, response, err := websocket.Dial(probe, "ws://"+p.address+"/ws", nil)
			if err == nil {
				_ = late.CloseNow()
				t.Fatal("accepted after SIGTERM")
			}
			if probe.Err() != nil || response != nil && response.StatusCode != 503 {
				t.Fatal("unexpected admission result", err)
			}
			if release {
				b.release(t, ctx)
			}
			err = p.wait(t)
			elapsed := time.Since(start)
			var exit *exec.ExitError
			if release {
				if err != nil || elapsed >= budget || !strings.Contains(p.log.String(), "world stopped") {
					t.Fatal("successful drain", elapsed, err)
				}
			} else {
				if !errors.As(err, &exit) || exit.ExitCode() != 1 || elapsed < budget || elapsed > budget+time.Second || strings.Contains(p.log.String(), "world stopped") {
					t.Fatal("expected deadline failure", elapsed, err)
				}
				b.release(t, ctx)
			}
			select {
			case <-closed:
			case <-time.After(2 * time.Second):
				t.Fatal("transport still active")
			}
			waitForWorldRelease(t, ctx, b.observer)
			want := initial
			if release {
				want = dirty
			}
			var revision int64
			var pos proto.Position
			err = b.observer.QueryRow(ctx, "SELECT revision,pos_x,pos_y,pos_z FROM characters WHERE name='Finch'").Scan(&revision, &pos.X, &pos.Y, &pos.Z)
			if err != nil || pos != want || release && revision != 1 || !release && revision != 0 {
				t.Fatal("shutdown state", pos, want, revision, err)
			}
			next := game.start(t)
			restored, got := compiledPlayer(t, ctx, f, next, "finch", "Finch", false)
			checkPurchase(t, restored.items, 0)
			var anyLedger bool
			if err := b.observer.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM ledger)").Scan(&anyLedger); err != nil || anyLedger {
				t.Fatal("late purchase reached the ledger", err)
			}
			if got != want {
				t.Fatal("wrong restarted position", got, want)
			}
			next.signal(t, syscall.SIGTERM, true)
			t.Logf("exit %d after %v, recovered revision %d at %+v", p.cmd.ProcessState.ExitCode(), elapsed, revision, got)
		})
	}
}
