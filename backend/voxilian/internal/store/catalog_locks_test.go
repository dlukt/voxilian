package store

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5/pgconn"
)

// Use a transaction-local role and grants. Rollback drops both and
// releases all locks, even on failure. The writer uses a second session.
func TestMerchantReadOnlyRolePG(t *testing.T) {
	f, _, order := marketFixture(t)
	ctx := t.Context()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `CREATE ROLE catalog_visitor NOLOGIN;
        GRANT SELECT ON ALL TABLES IN SCHEMA public TO catalog_visitor;
        SET LOCAL ROLE catalog_visitor`); err != nil {
		t.Fatal(err)
	}
	if err = lockService(ctx, gen.New(tx), order, 0); err != nil {
		t.Fatal("read-only merchant quote", err)
	}
	for _, q := range []string{
		"SELECT id FROM item_protos WHERE id=910",
		"SELECT id FROM item_protos WHERE id=911",
		"SELECT id FROM mob_protos WHERE id=4",
		"SELECT listing FROM shop_listings WHERE vendor_id=4 AND listing=2",
	} {
		// FOR SHARE blocks non-key writes but allows another reader.
		var pg *pgconn.PgError
		if _, err = f.pool.Exec(ctx, q+" FOR NO KEY UPDATE NOWAIT"); !errors.As(err, &pg) || pg.Code != "55P03" {
			t.Fatal("missing share lock", q, err)
		}
		if _, err = f.pool.Exec(ctx, q+" FOR SHARE NOWAIT"); err != nil {
			t.Fatal("blocked reader", q, err)
		}
	}
	for _, q := range []string{
		"SELECT id FROM item_protos WHERE id=912 FOR UPDATE NOWAIT",
		"SELECT id FROM mob_protos WHERE id=1 FOR UPDATE NOWAIT",
	} {
		if _, err = f.pool.Exec(ctx, q); err != nil {
			t.Fatal("locked unrelated row", q, err)
		}
	}
	for _, q := range []string{
		"UPDATE item_protos SET version=3 WHERE id=911",
		"UPDATE service_products SET version=3 WHERE id=911",
		"UPDATE mob_protos SET version=8 WHERE id=4",
		"UPDATE service_npcs SET version=8 WHERE id=4",
		"UPDATE shop_listings SET price=1 WHERE vendor_id=4",
		"UPDATE service_listings SET price=1 WHERE vendor_id=4",
	} {
		nested, err := tx.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = nested.Exec(ctx, q)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" {
			t.Fatal("unauthorized catalog write", q, err)
		}
		if err = nested.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = f.pool.Exec(ctx, "SELECT listing FROM shop_listings WHERE vendor_id=4 FOR UPDATE NOWAIT"); err != nil {
		t.Fatal("leaked row lock", err)
	}
}
