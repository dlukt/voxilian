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
	Contents           []ContainedItem
	ID, Revision       int64
	ProtoID, Qty, Hits int32
	Enchants           []byte
	Position           GroundPosition
	VictimID           int64
	ProtectedUntil     time.Time
}
type GroundCorpse struct {
	WasGood              bool
	ID, VictimID         int64
	Position             GroundPosition
	CreatedAt, ExpiresAt time.Time
}
type GroundMobCorpse struct {
	ID                   int64
	MobID                int32
	Position             GroundPosition
	CreatedAt, ExpiresAt time.Time
}
type GroundSnapshot struct {
	Mobs    []GroundMobCorpse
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
	roots := make([]int64, len(items))
	for i, r := range items {
		roots[i] = r.ID
	}
	contents, err := loadContents(ctx, q, roots)
	if err != nil {
		return GroundSnapshot{}, err
	}
	subtrees := make(map[int64][]ContainedItem)
	for _, c := range contents {
		subtrees[c.RootID] = append(subtrees[c.RootID], c)
	}
	corpses, err := q.ListLiveCorpses(ctx, gen.ListLiveCorpsesParams(args))
	if err != nil {
		return GroundSnapshot{}, fmt.Errorf("store: corpses: %w", err)
	}
	mobs, err := q.ListLiveMobCorpses(ctx, gen.ListLiveMobCorpsesParams(args))
	if err != nil {
		return GroundSnapshot{}, fmt.Errorf("store: mob corpses: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return GroundSnapshot{}, err
	}
	var out GroundSnapshot
	for _, i := range items {
		out.Items = append(out.Items, GroundItem{Contents: subtrees[i.ID], ID: i.ID, Revision: i.Revision, ProtoID: i.Proto, Qty: i.Qty, Hits: i.Hits, Enchants: i.Enchants, Position: GroundPosition{i.PosX.Int64, i.PosY.Int64, i.PosZ.Int64}, VictimID: i.VictimCharacterID.Int64, ProtectedUntil: i.ExpiresAt.Time})
	}
	for _, c := range corpses {
		out.Corpses = append(out.Corpses, GroundCorpse{WasGood: c.WasGood, ID: c.ID, VictimID: c.CharacterID, Position: GroundPosition{c.PosX, c.PosY, c.PosZ}, CreatedAt: c.CreatedAt.Time, ExpiresAt: c.ExpiresAt.Time})
	}
	for _, c := range mobs {
		out.Mobs = append(out.Mobs, GroundMobCorpse{ID: c.ID, MobID: c.MobID, Position: GroundPosition{c.PosX, c.PosY, c.PosZ}, CreatedAt: c.CreatedAt.Time, ExpiresAt: c.ExpiresAt.Time})
	}
	return out, nil
}
