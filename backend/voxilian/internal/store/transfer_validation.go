package store

import (
	"context"

	"github.com/dlukt/voxilian/internal/store/gen"
)

func (p Place) direct() bool    { return p.Owner > 0 && p.Parent == 0 && p.Region == "" && p.Slot != "" }
func (p Place) pack() bool      { return p.direct() && p.Slot == "pack" }
func (p Place) ground() bool    { return p.Owner == 0 && p.Parent == 0 && p.Region == "" && p.Slot == "" }
func (p Place) contained() bool { return p.Owner > 0 && p.Parent > 0 && p.Region == "" && p.Slot != "" }

func (m ItemMovement) valid(owners map[int64]CharacterSnapshot) bool {
	a, b := m.From, m.To
	if a.Owner != 0 && owners[a.Owner].ID == 0 || b.Owner != 0 && owners[b.Owner].ID == 0 ||
		m.Kind != LedgerGift && m.Before != m.Qty {
		return false
	}
	switch m.Kind {
	case LedgerPickup:
		return a.ground() && b.pack()
	case LedgerDrop:
		return a.direct() && b.ground()
	case LedgerPut:
		return a.direct() && b.contained() && b.Slot == "pack" && a.Owner == b.Owner
	case LedgerUnpack:
		return a.contained() && b.pack() && a.Owner == b.Owner
	case LedgerGift, LedgerTrade:
		return a.direct() && b.pack() && a.Owner != b.Owner
	case LedgerEquip:
		return a.direct() && b.direct() && a.Owner == b.Owner && a.pack() != b.pack()
	}
	return false
}

type lockedItemData struct {
	items     map[int64]gen.ItemInstance
	locations map[int64]gen.ItemLocation
	protos    map[int32]gen.GetTransferPrototypesRow
}

func lockItemData(ctx context.Context, q *gen.Queries, ids []int64) (lockedItemData, error) {
	var data lockedItemData
	roots, err := q.LockTransferItems(ctx, ids)
	if err != nil {
		return data, err
	}
	if err = q.LockItemContainmentGraph(ctx, itemContainmentLockKey); err != nil {
		return data, err
	}
	data.items = make(map[int64]gen.ItemInstance, len(roots))
	data.locations = make(map[int64]gen.ItemLocation, len(roots))
	data.protos = make(map[int32]gen.GetTransferPrototypesRow)
	var rootIDs []int64
	var protoIDs []int32
	for _, r := range roots {
		data.items[r.ID] = r
		rootIDs = append(rootIDs, r.ID)
		protoIDs = append(protoIDs, r.Proto)
	}
	rows, err := q.ReadTransferLocations(ctx, rootIDs)
	if err != nil {
		return data, err
	}
	for _, loc := range rows {
		data.locations[loc.ItemID] = loc
	}
	protos, err := q.GetTransferPrototypes(ctx, protoIDs)
	if err != nil {
		return data, err
	}
	for _, p := range protos {
		data.protos[p.ID] = p
	}
	return data, nil
}

func (d lockedItemData) located(id int64, from Place) bool {
	l, ok := d.locations[id]
	if !ok {
		return false
	}
	switch l.Kind {
	case 0:
		return from.direct() && l.CharacterID.Int64 == from.Owner && l.Slot.String == from.Slot
	case 1:
		return from.ground() && from.Position == (GroundPosition{X: l.PosX.Int64, Y: l.PosY.Int64, Z: l.PosZ.Int64})
	case 4:
		return from.contained() && l.ContainerItemID.Int64 == from.Parent && l.Slot.String == from.Slot && d.ancestry(from.Parent, 0, from.Owner) == nil
	}
	return false
}

func (d lockedItemData) ancestry(parent, moving, owner int64) error {
	for range 16 {
		if parent == moving {
			return ErrContainerCycle
		}
		l, ok := d.locations[parent]
		if !ok || d.items[parent].Qty <= 0 {
			return ErrInvalidTransfer
		}
		if l.Kind == 0 && l.CharacterID.Int64 == owner {
			return nil
		}
		if l.Kind != 4 {
			return ErrInvalidTransfer
		}
		parent = l.ContainerItemID.Int64
	}
	return ErrContainerCycle
}
func (d lockedItemData) checkDestination(m ItemMovement) error {
	const containerKind = 8
	switch m.Kind {
	case LedgerPut:
		if d.protos[d.items[m.To.Parent].Proto].Kind != containerKind {
			return ErrInvalidTransfer
		}
		return d.ancestry(m.To.Parent, m.ID, m.To.Owner)
	case LedgerEquip:
		p := d.protos[m.ProtoID]
		const ammoKind = 4
		if !p.Slot.Valid || p.Kind < 1 || p.Kind > ammoKind || (p.Kind == ammoKind) != (p.Slot.String == "quiver") || m.From.Slot != p.Slot.String && m.To.Slot != p.Slot.String {
			return ErrInvalidTransfer
		}
	case LedgerGift:
		if m.Qty < m.Before && d.protos[m.ProtoID].Kind == containerKind {
			return ErrInvalidTransfer
		}
	}
	return nil
}

// Validate the final state, including all contained children and both
// sides of a swap. Temporary duplicate equipment slots never escape.
func checkInventoryResult(ctx context.Context, q *gen.Queries, owner int64) error {
	rows, err := q.ListCharacterInventoryItems(ctx, int8Null(&owner))
	if err != nil {
		return err
	}
	slots := make(map[string]bool)
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if slot := r.Slot.String; slot != "" && slot != "pack" {
			if slots[slot] {
				return ErrInvalidTransfer
			}
			slots[slot] = true
		}
		ids = append(ids, r.ID)
	}
	contents, err := loadContents(ctx, q, ids)
	if err != nil {
		return err
	}
	if len(rows)+len(contents) > 1024 {
		return ErrInvalidTransfer
	}
	return nil
}
