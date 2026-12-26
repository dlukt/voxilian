package store

import (
	"context"
	"time"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5/pgtype"
)

// ItemWitness binds an offered descendant to its exact position and
// version. It is locked but never rewritten when the outer bag moves.
type ItemWitness struct {
	ID, RootID, ParentID, ExpectedRevision int64
}

func (r TransferRequest) validTrade() bool {
	if len(r.Characters) != 2 || len(r.Moves)+len(r.Contents) > 64 {
		return false
	}
	counts := map[int64]int{}
	owner := map[int64]int64{}
	for _, m := range r.Moves {
		owner[m.ID] = m.From.Owner
		counts[m.From.Owner]++
	}
	for _, c := range r.Contents {
		if c.ID <= 0 || c.ExpectedRevision < 0 || c.ParentID <= 0 || owner[c.RootID] == 0 || owner[c.ID] != 0 {
			return false
		}
		counts[owner[c.RootID]]++
	}
	for _, count := range counts {
		if count > 32 {
			return false
		}
	}
	return true
}

// LockTransferItems acquired all expected roots and descendants by ID.
// The containment lock orders this second read against reparenting.
// A previously unseen child (or a missing one) invalidates consent.
func (s *PGStore) verifyTrade(ctx context.Context, q *gen.Queries, r TransferRequest, locked []int64) error {
	roots := locked[:len(r.Moves)]
	rows, err := loadContents(ctx, q, roots)
	if err != nil {
		return err
	}
	expected := make(map[int64]ItemWitness, len(r.Contents))
	for _, c := range r.Contents {
		expected[c.ID] = c
	}
	if len(rows) != len(expected) || len(expected) != len(r.Contents) {
		s.recordStale("item")
		return staleRevision("trade contents", roots[0], r.Moves[0].ExpectedRevision)
	}
	for _, c := range rows {
		w, ok := expected[c.Item.ID]
		if !ok || w.RootID != c.RootID || w.ParentID != c.ParentID || w.ExpectedRevision != c.Item.Revision {
			s.recordStale("item")
			return staleRevision("trade child", c.Item.ID, w.ExpectedRevision)
		}
	}
	protected, err := q.HasTransferProtection(ctx, gen.HasTransferProtectionParams{Ids: locked, Instant: pgtype.Timestamptz{Time: time.Unix(r.At, 0), Valid: true}})
	if err != nil {
		return err
	}
	if protected {
		return ErrProtectedItem
	}
	return nil
}
