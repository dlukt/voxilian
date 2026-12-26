package store

import (
	"context"
	"encoding/json"
	"math"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	LedgerConjure int16 = 20 + iota
	LedgerModify
	LedgerExpend
	LedgerSwap
)

func (m ItemMovement) spellMovement() bool { return m.Kind >= LedgerConjure && m.Kind <= LedgerSwap }
func (m ItemMovement) validMagicAttributes() bool {
	var object map[string]json.RawMessage
	return m.Hits >= 0 && json.Unmarshal(m.Enchants, &object) == nil && object != nil
}

// Lock only pre-existing items. The database allocates the product ID
// during the same transaction, after all input proofs have passed.
func (r TransferRequest) spellLocks(owners map[int64]CharacterSnapshot) ([]int64, error) {
	swap := r.Moves[0].Kind == LedgerSwap
	if swap && (len(owners) != 2 || len(r.Moves) != 2 || r.Moves[0].To.Owner != r.Moves[1].From.Owner || r.Moves[1].To.Owner != r.Moves[0].From.Owner) {
		return nil, ErrInvalidTransfer
	}
	ids := make([]int64, 0, len(r.Moves))
	seen := make(map[int64]bool)
	for _, m := range r.Moves {
		if (m.Kind == LedgerSwap) != swap || seen[m.ID] || m.ProtoID < 1 || m.ProtoID > math.MaxUint16 || m.Qty <= 0 || m.Qty > math.MaxUint16 || m.ExpectedRevision < 0 {
			return nil, ErrInvalidTransfer
		}
		seen[m.ID] = true
		if m.Kind == LedgerConjure {
			if m.ID != 0 || m.ExpectedRevision != 0 || m.Before != 0 || m.From != (Place{}) || !m.To.pack() || m.To.Owner != r.Characters[0].ID || !m.validMagicAttributes() {
				return nil, ErrInvalidTransfer
			}
			continue
		}
		if m.ID <= 0 || m.Before < m.Qty || m.Before > math.MaxUint16 || !m.From.direct() || owners[m.From.Owner].ID == 0 {
			return nil, ErrInvalidTransfer
		}
		switch m.Kind {
		case LedgerModify:
			if m.From != m.To || m.Before != m.Qty || !m.validMagicAttributes() {
				return nil, ErrInvalidTransfer
			}
		case LedgerExpend:
			if m.To != (Place{}) || m.Hits != 0 || len(m.Enchants) != 0 {
				return nil, ErrInvalidTransfer
			}
		case LedgerSwap:
			if m.Before != m.Qty || m.From.Owner == m.To.Owner || !m.To.pack() || owners[m.To.Owner].ID == 0 || m.Hits != 0 || len(m.Enchants) != 0 {
				return nil, ErrInvalidTransfer
			}
		default:
			return nil, ErrInvalidTransfer
		}
		ids = append(ids, m.ID)
	}
	return ids, nil
}

func (r TransferRequest) checkSpellRoots(ctx context.Context, q *gen.Queries, ids []int64, data lockedItemData) error {
	children, err := loadContents(ctx, q, ids)
	if err != nil {
		return err
	}
	if len(children) > 0 {
		return ErrInvalidTransfer
	}
	const containerKind = 8
	for _, m := range r.Moves {
		if m.Kind == LedgerConjure {
			rows, err := q.GetTransferPrototypes(ctx, []int32{m.ProtoID})
			if err != nil {
				return err
			}
			if len(rows) != 1 || rows[0].Kind == containerKind {
				return ErrInvalidTransfer
			}
		} else if data.protos[m.ProtoID].Kind == containerKind {
			return ErrInvalidTransfer
		}
	}
	return nil
}

// The common transfer transaction holds every affected character,
// existing item and the containment graph. Swap uses ordinary movement
// to preserve the locked instance's actual hits and attributes.
func applySpellItem(ctx context.Context, q *gen.Queries, m ItemMovement, caster int64) (int64, error) {
	id, qty, owner := m.ID, m.Qty, m.From.Owner
	switch m.Kind {
	case LedgerConjure:
		item, err := q.InsertItemInstance(ctx, gen.InsertItemInstanceParams{Proto: m.ProtoID, Qty: m.Qty, Hits: m.Hits, Enchants: m.Enchants})
		if err != nil {
			return 0, err
		}
		id, owner = item.ID, m.To.Owner
		if _, err = q.UpsertItemLocation(ctx, gen.UpsertItemLocationParams{Kind: 0, ItemID: id, CharacterID: int8Null(&owner), Slot: textNull(&m.To.Slot)}); err != nil {
			return 0, err
		}
	case LedgerModify:
		if _, err := q.CASUpdateItemSnapshot(ctx, gen.CASUpdateItemSnapshotParams{ID: id, ExpectedRevision: m.ExpectedRevision, Qty: m.Qty, Hits: m.Hits, Enchants: m.Enchants}); err != nil {
			return 0, err
		}
	case LedgerExpend:
		remaining, err := q.CASConsumeItem(ctx, gen.CASConsumeItemParams{ItemID: id, ExpectedRevision: m.ExpectedRevision, OwnerID: owner, Proto: m.ProtoID, BeforeQty: m.Before, Amount: m.Qty})
		if err != nil {
			return 0, err
		}
		qty = -m.Qty
		if remaining == 0 {
			n, err := q.RetireConsumedLocation(ctx, gen.RetireConsumedLocationParams{ItemID: id, OwnerID: owner})
			if err != nil {
				return 0, err
			}
			if n != 1 {
				return 0, ErrInvalidTransfer
			}
		}
	default:
		return 0, ErrInvalidTransfer
	}
	audit := gen.InsertLedgerParams{Kind: m.Kind, ActorCharacterID: int8Null(&caster), ItemID: int8Null(&id), Qty: pgtype.Int4{Int32: qty, Valid: true}}
	if owner != caster {
		audit.CptyCharacterID = int8Null(&owner)
	}
	_, err := q.InsertLedger(ctx, audit)
	return id, err
}
