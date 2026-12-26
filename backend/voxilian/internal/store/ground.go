package store

import (
	"context"
	"fmt"
	"time"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5/pgtype"
)

type GroundPosition struct{ X, Y, Z int64 }

type GroundItem struct {
	ID, Revision       int64
	ProtoID, Qty, Hits int32
	Enchants           []byte
	Position           GroundPosition
	VictimID           int64
	ProtectedUntil     time.Time
}
type GroundCorpse struct {
	ID, VictimID         int64
	Position             GroundPosition
	CreatedAt, ExpiresAt time.Time
}
type GroundSnapshot struct {
	Items   []GroundItem
	Corpses []GroundCorpse
}

// LoadGround reads current placements and active protections, never the
// audit ledger. A nil position loads the complete startup projection.
func (s *PGStore) LoadGround(ctx context.Context, position *GroundPosition, now time.Time) (GroundSnapshot, error) {
	tx, err := beginDeathRecoveryTx(ctx, s.pool)
	if err != nil {
		return GroundSnapshot{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := gen.New(tx)
	args := gen.ListGroundItemsParams{AllPositions: position == nil, AsOf: pgtype.Timestamptz{Time: now, Valid: true}}
	if position != nil {
		args.X, args.Y, args.Z = position.X, position.Y, position.Z
	}
	items, err := q.ListGroundItems(ctx, args)
	if err != nil {
		return GroundSnapshot{}, fmt.Errorf("store: ground items: %w", err)
	}
	corpses, err := q.ListLiveCorpses(ctx, gen.ListLiveCorpsesParams(args))
	if err != nil {
		return GroundSnapshot{}, fmt.Errorf("store: corpses: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return GroundSnapshot{}, err
	}
	var out GroundSnapshot
	for _, i := range items {
		out.Items = append(out.Items, GroundItem{ID: i.ID, Revision: i.Revision, ProtoID: i.Proto, Qty: i.Qty, Hits: i.Hits, Enchants: i.Enchants, Position: GroundPosition{i.PosX.Int64, i.PosY.Int64, i.PosZ.Int64}, VictimID: i.VictimCharacterID.Int64, ProtectedUntil: i.ExpiresAt.Time})
	}
	for _, c := range corpses {
		out.Corpses = append(out.Corpses, GroundCorpse{ID: c.ID, VictimID: c.CharacterID, Position: GroundPosition{c.PosX, c.PosY, c.PosZ}, CreatedAt: c.CreatedAt.Time, ExpiresAt: c.ExpiresAt.Time})
	}
	return out, nil
}
