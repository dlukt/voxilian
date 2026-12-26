//go:build unix

package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/proto"
)

func (s *auditState) checkCharacters(ctx context.Context, tx pgx.Tx, g *loadGroup) error {
	rows, err := tx.Query(ctx, `SELECT c.id,c.name::text,a.keycloak_sub,c.slot,c.deleted_at IS NOT NULL,
 c.pos_x,c.pos_y,c.pos_z,c.revision FROM characters c JOIN accounts a ON c.account_id=a.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, rev int64
		var name, sub string
		var slot int16
		var deleted bool
		var pos proto.Position
		if err := rows.Scan(&id, &name, &sub, &slot, &deleted, &pos.X, &pos.Y, &pos.Z, &rev); err != nil {
			return err
		}
		i, ok := s.index[id]
		if !ok {
			return errors.New("unknown character")
		}
		a := g.actors[i]
		actions := a.bankOps
		if i == 2 || i == 3 {
			actions += g.gifts
		}
		if deleted || slot != 0 || name != a.profile.Name || sub != a.sub || rev < int64(actions) {
			return fmt.Errorf("incorrect character binding at slot %d", i)
		}
		if got := a.client.Stats().Position; pos != got {
			return fmt.Errorf("position mismatch at slot %d: stored %v, received %v", i, pos, got)
		}
		s.totals.Characters++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if s.totals.Characters != len(g.actors) {
		return errors.New("missing character")
	}
	return nil
}

func (s *auditState) checkItems(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT i.id,i.proto,i.qty,i.hits,i.revision,i.enchants='{}'::jsonb,
 l.kind,l.character_id,l.slot FROM item_instances i
 LEFT JOIN item_locations l ON l.item_id=i.id ORDER BY i.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var item auditItem
		var plain bool
		var kind *int16
		var owner *int64
		var slot *string
		if err := rows.Scan(&id, &item.proto, &item.qty, &item.hits, &item.revision, &plain, &kind, &owner, &slot); err != nil {
			return err
		}
		if kind != nil {
			if *kind != 0 || owner == nil || !equalField(slot, "pack") || item.qty <= 0 {
				return fmt.Errorf("wrong live item location %d", id)
			}
			item.owner = *owner
			s.totals.Live++
		} else {
			if item.qty != 0 || item.proto != 2 {
				return fmt.Errorf("missing live item location %d", id)
			}
			s.totals.Retired++
		}
		want, ok := s.items[id]
		if !ok || want != item || !plain {
			return fmt.Errorf("item %d mismatch: got %+v, want %+v", id, item, want)
		}
		delete(s.items, id)
		if item.proto == 2 {
			s.totals.Packed += int64(item.qty)
		}
		s.totals.Instances++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(s.items) != 0 {
		return fmt.Errorf("%d missing item roots", len(s.items))
	}
	return nil
}

func (s *auditState) checkBanks(ctx context.Context, tx pgx.Tx, g *loadGroup) error {
	rows, err := tx.Query(ctx, "SELECT character_id,system,balance,revision FROM banks")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, balance, rev int64
		var system string
		if err := rows.Scan(&id, &system, &balance, &rev); err != nil {
			return err
		}
		w := s.wallets[id]
		if w == nil || system != "mainland" || w.operations == 0 || rev != int64(w.operations) {
			return errors.New("unexpected bank or revision")
		}
		var want int64
		if w.coin == 0 {
			want = int64(g.actors[s.index[id]].amount)
		}
		if balance != want {
			return fmt.Errorf("bank mismatch at slot %d", s.index[id])
		}
		s.totals.Banked += balance
		delete(s.wallets, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, w := range s.wallets {
		if w.operations > 0 {
			return errors.New("missing bank")
		}
	}
	if s.totals.Banked+s.totals.Packed != s.totals.InitialCoins {
		return errors.New("coin conservation failure")
	}
	return nil
}

func (g *loadGroup) audit(ctx context.Context, tx pgx.Tx) (auditTotals, error) {
	s, err := g.initialAudit()
	if err != nil {
		return auditTotals{}, err
	}
	if err = s.replay(ctx, tx, g); err != nil {
		return auditTotals{}, fmt.Errorf("ledger: %w", err)
	}
	if err = s.checkCharacters(ctx, tx, g); err != nil {
		return auditTotals{}, fmt.Errorf("characters: %w", err)
	}
	if err = s.checkItems(ctx, tx); err != nil {
		return auditTotals{}, fmt.Errorf("items: %w", err)
	}
	if err = s.checkBanks(ctx, tx, g); err != nil {
		return auditTotals{}, fmt.Errorf("banks: %w", err)
	}
	return s.totals, nil
}

// Query the disposable database directly in a single consistent
// snapshot after shutdown, without the game's recovery or saver code.
func (g *loadGroup) reconcile(ctx context.Context) (auditTotals, error) {
	db, err := pgx.Connect(ctx, g.fixture.cfg.PGDSN)
	if err != nil {
		return auditTotals{}, errors.New("could not connect to audit database")
	}
	defer db.Close(ctx)
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return auditTotals{}, err
	}
	defer tx.Rollback(ctx)
	return g.audit(ctx, tx)
}
