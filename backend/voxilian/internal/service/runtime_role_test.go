//go:build unix

package service

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

func TestCompiledRuntimeRolePG(t *testing.T) {
	f := serviceFixture(t)
	dsn := simtest.StartDedicatedPostgres18(t).DSN
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	control, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close(context.Background())
	exec := func(sql string) {
		t.Helper()
		if _, err := control.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE ROLE installer LOGIN PASSWORD 'DO-NOT-PRINT-owner';
       CREATE ROLE game LOGIN PASSWORD 'DO-NOT-PRINT-game';
       ALTER DATABASE voxtest OWNER TO installer`)
	login := func(name, pass string) string {
		t.Helper()
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.UserPassword(name, pass)
		return u.String()
	}
	f.cfg.PGDSN = login("installer", "DO-NOT-PRINT-owner")
	owner := compileGame(t, f.cfg)
	owner.invoke(t, true, "migrate", "up")
	owner.invoke(t, false, "migrate", "grant-runtime", "DO-NOT-PRINT")
	owner.invoke(t, true, "migrate", "grant-runtime", "game")
	game := owner
	game.dsn = login("game", "DO-NOT-PRINT-game")
	game.runtimeRole = "game"
	game.invoke(t, false, "migrate", "down")
	owner.invoke(t, true, "migrate", "down")
	game.invoke(t, false, "migrate", "up")
	owner.invoke(t, true, "migrate", "up")
	owner.invoke(t, true, "migrate", "grant-runtime", "game")
	owner.invoke(t, true, "seed")
	game.invoke(t, false, "seed")
	game.invoke(t, false, "seed", "--allow-downgrade")
	denied := func(e executable) {
		t.Helper()
		if out := e.invoke(t, false, "serve"); !strings.Contains(out, store.ErrRuntimeRole.Error()) || f.fetches.Load() != 0 {
			t.Fatal("did not reject before startup")
		}
	}
	wrong := game
	wrong.dsn = owner.dsn
	denied(wrong)
	exec("GRANT UPDATE ON ledger TO game")
	denied(game)
	exec("REVOKE UPDATE ON ledger FROM game")
	var claimed bool
	if err = control.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM world_owner)").Scan(&claimed); err != nil || claimed {
		t.Fatal("premature ownership", err)
	}

	p := game.start(t)
	if out := owner.invoke(t, false, "migrate", "grant-runtime", "game"); !strings.Contains(out, store.ErrWorldInUse.Error()) {
		t.Fatal("permission grant while running")
	}
	endpoint := "ws://" + p.address + "/ws"
	c := connectClient(t, ctx, endpoint)
	c.hello(f.token(t, "finch", false))
	c.create("Linnet")
	c.list("Linnet")
	c.enter()
	checkPurchase(t, c.items, 0)
	c.send(proto.OpcodeBuy, proto.Buy{Vendor: c.fletcher(), Listing: 2201, Qty: 1}.Encode)
	inv, err := proto.DecodeInventoryDelta(c.until(proto.OpcodeInventoryDelta))
	if err != nil {
		t.Fatal(err)
	}
	checkPurchase(t, inv.Items, 1)
	c.move(1, sim.MoveDirRight)
	pos := c.move(2, 0)
	game.saveNow(t, endpoint, f.token(t, "operator", true))
	revision := game.saved(t, "finch", pos)
	// Dirty the previously saved root so shutdown has work to flush.
	c.move(3, sim.MoveDirRight)
	end := c.move(4, 0)
	if end.X <= pos.X {
		t.Fatal("no motion after save-now")
	}
	pos = end
	p.signal(t, syscall.SIGTERM, true)
	if game.saved(t, "finch", pos) <= revision {
		t.Fatal("missing shutdown snapshot")
	}

	db, err := pgx.Connect(ctx, game.dsn)
	if err != nil {
		t.Fatal("runtime connection failed")
	}
	defer db.Close(context.Background())
	for _, sql := range []string{"CREATE TABLE public.unwanted(id int)", "ALTER TABLE characters ADD COLUMN unwanted int", "UPDATE ledger SET amount=0", "DELETE FROM kills", "TRUNCATE ledger", "UPDATE service_listings SET price=0", "DELETE FROM goose_db_version"} {
		_, err = db.Exec(ctx, sql)
		var pgerr *pgconn.PgError
		if !errors.As(err, &pgerr) || pgerr.Code != "42501" {
			t.Fatalf("expected permission denied for %s: %v", sql, err)
		}
	}
	next := game.start(t)
	again := connectClient(t, ctx, "ws://"+next.address+"/ws")
	again.hello(f.token(t, "finch", false))
	again.list("Linnet")
	if got := again.enter(); got != pos {
		t.Fatalf("position %v expected %v", got, pos)
	}
	checkPurchase(t, again.items, 1)
	next.signal(t, syscall.SIGTERM, true)
	var bought, debited, total int
	err = db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind=$1 AND listing=2201 AND qty=20 AND amount=-200),
    count(*) FILTER (WHERE kind=$2 AND qty=-200),count(*) FROM ledger`,
		store.LedgerPurchase, store.LedgerCoinDebit).Scan(&bought, &debited, &total)
	if err != nil || bought != 1 || debited != 1 || total != 2 {
		t.Fatal("purchase audit", bought, debited, total, err)
	}
	for _, s := range []*binaryProcess{p, next} {
		if strings.Contains(s.log.String(), "DO-NOT-PRINT") {
			t.Fatal("credential in log")
		}
	}
}
