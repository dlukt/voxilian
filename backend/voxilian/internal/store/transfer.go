package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	LedgerPickup int16 = 3 + iota
	LedgerDrop
	LedgerPut
	LedgerUnpack
	LedgerGift
	LedgerEquip
	LedgerTrade
)

var (
	ErrProtectedItem   = errors.New("store: pickup protection active")
	ErrInvalidTransfer = errors.New("store: invalid item movement")
)

type Place struct {
	Owner, Parent int64
	Slot, Region  string
	Position      GroundPosition
}

func (p Place) location() ItemLocationSnapshot {
	switch {
	case p.Owner == 0:
		return ItemLocationSnapshot{Kind: 1, PosX: &p.Position.X, PosY: &p.Position.Y, PosZ: &p.Position.Z}
	case p.Parent != 0:
		return ItemLocationSnapshot{Kind: 4, ContainerItemID: &p.Parent, Slot: &p.Slot}
	case p.Region != "":
		return ItemLocationSnapshot{Kind: 3, CharacterID: &p.Owner, VaultRegion: &p.Region, Slot: &p.Slot}
	default:
		return ItemLocationSnapshot{Kind: 0, CharacterID: &p.Owner, Slot: &p.Slot}
	}
}

type ItemMovement struct {
	Hits                 int32
	Enchants             []byte
	Kind                 int16
	ID, ExpectedRevision int64
	ProtoID, Before, Qty int32
	From, To             Place
}
type TransferRequest struct {
	Contents   []ItemWitness
	At         int64
	Characters []CharacterSnapshot
	Moves      []ItemMovement
}
type TransferResult struct{ Created []int64 }

