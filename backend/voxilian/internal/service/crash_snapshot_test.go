//go:build unix

package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func crashDrill(t *testing.T) (context.Context, *fixture, executable) {
	t.Helper()
	if os.Getenv("VOXILIAN_CRASH_DRILL") != "1" {
		t.Skip("set VOXILIAN_CRASH_DRILL=1 for disposable process-loss drills")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	t.Cleanup(cancel)
	f := readyForRun(t)
	f.cfg.SnapshotIntervalSeconds = 300
	return ctx, f, compileGame(t, f.cfg)
}

func killGame(t *testing.T, p *binaryProcess) {
	t.Helper()
	if err := p.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := p.wait(t); !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL || strings.Contains(p.log.String(), "world stopped") {
		t.Fatal("missing abrupt process death", err)
	}
}

// A fixture-only trigger holds the transaction *after* a real write,
// before its caller can advance to COMMIT. It uses a different advisory
// key from world ownership and runs only in the private test database.
func interruptAfter(t *testing.T, ctx context.Context, game executable, event string) *blockedWrite {
	t.Helper()
	b := holdWrite(t, ctx, game, "SELECT pg_advisory_xact_lock(20601101,7)")
	if _, err := b.observer.Exec(ctx, `CREATE FUNCTION drill_wait() RETURNS trigger LANGUAGE plpgsql AS $$
  BEGIN PERFORM pg_advisory_xact_lock(20601101,7); RETURN NEW; END $$;
  CREATE TRIGGER drill_wait AFTER `+event+` FOR EACH ROW EXECUTE FUNCTION drill_wait()`); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *blockedWrite) crash(t *testing.T, ctx context.Context, p *binaryProcess, sql string) {
	t.Helper()
	b.await(t, ctx, sql)
	killGame(t, p)
	b.release(t, ctx)
	waitForWorldRelease(t, ctx, b.observer)
	if _, err := b.observer.Exec(ctx, "DROP FUNCTION drill_wait() CASCADE"); err != nil {
		t.Fatal(err)
	}
}

func epoch(t *testing.T, ctx context.Context, db *pgx.Conn) string {
	t.Helper()
	var value string
	if err := db.QueryRow(ctx, "SELECT epoch::text FROM world_owner").Scan(&value); err != nil || value == "" {
		t.Fatal("missing world owner", err)
	}
	return value
}

func TestCrashSnapshotPG(t *testing.T) {
	ctx, f, game := crashDrill(t)
	p := game.start(t)
	c, start := compiledPlayer(t, ctx, f, p, "finch", "Finch", true)
	op := connectClient(t, ctx, "ws://"+p.address+"/ws")
	op.hello(f.token(t, "warden", true))
	st, err := store.Open(ctx, game.dsn, nil)
	if err != nil {
		t.Fatal("opening test store")
	}
	defer st.Close()
	b := interruptAfter(t, ctx, game, "UPDATE ON characters")
	before := epoch(t, ctx, b.observer)
	var id int64
	if err = b.observer.QueryRow(ctx, "SELECT id FROM characters WHERE name='Finch'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	load := func() store.PlayerBootstrapRecoverySnapshot {
		t.Helper()
		snap, err := st.LoadPlayerBootstrapRecovery(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
	original := load()
	c.move(1, sim.MoveDirRight)
	dirty := c.move(2, 0)
	if dirty == start {
		t.Fatal("no unsaved movement")
	}
	op.send(proto.OpcodeAdminCommand, proto.AdminCommand{Args: []string{"save-now"}}.Encode)
	b.crash(t, ctx, p, "UPDATE characters")
	if !reflect.DeepEqual(original, load()) {
		t.Fatal("incomplete snapshot survived")
	}

	p = game.start(t)
	next := epoch(t, ctx, b.observer)
	if next == before {
		t.Fatal("did not replace crashed world")
	}
	c, pos := compiledPlayer(t, ctx, f, p, "finch", "Finch", false)
	if pos != start {
		t.Fatal("reloaded uncommitted position", pos, start)
	}
	checkPurchase(t, c.items, 0)
	c.send(proto.OpcodeBuy, proto.Buy{Vendor: c.fletcher(), Listing: 2201, Qty: 1}.Encode)
	inv, err := proto.DecodeInventoryDelta(c.until(proto.OpcodeInventoryDelta))
	if err != nil {
		t.Fatal(err)
	}
	checkPurchase(t, inv.Items, 1)
	killGame(t, p)
	waitForWorldRelease(t, ctx, b.observer)
	committed := load()
	if committed.ExpectedRevision != original.ExpectedRevision+1 {
		t.Fatal("unexpected purchase revision", committed.ExpectedRevision)
	}
	audit := recoveryRows(t, ctx, game.dsn, 1)

	// A late save from the previous world must fail its CAS even after
	// both processes have disappeared. It must leave the entire row set intact.
	_, err = st.SaveCharacterSnapshot(ctx, store.CharacterSnapshot{
		ID: id, ExpectedRevision: original.ExpectedRevision, Karma: original.Karma,
		PosX: int64(dirty.X), PosY: int64(dirty.Y), PosZ: int64(dirty.Z),
		Vitals: original.Vitals, Advancement: original.Advancement, Flags: original.Flags,
		Spells: original.Spells, Skills: original.Skills,
	})
	if !errors.Is(err, store.ErrStaleRevision) || audit != recoveryRows(t, ctx, game.dsn, 1) {
		t.Fatal("stale writer changed recovered rows", err)
	}
	p = game.start(t)
	if epoch(t, ctx, b.observer) == next {
		t.Fatal("stale owner")
	}
	c, pos = compiledPlayer(t, ctx, f, p, "finch", "Finch", false)
	if pos != start {
		t.Fatal("stale checkpoint position")
	}
	checkPurchase(t, c.items, 1)
	p.signal(t, syscall.SIGTERM, true)
	recoveryRows(t, ctx, game.dsn, 1)
	t.Logf("interrupted snapshot retained revision %d, committed purchase advanced to %d, stale save rejected", original.ExpectedRevision, committed.ExpectedRevision)
}
