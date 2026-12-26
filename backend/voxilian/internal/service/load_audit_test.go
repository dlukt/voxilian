//go:build unix

package service

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/world"
)

func TestLoadReconcilePG(t *testing.T) {
	if os.Getenv("VOXILIAN_LOAD_DRILL") != "1" {
		t.Skip("set VOXILIAN_LOAD_DRILL=1 for ledger discrepancy injections")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	g := prepareLoad(t, ctx, world.ModeProcedural, 8, 2)
	p := g.game.start(t)
	defer g.close()
	g.join(t, ctx, p, 0, len(g.actors), 8)
	g.checkEntry(t, p)
	if err := g.arm(ctx); err != nil {
		t.Fatal(err)
	}
	// Two deposits and one withdrawal retire two different coin identities.
	// Three handoffs leave the marked mace with the opposite character.
	for range 3 {
		if err := g.handoff(ctx); err != nil {
			t.Fatal(err)
		}
		if err := g.actors[4].bank(ctx, 4); err != nil {
			t.Fatal(err)
		}
	}
	g.drain(t, p)
	report, err := g.reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.Characters != 8 || report.Instances != 17 || report.Live != 15 || report.Retired != 2 || report.Ledger != 8 || report.Gifts != 3 || report.Deposits != 2 || report.Withdrawals != 1 || report.InitialCoins != 4028 || report.Packed != 3524 || report.Banked != 504 {
		t.Fatal(report)
	}
	// Only the disposable cluster owner can inject these discrepancies.
	// Use a separate transaction for each change and always roll back.
	db, err := pgx.Connect(ctx, g.fixture.cfg.PGDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	for _, tc := range []struct{ name, sql, part string }{
		{"owner swap", "UPDATE item_locations SET character_id=(SELECT max(id) FROM characters) WHERE item_id=(SELECT min(id) FROM item_instances)", "item"},
		{"wrong stack", "UPDATE item_instances SET qty=qty+1 WHERE id=(SELECT min(id) FROM item_instances WHERE proto=2)", "item"},
		{"retired with location", "INSERT INTO item_locations(item_id,kind,character_id,slot) SELECT min(id),0,(SELECT min(id) FROM characters),'pack' FROM item_instances WHERE qty=0", "item"},
		{"extra root", "INSERT INTO item_instances(proto,qty,hits,enchants) VALUES(2,1,0,'{}')", "item"},
		{"swapped conditions", "UPDATE item_instances SET hits=200 WHERE hits=199", "item"},
		{"wrong revision", "UPDATE item_instances SET revision=revision+1 WHERE hits=199", "item"},
		{"missing audit", "DELETE FROM ledger WHERE id=(SELECT min(id) FROM ledger)", "ledger"},
		{"tampered credit", "UPDATE ledger SET amount=amount+1 WHERE kind=10", "ledger"},
		{"wrong service", "UPDATE ledger SET service_scope='island' WHERE kind=11", "ledger"},
		{"wrong coin identity", "UPDATE ledger SET item_id=(SELECT min(id) FROM item_instances WHERE proto=2) WHERE kind=11", "ledger"},
		{"swapped transfer", "UPDATE ledger SET cpty_character_id=actor_character_id WHERE kind=7", "ledger"},
		{"duplicate audit", "INSERT INTO ledger(kind,actor_character_id,cpty_character_id,qty,item_id) SELECT kind,actor_character_id,cpty_character_id,qty,item_id FROM ledger WHERE kind=7 ORDER BY id LIMIT 1", "ledger"},
		{"wrong balance", "UPDATE banks SET balance=balance-1", "bank"},
		{"unexpected balance", "INSERT INTO banks SELECT min(id),'island',0,0 FROM characters", "bank"},
		{"wrong character", "UPDATE characters SET slot=1", "character"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if result, err := tx.Exec(ctx, tc.sql); err != nil || result.RowsAffected() == 0 {
				t.Fatal(result, err)
			}
			if _, err := g.audit(ctx, tx); err == nil || !strings.Contains(err.Error(), tc.part) {
				t.Fatal("missed discrepancy", err)
			}
		})
	}
	if again, err := g.reconcile(ctx); err != nil || again != report {
		t.Fatal("not repeatable", again, err)
	}
}
