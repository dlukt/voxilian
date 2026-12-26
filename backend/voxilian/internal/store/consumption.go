package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const LedgerConsumption int16 = 1

// ItemDebit is one exact precondition plus a positive quantity to spend.
// Callers group costs by stack, in ascending root order.
type ItemDebit struct {
	ID               int64
	ExpectedRevision int64
	ProtoID          int32
	Before           int32
	Amount           int32
}

// CommitConsumption writes the complete character, item costs, and audit
// together. Each supplied revision advances by exactly one on success.
// Never resubmit after an ambiguous error. Recover materialized state.
func (s *PGStore) CommitConsumption(ctx context.Context, after CharacterSnapshot, debits []ItemDebit) error {
	if after.ID <= 0 || after.ExpectedRevision < 0 || len(debits) == 0 {
		return errors.New("store: invalid consumption")
	}
	var last int64
	for _, d := range debits {
		if d.ID <= last || d.ProtoID < 1 || d.ProtoID > 65535 || d.ExpectedRevision < 0 || d.Amount <= 0 || d.Amount > d.Before {
			return errors.New("store: invalid or unordered debit")
		}
		last = d.ID
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: begin consumption: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := saveCharacterSnapshotTx(ctx, tx, after); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			s.recordStale("character")
			return staleRevision("consume character", after.ID, after.ExpectedRevision)
		}
		return fmt.Errorf("store: consumption character: %w", err)
	}
	q := gen.New(tx)
	for _, d := range debits {
		_, err := q.CASConsumeItem(ctx, gen.CASConsumeItemParams{ItemID: d.ID, ExpectedRevision: d.ExpectedRevision, OwnerID: after.ID, Proto: d.ProtoID, BeforeQty: d.Before, Amount: d.Amount})
		if errors.Is(err, pgx.ErrNoRows) {
			s.recordStale("item")
			return staleRevision("consume item", d.ID, d.ExpectedRevision)
		}
		if err != nil {
			return fmt.Errorf("store: consumption item: %w", err)
		}
	}
	// Take the containment lock after all root locks, matching the
	// ordering used by saveItemSnapshotTx.
	locked := false
	for _, d := range debits {
		if d.Before == d.Amount {
			if !locked {
				if err := q.LockItemContainmentGraph(ctx, itemContainmentLockKey); err != nil {
					return err
				}
				locked = true
			}
			count, err := q.RetireConsumedLocation(ctx, gen.RetireConsumedLocationParams{ItemID: d.ID, OwnerID: after.ID})
			if err != nil {
				return fmt.Errorf("store: retire item: %w", err)
			}
			if count != 1 {
				return errors.New("store: cannot retire occupied or missing item")
			}
		}
		if _, err := q.InsertLedger(ctx, gen.InsertLedgerParams{Kind: LedgerConsumption, ActorCharacterID: int8Null(&after.ID), ItemID: int8Null(&d.ID), Qty: pgtype.Int4{Int32: -d.Amount, Valid: true}}); err != nil {
			return fmt.Errorf("store: consumption audit: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// LoadItemRevision is for releasing a fenced aggregate on disconnect.
// Spent roots have no location, so a joined inventory read is insufficient.
func (s *PGStore) LoadItemRevision(ctx context.Context, id int64) (int64, error) {
	it, err := gen.New(s.pool).GetItemInstanceByID(ctx, id)
	if err != nil {
		return 0, err
	}
	return it.Revision, nil
}
