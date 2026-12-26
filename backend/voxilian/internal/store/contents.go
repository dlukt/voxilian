package store

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/dlukt/voxilian/internal/store/gen"
)

// ContainedItem belongs to its immediate parent. RootID identifies the
// direct inventory or ground item controlling the entire subtree.
type ContainedItem struct {
	RootID, ParentID int64
	Item             PlayerBootstrapItemSnapshot
}

// The query is bounded at one level past the maximum supported depth
// so a corrupt deep tree fails recovery rather than being truncated.
func loadContents(ctx context.Context, q *gen.Queries, roots []int64) ([]ContainedItem, error) {
	return loadBoundedContents(ctx, q, roots, 0)
}

func loadBoundedContents(ctx context.Context, q *gen.Queries, roots []int64, limit int32) ([]ContainedItem, error) {
	if len(roots) == 0 {
		return nil, nil
	}
	rows, err := q.ListItemContents(ctx, gen.ListItemContentsParams{Roots: roots, MaxRows: limit})
	if err != nil {
		return nil, fmt.Errorf("store: load item tree: %w", err)
	}
	sizes := make(map[int64]int)
	var out []ContainedItem
	for _, row := range rows {
		sizes[row.RootID]++
		if !row.ParentID.Valid || !row.Slot.Valid || row.Depth > 16 || row.Qty < 1 || row.Qty > math.MaxUint16 || sizes[row.RootID] >= 1024 {
			return nil, errors.New("store: invalid contained inventory")
		}
		out = append(out, ContainedItem{RootID: row.RootID, ParentID: row.ParentID.Int64, Item: PlayerBootstrapItemSnapshot{
			ID: row.ID, Revision: row.Revision, ProtoID: row.Proto, Qty: row.Qty, Hits: row.Hits, Enchants: row.Enchants, Slot: row.Slot.String,
		}})
	}
	return out, nil
}
