//go:build unix

package service

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

// Take the base backup before any player exists. Only replay of WAL
// can restore this player. Only stopping at the named target can omit
// the second fully committed purchase and its later ownership epoch.
func TestPointInTimeRecoveryPG(t *testing.T) {
	if os.Getenv("VOXILIAN_PITR_DRILL") != "1" {
		t.Skip("set VOXILIAN_PITR_DRILL=1 for disposable PG18 archive and recovery")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	lab := newArchiveCluster(t, ctx)
	f := serviceFixture(t)
	f.cfg.PGDSN = lab.source
	game := compileGame(t, f.cfg)
	game.install(t)
	lab.backup(t, ctx)

	const sub = "recovery"
	enter := func(e executable, lots int) (*binaryProcess, *binaryClient, proto.Position) {
		t.Helper()
		p := e.start(t)
		p.http(t, "GET", "/readyz", 200)
		c := connectClient(t, ctx, "ws://"+p.address+"/ws")
		c.hello(f.token(t, sub, false))
		if lots == 0 {
			c.create("Finch")
		}
		c.list("Finch")
		pos := c.enter()
		checkPurchase(t, c.items, lots)
		return p, c, pos
	}
	buy := func(c *binaryClient, lots int) {
		t.Helper()
		c.send(proto.OpcodeBuy, proto.Buy{Vendor: c.fletcher(), Listing: 2201, Qty: 1}.Encode)
		change, err := proto.DecodeInventoryDelta(c.until(proto.OpcodeInventoryDelta))
		if err != nil {
			t.Fatal(err)
		}
		checkPurchase(t, change.Items, lots)
	}

	p, c, _ := enter(game, 0)
	buy(c, 1)
	c.move(1, sim.MoveDirRight)
	end := c.move(2, 0)
	if end.X <= 0 {
		t.Fatal("no saved movement")
	}
	p.signal(t, syscall.SIGTERM, true)
	first := game.saved(t, sub, end)
	want := recoveryRows(t, ctx, lab.source, 1)
	lab.mark(t, ctx)

	p, c, pos := enter(game, 1)
	if pos != end {
		t.Fatal("source position after restart", pos, end)
	}
	buy(c, 2)
	p.signal(t, syscall.SIGTERM, true)
	later := game.saved(t, sub, end)
	current := recoveryRows(t, ctx, lab.source, 2)
	if later <= first || current == want {
		t.Fatal("missing post-target state")
	}

	restored := game
	start := time.Now()
	restored.dsn = lab.restore(t, ctx)
	elapsed := time.Since(start)
	if got := recoveryRows(t, ctx, restored.dsn, 1); got != want {
		t.Fatal("recovered account, player, item, ledger or ownership state diverged")
	}
	if got := restored.saved(t, sub, end); got != first {
		t.Fatal("wrong recovery revision", got, first)
	}
	p, c, pos = enter(restored, 1)
	if pos != end {
		t.Fatal("restored position", pos, end)
	}
	// Exercise the new timeline and prove the primary wasn't modified.
	buy(c, 2)
	p.signal(t, syscall.SIGTERM, true)
	if rev := restored.saved(t, sub, end); rev <= first {
		t.Fatal("no post-recovery write")
	}
	recoveryRows(t, ctx, restored.dsn, 2)
	if got := recoveryRows(t, ctx, game.dsn, 2); got != current {
		t.Fatal("source changed")
	}
	t.Logf("target revision %d, later revision %d, restored 300 coins and 20 arrows at %+v, isolated restore took %v", first, later, end, elapsed)
}

// Compare complete rows, including IDs, revisions and both sides of
// item ownership. Count purchases and debits independently of the
// client inventory so a consistently broken snapshot cannot pass.
func recoveryRows(t *testing.T, ctx context.Context, dsn string, lots int) string {
	t.Helper()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("connecting to recovery database")
	}
	defer db.Close(context.Background())
	var total, buys, debits, owned int
	var image string
	err = db.QueryRow(ctx, `WITH pack AS (
   SELECT i.id,i.proto,i.qty,l.character_id FROM item_instances i
   JOIN item_locations l ON l.item_id=i.id JOIN characters c ON c.id=l.character_id
   WHERE l.kind=0 AND c.name='Finch'
  ) SELECT count(*),
  count(DISTINCT p.id) FILTER(WHERE a.kind=$1 AND a.listing=2201 AND a.qty=20 AND a.amount=-200 AND p.proto=2201 AND p.qty=a.qty),
  count(*) FILTER(WHERE a.kind=$2 AND a.qty=-200 AND p.proto=2 AND p.qty=500-$3::int*200),
  (SELECT count(*) FROM pack),
  jsonb_build_array(
    (SELECT jsonb_agg(a ORDER BY id) FROM accounts a),
    (SELECT jsonb_agg(c ORDER BY id) FROM characters c),
    (SELECT jsonb_agg(i ORDER BY id) FROM item_instances i),
    (SELECT jsonb_agg(l ORDER BY item_id) FROM item_locations l),
    (SELECT jsonb_agg(s ORDER BY to_jsonb(s)) FROM character_skills s),
    (SELECT jsonb_agg(s ORDER BY to_jsonb(s)) FROM character_spells s),
    (SELECT jsonb_agg(b ORDER BY to_jsonb(b)) FROM banks b),
    (SELECT jsonb_agg(e ORDER BY id) FROM ledger e),
    (SELECT jsonb_agg(w) FROM world_owner w)
  )::text FROM ledger a LEFT JOIN pack p ON a.item_id=p.id AND p.character_id=a.actor_character_id`,
		store.LedgerPurchase, store.LedgerCoinDebit, lots).Scan(&total, &buys, &debits, &owned, &image)
	if err != nil || total != lots*2 || buys != lots || debits != lots || owned != 2+lots {
		t.Fatal("reconciliation", total, buys, debits, owned, err)
	}
	return image
}
