package store

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type SettlementRequest struct {
	Order     ServiceOrder
	Character CharacterSnapshot
	At        int64
	Debits    []ItemDebit
	Bank      BankSnapshot // original balance and expected revision
	Balance   int64        // proposed new balance
}

func (o ServiceOrder) audit(ctx context.Context, q *gen.Queries, kind int16, item int64, qty int32, amount int64) error {
	row := gen.InsertServiceLedgerParams{
		Kind: kind, ActorCharacterID: int8Null(&o.CharacterID),
		ItemID:       pgtype.Int8{Int64: item, Valid: item != 0},
		Qty:          pgtype.Int4{Int32: qty, Valid: qty != 0},
		Amount:       pgtype.Int8{Int64: amount, Valid: amount != 0},
		ServiceID:    pgtype.Int4{Int32: o.ServiceID, Valid: true},
		ServiceScope: pgtype.Text{String: o.Scope, Valid: o.Scope != ""},
		Listing:      pgtype.Int4{Int32: int32(o.Listing), Valid: o.Listing != 0},
	}
	return q.InsertServiceLedger(ctx, row)
}

// Lock the character, catalog, all affected items in ID order, then
// the containment graph. Extra item IDs are for the vault tree. Every
// subsequent step must use this transaction, including audit appends.
func (s *PGStore) beginSettlement(ctx context.Context, tx pgx.Tx, r SettlementRequest, tree *VaultTree) (lockedItemData, error) {
	var empty lockedItemData
	c, o := r.Character, r.Order
	if c.ID <= 0 || c.ID != o.CharacterID || c.ExpectedRevision < 0 || r.At < 0 || len(r.Debits) > 1024 {
		return empty, ErrInvalidService
	}
	var extra []int64
	if tree != nil {
		extra = append(extra, tree.Root.ID)
		for _, c := range tree.Contents {
			extra = append(extra, c.Item.ID)
		}
	}
	var cost, last int64
	ids := make([]int64, 0, len(r.Debits)+len(extra))
	for _, d := range r.Debits {
		if d.ID <= last || d.ID == o.ItemID || d.ProtoID != o.Coins || d.ExpectedRevision < 0 || d.Amount <= 0 || d.Amount > d.Before || d.Before > math.MaxUint16 {
			return empty, ErrInvalidService
		}
		ids = append(ids, d.ID)
		last = d.ID
		cost += int64(d.Amount)
	}
	if cost != o.Cost {
		return empty, ErrInvalidService
	}
	if _, err := saveCharacterSnapshotTx(ctx, tx, c); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			s.recordStale("character")
			return empty, staleRevision("service character", c.ID, c.ExpectedRevision)
		}
		return empty, err
	}
	q := gen.New(tx)
	if err := lockServiceTree(ctx, q, o, c.Flags, tree); err != nil {
		return empty, err
	}
	locked := append(ids, extra...)
	data, err := lockItemData(ctx, q, locked)
	if err != nil {
		return empty, err
	}
	if len(locked) > 0 {
		protected, err := q.HasTransferProtection(ctx, gen.HasTransferProtectionParams{Ids: locked, Instant: pgtype.Timestamptz{Time: time.Unix(r.At, 0), Valid: true}})
		if err != nil {
			return empty, err
		}
		if protected {
			return empty, ErrProtectedItem
		}
	}
	contents, err := loadContents(ctx, q, ids)
	if err != nil {
		return empty, err
	}
	if len(contents) != 0 {
		return empty, ErrInvalidService
	}
	for _, d := range r.Debits {
		if !data.located(d.ID, Place{Owner: c.ID, Slot: "pack"}) {
			return empty, ErrInvalidService
		}
		_, err = q.CASConsumeItem(ctx, gen.CASConsumeItemParams{ItemID: d.ID, OwnerID: c.ID, ExpectedRevision: d.ExpectedRevision, Proto: d.ProtoID, BeforeQty: d.Before, Amount: d.Amount})
		if errors.Is(err, pgx.ErrNoRows) {
			s.recordStale("item")
			return empty, staleRevision("service coin", d.ID, d.ExpectedRevision)
		}
		if err != nil {
			return empty, err
		}
		if d.Before == d.Amount {
			n, err := q.RetireConsumedLocation(ctx, gen.RetireConsumedLocationParams{ItemID: d.ID, OwnerID: c.ID})
			if err != nil {
				return empty, err
			}
			if n != 1 {
				return empty, ErrInvalidService
			}
		}
		if err = o.audit(ctx, q, LedgerCoinDebit, d.ID, -d.Amount, 0); err != nil {
			return empty, err
		}
	}
	return data, nil
}

func (s *PGStore) settleBank(ctx context.Context, q *gen.Queries, r SettlementRequest) (int64, error) {
	b, o := r.Bank, r.Order
	if b.CharacterID != o.CharacterID || b.System != o.Scope || b.ExpectedRevision < 0 || b.Balance < 0 {
		return 0, ErrInvalidService
	}
	current, err := q.GetBank(ctx, gen.GetBankParams{CharacterID: b.CharacterID, System: b.System})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (current.Revision != b.ExpectedRevision || current.Balance != b.Balance) {
		s.recordStale("bank")
		return 0, staleRevision("service bank", b.CharacterID, b.ExpectedRevision)
	}
	if err != nil {
		return 0, err
	}
	delta := int64(o.Qty)
	if o.Kind == LedgerBankWithdraw {
		delta = -delta
	}
	if b.Balance+delta != r.Balance || r.Balance < 0 {
		return 0, ErrInvalidService
	}
	b.Balance = r.Balance
	if _, err = saveBankBalance(ctx, q, b); errors.Is(err, pgx.ErrNoRows) {
		s.recordStale("bank")
		return 0, staleRevision("service bank", b.CharacterID, b.ExpectedRevision)
	}
	return delta, err
}

func (s *PGStore) CommitSettlement(ctx context.Context, r SettlementRequest) (int64, error) {
	o := r.Order
	switch o.Kind {
	case LedgerBankDeposit, LedgerBankWithdraw:
	case LedgerPurchase:
		if r.Bank != (BankSnapshot{}) || r.Balance != 0 {
			return 0, ErrInvalidService
		}
	default:
		return 0, ErrInvalidService
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = s.beginSettlement(ctx, tx, r, nil); err != nil {
		return 0, err
	}
	q := gen.New(tx)
	delta := -o.Cost
	if o.Kind != LedgerPurchase {
		delta, err = s.settleBank(ctx, q, r)
		if err != nil {
			return 0, err
		}
	}
	var issued int64
	var qty int32
	if o.Kind != LedgerBankDeposit {
		it, err := q.InsertItemInstance(ctx, gen.InsertItemInstanceParams{Proto: o.Proto, Hits: o.Hits, Qty: o.Qty, Enchants: []byte("{}")})
		if err != nil {
			return 0, err
		}
		issued, qty = it.ID, o.Qty
		slot := "pack"
		if _, err = q.UpsertItemLocation(ctx, gen.UpsertItemLocationParams{Kind: 0, ItemID: issued, CharacterID: int8Null(&o.CharacterID), Slot: textNull(&slot)}); err != nil {
			return 0, err
		}
	}
	if err = checkInventoryResult(ctx, q, o.CharacterID); err != nil {
		return 0, err
	}
	if err = o.audit(ctx, q, o.Kind, issued, qty, delta); err != nil {
		return 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	return issued, nil
}
