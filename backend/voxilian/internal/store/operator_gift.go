package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const LedgerOperatorGift int16 = 30

type OperatorGift struct {
	Actor, Account, Character, ExpectedRevision int64
	Proto, Quantity                             uint16
}

func issuePackStack(ctx context.Context, q *gen.Queries, owner int64, proto, qty, hits int32) (int64, error) {
	it, err := q.InsertItemInstance(ctx, gen.InsertItemInstanceParams{Proto: proto, Hits: hits, Qty: qty, Enchants: []byte("{}")})
	if err != nil {
		return 0, err
	}
	slot := "pack"
	_, err = q.UpsertItemLocation(ctx, gen.UpsertItemLocationParams{Kind: itemLocationInventory, ItemID: it.ID, CharacterID: int8Null(&owner), Slot: textNull(&slot)})
	if err != nil {
		return 0, err
	}
	return it.ID, nil
}

func giftDurability(ctx context.Context, q *gen.Queries, g OperatorGift) (int32, error) {
	rows, err := q.LockServiceProducts(ctx, []int32{int32(g.Proto)})
	if err != nil {
		return 0, err
	}
	if len(rows) != 1 || rows[0].Version < 1 {
		return 0, ErrInvalidTransfer
	}
	switch rows[0].Kind {
	case 0, 4, 5, 6, 7: // currency, ammunition, reagents, food, potions
	case 1, 2, 3, 8, 9:
		if g.Quantity != 1 {
			return 0, ErrInvalidTransfer
		}
	default:
		return 0, ErrInvalidTransfer
	}
	var base struct{ Hits *int32 }
	if json.Unmarshal(rows[0].Base, &base) != nil || base.Hits == nil || *base.Hits < 0 {
		return 0, ErrInvalidTransfer
	}
	return *base.Hits, nil
}

// GiveItem requires a verified development operator and offline recipient
// under the account guard. Advance only the root revision. Preserve all
// character fields, abilities and pending recovery state.
func (s *PGStore) GiveItem(ctx context.Context, g OperatorGift) (int64, error) {
	if g.Actor <= 0 || g.Account <= 0 || g.Character <= 0 || g.ExpectedRevision < 0 || g.Proto == 0 || g.Quantity == 0 {
		return 0, ErrInvalidTransfer
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := gen.New(tx)
	ch, err := q.GetLiveCharacterForAccount(ctx, gen.GetLiveCharacterForAccountParams{ID: g.Character, AccountID: g.Account})
	if err != nil {
		return 0, err
	}
	if ch.Revision == g.ExpectedRevision {
		_, err = q.CASUpdateCharacterSnapshot(ctx, gen.CASUpdateCharacterSnapshotParams{
			ID: ch.ID, ExpectedRevision: ch.Revision, Karma: ch.Karma, PosX: ch.PosX, PosY: ch.PosY, PosZ: ch.PosZ, Vitals: ch.Vitals, Advancement: ch.Advancement, Flags: ch.Flags,
		})
	}
	if ch.Revision != g.ExpectedRevision || errors.Is(err, pgx.ErrNoRows) {
		s.recordStale("character")
		return 0, staleRevision("operator gift", ch.ID, g.ExpectedRevision)
	}
	if err != nil {
		return 0, err
	}
	hits, err := giftDurability(ctx, q, g)
	if err != nil {
		return 0, err
	}
	if err = q.LockItemContainmentGraph(ctx, itemContainmentLockKey); err != nil {
		return 0, err
	}
	id, err := issuePackStack(ctx, q, ch.ID, int32(g.Proto), int32(g.Quantity), hits)
	if err != nil {
		return 0, err
	}
	if err = checkInventoryResult(ctx, q, ch.ID); err != nil {
		return 0, err
	}
	_, err = q.InsertLedger(ctx, gen.InsertLedgerParams{Kind: LedgerOperatorGift, ActorAccountID: int8Null(&g.Actor), CptyCharacterID: int8Null(&ch.ID), Qty: pgtype.Int4{Int32: int32(g.Quantity), Valid: true}, ItemID: int8Null(&id)})
	if err != nil {
		return 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	return id, nil
}
