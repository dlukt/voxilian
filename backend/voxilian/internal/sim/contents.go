package sim

import (
	"encoding/json"
	"math"
	"slices"
	"unicode/utf8"
)

const (
	InventoryLimit = 1024
	MaxBagDepth    = 16
)

// ContainedItem is a separate private projection. Death, equipment
// and reagent policies see direct roots only.
type ContainedItem struct {
	RootID, ParentID int64
	Item             PlayerInventoryItemState
}

func cloneContents(src []ContainedItem) []ContainedItem {
	dst := slices.Clone(src)
	for i := range dst {
		dst[i].Item.Enchants = slices.Clone(dst[i].Item.Enchants)
	}
	return dst
}

func representableItem(item PlayerInventoryItemState) bool {
	return item.ID > 0 && item.ProtoID > 0 && item.ProtoID <= math.MaxUint16 && item.Qty > 0 && item.Qty <= math.MaxUint16 &&
		len(item.Slot) <= 1024 && utf8.ValidString(item.Slot) && json.Valid(item.Enchants)
}

// ValidateInventory verifies all paths terminate at their declared
// direct roots. The depth bound also rejects parent cycles. No caller
// ordering is required, including after a nested bag is unpacked.
func ValidateInventory(roots []PlayerInventoryItemState, contents []ContainedItem) error {
	if len(roots)+len(contents) > InventoryLimit {
		return ErrActionDenied
	}
	parents := make(map[int64]int64, len(roots)+len(contents))
	for _, r := range roots {
		if _, ok := parents[r.ID]; ok || !representableItem(r) {
			return ErrActionDenied
		}
		parents[r.ID] = 0
	}
	for _, c := range contents {
		if _, ok := parents[c.Item.ID]; ok || c.ParentID <= 0 || !representableItem(c.Item) {
			return ErrActionDenied
		}
		parents[c.Item.ID] = c.ParentID
	}
	for _, c := range contents {
		id := c.ParentID
		for depth := 1; ; depth++ {
			p, ok := parents[id]
			if !ok || depth > MaxBagDepth {
				return ErrActionDenied
			}
			if p == 0 {
				if id != c.RootID {
					return ErrActionDenied
				}
				break
			}
			id = p
		}
	}
	return nil
}

func (p *entity) retainOwnedContents() {
	if len(p.contents) == 0 {
		return
	}
	owners := make(map[int64]bool, len(p.durable.Items))
	for _, i := range p.durable.Items {
		owners[i.ID] = true
	}
	p.contents = slices.DeleteFunc(p.contents, func(c ContainedItem) bool { return !owners[c.RootID] })
}
