package sim

import (
	"cmp"
	"slices"
)

// parcel moves an outer item and the entire reachable tree. Only the
// outer location changes in PG. Children keep their immediate parents.
type parcel struct {
	item     PlayerInventoryItemState
	contents []ContainedItem
}

func (v *PlayerView) direct(id int64) *PlayerInventoryItemState {
	for i := range v.Durable.Items {
		if v.Durable.Items[i].ID == id {
			return &v.Durable.Items[i]
		}
	}
	return nil
}

func (v *PlayerView) owned(id int64) (item PlayerInventoryItemState, root int64, ok bool) {
	if it := v.direct(id); it != nil {
		return *it, id, true
	}
	for _, c := range v.Contents {
		if c.Item.ID == id {
			return c.Item, c.RootID, true
		}
	}
	return item, 0, false
}

func (v *PlayerView) extractRoot(id int64) (parcel, error) {
	for i, it := range v.Durable.Items {
		if it.ID != id {
			continue
		}
		out := parcel{item: it}
		v.Durable.Items = slices.Delete(v.Durable.Items, i, i+1)
		v.Contents = slices.DeleteFunc(v.Contents, func(c ContainedItem) bool {
			if c.RootID != id {
				return false
			}
			out.contents = append(out.contents, c)
			return true
		})
		return out, nil
	}
	return parcel{}, ErrActionDenied
}

func (v *PlayerView) addPack(p parcel) {
	p.item.Slot = "pack"
	v.Durable.Items = append(v.Durable.Items, p.item)
	v.Contents = append(v.Contents, p.contents...)
	slices.SortFunc(v.Durable.Items, func(a, b PlayerInventoryItemState) int { return cmp.Compare(a.ID, b.ID) })
}

// Unpack changes the root of each descendant, even when the original
// projection was not topologically sorted.
func (v *PlayerView) unpack(id, parent int64) (PlayerInventoryItemState, error) {
	parents := make(map[int64]int64, len(v.Contents))
	index := -1
	for i, c := range v.Contents {
		if c.Item.ID == id && c.ParentID == parent {
			index = i
		}
		parents[c.Item.ID] = c.ParentID
	}
	if index < 0 {
		return PlayerInventoryItemState{}, ErrActionDenied
	}
	item := v.Contents[index].Item
	v.Contents = slices.Delete(v.Contents, index, index+1)
	for i, c := range v.Contents {
		for p := c.ParentID; p > 0; p = parents[p] {
			if p == id {
				v.Contents[i].RootID = id
				break
			}
		}
	}
	v.addPack(parcel{item: item})
	return item, nil
}

func (v *PlayerView) put(p parcel, parent, root int64) {
	p.item.Slot = "pack"
	v.Contents = append(v.Contents, ContainedItem{RootID: root, ParentID: parent, Item: p.item})
	for _, c := range p.contents {
		c.RootID = root
		v.Contents = append(v.Contents, c)
	}
}

func inventorySpace(v PlayerView) int { return InventoryLimit - len(v.Durable.Items) - len(v.Contents) }