func (s *PGStore) CommitTransfer(ctx context.Context, r TransferRequest) (TransferResult, error) {
	if r.At < 0 || len(r.Moves) == 0 || len(r.Moves) > 2048 || len(r.Characters) < 1 || len(r.Characters) > 2 {
		return TransferResult{}, ErrInvalidTransfer
	}
	chars := slices.Clone(r.Characters)
	slices.SortFunc(chars, func(a, b CharacterSnapshot) int { return cmp.Compare(a.ID, b.ID) })
	owners := make(map[int64]CharacterSnapshot, len(chars))
	for _, c := range chars {
		if c.ID <= 0 || c.ExpectedRevision < 0 || owners[c.ID].ID != 0 {
			return TransferResult{}, ErrInvalidTransfer
		}
		owners[c.ID] = c
	}
	trade := r.Moves[0].Kind == LedgerTrade
	if !trade && len(r.Contents) > 0 {
		return TransferResult{}, ErrInvalidTransfer
	}
	var lockIDs []int64
	magic := r.Moves[0].spellMovement()
	if magic {
		var err error
		lockIDs, err = r.spellLocks(owners)
		if err != nil {
			return TransferResult{}, err
		}
	} else {
		seen := make(map[int64]bool)
		for _, m := range r.Moves {
			if (m.Kind == LedgerTrade) != trade || m.ID <= 0 || seen[m.ID] || m.ExpectedRevision < 0 || m.ProtoID < 1 || m.ProtoID > math.MaxUint16 || m.Qty <= 0 ||
				m.Before < m.Qty || m.Before > math.MaxUint16 || !m.valid(owners) {
				return TransferResult{}, ErrInvalidTransfer
			}
			seen[m.ID] = true
			lockIDs = append(lockIDs, m.ID)
			if m.To.Parent != 0 {
				lockIDs = append(lockIDs, m.To.Parent)
			}
		}
	}
	if trade {
		if !r.validTrade() {
			return TransferResult{}, ErrInvalidTransfer
		}
		for _, c := range r.Contents {
			lockIDs = append(lockIDs, c.ID)
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TransferResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, c := range chars {
		if _, err := saveCharacterSnapshotTx(ctx, tx, c); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				s.recordStale("character")
				return TransferResult{}, staleRevision("transfer character", c.ID, c.ExpectedRevision)
			}
			return TransferResult{}, err
		}
	}
	q := gen.New(tx)
	data, err := lockItemData(ctx, q, lockIDs)
	if err != nil {
		return TransferResult{}, err
	}
	if magic {
		if err := r.checkSpellRoots(ctx, q, lockIDs, data); err != nil {
			return TransferResult{}, err
		}
	}
	for _, m := range r.Moves {
		if m.Kind == LedgerConjure {
			continue
		}
		item := data.items[m.ID]
		if item.Proto != m.ProtoID || item.Revision != m.ExpectedRevision || item.Qty != m.Before || !data.located(m.ID, m.From) {
			s.recordStale("item")
			return TransferResult{}, staleRevision("transfer item", m.ID, m.ExpectedRevision)
		}
		if !magic && m.Before > m.Qty {
			children, err := loadContents(ctx, q, []int64{m.ID})
			if err != nil {
				return TransferResult{}, err
			}
			if len(children) > 0 {
				return TransferResult{}, ErrInvalidTransfer
			}
		}
		if err := data.checkDestination(m); err != nil {
			return TransferResult{}, err
		}
		if m.Kind == LedgerPickup {
			if err := clearPickup(ctx, q, m.ID, owners[m.To.Owner], r.At); err != nil {
				return TransferResult{}, err
			}
		}
	}
	if trade {
		if err := s.verifyTrade(ctx, q, r, lockIDs); err != nil {
			return TransferResult{}, err
		}
	}
	var out TransferResult
	for _, m := range r.Moves {
		var id int64
		if magic && m.Kind != LedgerSwap {
			id, err = applySpellItem(ctx, q, m, r.Characters[0].ID)
		} else {
			id, err = applyItemMove(ctx, tx, q, m, data.items[m.ID])
		}
		if err != nil {
			return TransferResult{}, fmt.Errorf("store: move item %d: %w", m.ID, err)
		}
		if id != m.ID {
			out.Created = append(out.Created, id)
		}
	}
	for _, c := range chars {
		if err := checkInventoryResult(ctx, q, c.ID); err != nil {
			return TransferResult{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return TransferResult{}, err
	}
	return out, nil
}

func clearPickup(ctx context.Context, q *gen.Queries, id int64, c CharacterSnapshot, at int64) error {
	p, err := q.GetItemPKProtection(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if p.VictimCharacterID != c.ID && p.ExpiresAt.Time.After(time.Unix(at, 0)) {
		var v struct {
			Base int `json:"base_max"`
		}
		if json.Unmarshal(c.Vitals, &v) != nil || v.Base < 30 && c.Flags&0x40a == 0 {
			return ErrProtectedItem
		}
	}
	return q.DeleteItemPKProtection(ctx, id)
}

func applyItemMove(ctx context.Context, tx pgx.Tx, q *gen.Queries, m ItemMovement, item gen.ItemInstance) (int64, error) {
	dest := m.To.location()
	qty := m.Qty
	id := m.ID
	if m.Qty < m.Before {
		dest = m.From.location()
		qty = m.Before - m.Qty
	}
	if _, err := saveItemSnapshotTx(ctx, tx, ItemSnapshot{ID: m.ID, ExpectedRevision: m.ExpectedRevision, Qty: qty, Hits: item.Hits, Enchants: item.Enchants, Location: dest}); err != nil {
		return 0, err
	}
	if m.Qty < m.Before {
		split, err := q.InsertItemInstance(ctx, gen.InsertItemInstanceParams{Proto: item.Proto, Hits: item.Hits, Enchants: item.Enchants, Qty: m.Qty})
		if err != nil {
			return 0, err
		}
		id = split.ID
		if _, err = q.UpsertItemLocation(ctx, gen.UpsertItemLocationParams{Kind: 0, ItemID: id, CharacterID: int8Null(&m.To.Owner), Slot: textNull(&m.To.Slot)}); err != nil {
			return 0, err
		}
	}
	actor := m.From.Owner
	if actor == 0 {
		actor = m.To.Owner
	}
	ledger := gen.InsertLedgerParams{Kind: m.Kind, ActorCharacterID: int8Null(&actor), ItemID: int8Null(&id), Qty: pgtype.Int4{Int32: m.Qty, Valid: true}}
	if m.To.Owner != actor && m.To.Owner > 0 {
		ledger.CptyCharacterID = int8Null(&m.To.Owner)
	}
	_, err := q.InsertLedger(ctx, ledger)
	return id, err
}
