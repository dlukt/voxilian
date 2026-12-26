//go:build unix

package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/store"
)

type auditTotals struct {
	Characters, Instances, Live, Retired, Ledger int
	Gifts, Deposits, Withdrawals                 int
	InitialCoins, Packed, Banked                 int64
}

type auditItem struct {
	proto, qty, hits int32
	owner, revision  int64
}

type auditWallet struct {
	coin       int64
	operations int
	debit      bool
}

type auditState struct {
	totals  auditTotals
	items   map[int64]auditItem
	wallets map[int64]*auditWallet
	index   map[int64]int
}

// Start only from the identities recorded before boot. Reconstruct the
// expected roots independently of all current locations and balances.
func (g *loadGroup) initialAudit() (*auditState, error) {
	s := &auditState{items: map[int64]auditItem{}, wallets: map[int64]*auditWallet{}, index: map[int64]int{}}
	for i, a := range g.actors {
		if _, ok := s.index[a.id]; ok || a.id <= 0 || a.mace <= 0 || a.coins <= 0 || a.mace == a.coins ||
			s.items[a.mace].proto != 0 || s.items[a.coins].proto != 0 || a.amount != 500+i {
			return nil, errors.New("invalid initial item manifest")
		}
		s.index[a.id] = i
		hits := int32(200)
		if i == 2 {
			hits = 199
		}
		s.items[a.mace] = auditItem{proto: 1, qty: 1, hits: hits, owner: a.id}
		s.items[a.coins] = auditItem{proto: 2, qty: int32(a.amount), owner: a.id}
		s.totals.InitialCoins += int64(a.amount)
		if i >= 4 && i < 4+g.bankers {
			s.wallets[a.id] = &auditWallet{coin: a.coins}
		}
	}
	return s, nil
}

type loadAuditRow struct {
	kind                int16
	actor               int64
	other, amount, item *int64
	qty, service        *int32
	scope               *string
	extra               bool
}

func equalField[T comparable](field *T, want T) bool { return field != nil && *field == want }

// The driver waits for both parties before the next gift. Each banker
// also waits for a new pack and private balance. Interleaving between
// independent accounts is fine. Never assume contiguous sequence IDs.
func (s *auditState) apply(g *loadGroup, r loadAuditRow) error {
	i, ok := s.index[r.actor]
	if !ok || r.extra {
		return errors.New("unexpected actor or metadata")
	}
	a := &g.actors[i]
	if r.kind == store.LedgerGift {
		k := s.totals.Gifts
		marked := g.actors[2].mace
		item := s.items[marked]
		if k >= g.gifts || i != 2+k%2 || item.owner != a.id || !equalField(r.other, g.actors[5-i].id) ||
			!equalField(r.item, marked) || !equalField(r.qty, 1) || r.amount != nil || r.service != nil || r.scope != nil {
			return errors.New("wrong gift direction, item or quantity")
		}
		item.owner = *r.other
		item.revision++
		s.items[marked] = item
		s.totals.Gifts++
		return nil
	}
	w := s.wallets[a.id]
	if w == nil || w.operations >= a.bankOps || r.other != nil || !equalField(r.service, 2011) || !equalField(r.scope, "mainland") {
		return errors.New("unexpected bank operation or service")
	}
	amount := int64(a.amount)
	switch {
	case w.debit:
		if r.kind != store.LedgerBankDeposit || !equalField(r.amount, amount) || r.qty != nil || r.item != nil {
			return errors.New("unmatched deposit")
		}
		s.totals.Deposits++
		w.debit = false
		w.operations++
	case w.coin != 0:
		if r.kind != store.LedgerCoinDebit || r.amount != nil || !equalField(r.qty, -int32(amount)) || !equalField(r.item, w.coin) {
			return errors.New("unmatched coin debit")
		}
		// Consumption preserves an empty root for the ledger, without a location.
		s.items[w.coin] = auditItem{proto: 2, revision: 1}
		w.coin = 0
		w.debit = true
	default:
		if r.kind != store.LedgerBankWithdraw || !equalField(r.amount, -amount) || !equalField(r.qty, int32(amount)) ||
			r.item == nil || *r.item <= 0 || s.items[*r.item].proto != 0 {
			return errors.New("unmatched withdrawal or reused item")
		}
		w.coin = *r.item
		w.operations++
		s.totals.Withdrawals++
		s.items[w.coin] = auditItem{proto: 2, qty: int32(amount), owner: a.id}
	}
	return nil
}

func (s *auditState) replay(ctx context.Context, tx pgx.Tx, g *loadGroup) error {
	rows, err := tx.Query(ctx, `SELECT kind,actor_character_id,cpty_character_id,amount,item_id,
 qty,service_id,service_scope,
 actor_account_id IS NOT NULL OR cpty_account_id IS NOT NULL OR listing IS NOT NULL
 FROM ledger ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r loadAuditRow
		if err := rows.Scan(&r.kind, &r.actor, &r.other, &r.amount, &r.item, &r.qty, &r.service, &r.scope, &r.extra); err != nil {
			return err
		}
		if err := s.apply(g, r); err != nil {
			return fmt.Errorf("operation %d: %w", s.totals.Ledger+1, err)
		}
		s.totals.Ledger++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if s.totals.Gifts != g.gifts {
		return errors.New("missing confirmed gift")
	}
	for id, w := range s.wallets {
		if w.debit || w.operations != g.actors[s.index[id]].bankOps {
			return errors.New("missing confirmed bank operation")
		}
	}
	return nil
}
