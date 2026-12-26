package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type CorpseClaim struct {
	ID, VictimID int64
	AsOf         time.Time
	RequireGood  bool
}

var ErrCorpseUnavailable = errors.New("store: corpse unavailable")

// CommitCorpseSpell advances the caster revision and retires only the
// specified body. It cannot change the deceased's pending cost or drops.
func (s *PGStore) CommitCorpseSpell(ctx context.Context, after CharacterSnapshot, claim CorpseClaim) (int64, error) {
	if after.ID <= 0 || after.ExpectedRevision < 0 || claim.ID <= 0 || claim.VictimID <= 0 || claim.AsOf.Unix() < 0 {
		return 0, ErrCorpseUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("store: begin corpse spell: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rev, err := saveCharacterSnapshotTx(ctx, tx, after)
	if errors.Is(err, pgx.ErrNoRows) {
		s.recordStale("character")
		return 0, staleRevision("corpse spell", after.ID, after.ExpectedRevision)
	}
	if err != nil {
		return 0, fmt.Errorf("store: save corpse spell caster: %w", err)
	}
	n, err := gen.New(tx).ConsumeCorpse(ctx, gen.ConsumeCorpseParams{ID: claim.ID, CharacterID: claim.VictimID, AsOf: pgtype.Timestamptz{Time: claim.AsOf, Valid: true}, RequireGood: claim.RequireGood})
	if err != nil {
		return 0, fmt.Errorf("store: consume corpse: %w", err)
	}
	if n != 1 {
		return 0, ErrCorpseUnavailable
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("store: commit corpse spell: %w", err)
	}
	return rev, nil
}
