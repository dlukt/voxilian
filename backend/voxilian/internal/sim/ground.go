package sim

import (
	"context"
	"encoding/json"
	"math"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

// Stable EntityEntry kinds, §9.7.5.
const (
	KindPlayer uint8 = iota + 1
	KindHostile
	KindNPC
	KindGroundItem
	KindCorpse
	KindMobCorpse
	KindManaNode
	KindWall
	KindRift
)

type WorldEvent struct {
	Appearance Appearance
	Entity     EntityID
	Kind       uint8
	Proto      uint16
	Position   world.Vec3
	Tick       uint32
	Removed    bool
}

type WorldObserver func(WorldEvent)

// GroundObject is the owner-only projection of an item or corpse.
// Only its public presentation crosses the observation boundary.
type GroundObject struct {
	WasGood                   bool
	Contents                  []ContainedItem
	Mob                       uint16
	Kind                      uint8
	ID, Revision              int64
	Position                  world.Vec3
	Item                      PlayerInventoryItemState
	Victim                    CharacterID
	ProtectedUntil, ExpiresAt int64
}
type groundKey struct {
	kind uint8
	id   int64
}
type groundState struct {
	defiles    recentDefiles
	cells      map[world.CellCoord]map[EntityID]struct{}
	claims     map[EntityID]OpID
	objects    map[EntityID]GroundObject
	byKey      map[groundKey]EntityID
	nextExpiry int64
}

func newGroundState() groundState {
	return groundState{cells: make(map[world.CellCoord]map[EntityID]struct{}), claims: make(map[EntityID]OpID), objects: make(map[EntityID]GroundObject), byKey: make(map[groundKey]EntityID)}
}
func (o GroundObject) clone() GroundObject {
	o.Contents = cloneContents(o.Contents)
	o.Item.Enchants = slices.Clone(o.Item.Enchants)
	return o
}
func (o GroundObject) valid() bool {
	if o.ID <= 0 || o.Revision < 0 || o.Victim < 0 || world.ValidatePosition(o.Position) != nil {
		return false
	}
	if len(o.Contents) > 0 && (o.Kind != KindGroundItem || ValidateInventory([]PlayerInventoryItemState{o.Item}, o.Contents) != nil) {
		return false
	}
	if o.Kind != KindMobCorpse && o.Mob != 0 || o.WasGood && o.Kind != KindCorpse {
		return false
	}
	switch o.Kind {
	case KindMobCorpse:
		return o.Mob != 0 && o.Victim == 0 && o.ExpiresAt > 0 && o.ProtectedUntil == 0 && o.Item.ID == 0 && o.Item.ProtoID == 0
	case KindGroundItem:
		return o.Item.ID == o.ID && o.Item.ProtoID > 0 && o.Item.ProtoID <= math.MaxUint16 && o.Item.Qty > 0 && o.Item.Qty <= math.MaxUint16 && o.Item.Slot == "" && json.Valid(o.Item.Enchants) && o.ExpiresAt == 0 && (o.Victim == 0) == (o.ProtectedUntil == 0)
	case KindCorpse:
		return o.Item.ID == 0 && o.Item.ProtoID == 0 && o.Victim > 0 && o.ExpiresAt > 0
	}
	return false
}
func (e *Engine) GroundObject(id EntityID) (GroundObject, bool) {
	o, ok := e.ground.objects[id]
	return o.clone(), ok
}
func (e *Engine) worldEvent(id EntityID, o GroundObject, removed bool) {
	if e.worldEvents != nil {
		proto := uint16(o.Item.ProtoID)
		if o.Kind == KindMobCorpse {
			proto = o.Mob
		}
		e.worldEvents(WorldEvent{Entity: id, Kind: o.Kind, Proto: proto, Position: o.Position, Tick: e.CurrentTick(), Removed: removed})
	}
}
func (e *Engine) removeGround(id EntityID) {
	o, ok := e.ground.objects[id]
	if !ok {
		return
	}
	cell, _ := world.CellForPosition(o.Position)
	delete(e.ground.cells[cell], id)
	if len(e.ground.cells[cell]) == 0 {
		delete(e.ground.cells, cell)
	}
	delete(e.ground.byKey, groundKey{o.Kind, o.ID})
	delete(e.ground.objects, id)
	e.worldEvent(id, o, true)
}

// InstallGround consumes a materialized snapshot. Static placements
// share the monotonic entity ID allocator, but have no movement history,
// input queue or tick worklist entry.
func (e *Engine) InstallGround(objects []GroundObject) error {
	now := int64(0)
	if e.deathRuntime.NowSeconds != nil {
		now = e.deathRuntime.NowSeconds()
	}
	seen := make(map[groundKey]bool, len(objects))
	var fresh []GroundObject
	for _, o := range objects {
		key := groundKey{o.Kind, o.ID}
		if !o.valid() || seen[key] {
			return ErrActionDenied
		}
		seen[key] = true
		if o.ExpiresAt > 0 && o.ExpiresAt <= now {
			continue
		}
		if id, ok := e.ground.byKey[key]; ok {
			if e.ground.objects[id].Revision >= o.Revision {
				continue
			}
			if e.ground.claims[id] != 0 {
				return ErrPlayerBusy
			}
		}
		fresh = append(fresh, o.clone())
	}
	if len(fresh) > 0 && (e.registry.nextEntityID == 0 || math.MaxUint64-uint64(e.registry.nextEntityID) < uint64(len(fresh)-1)) {
		return ErrEntityIDExhausted
	}
	for _, o := range fresh {
		key := groundKey{o.Kind, o.ID}
		if old, ok := e.ground.byKey[key]; ok {
			e.removeGround(old)
		}
		id := e.registry.nextEntityID
		e.registry.nextEntityID++
		e.ground.objects[id], e.ground.byKey[key] = o, id
		cell, _ := world.CellForPosition(o.Position)
		if e.ground.cells[cell] == nil {
			e.ground.cells[cell] = make(map[EntityID]struct{})
		}
		e.ground.cells[cell][id] = struct{}{}
		if o.ExpiresAt > 0 && (e.ground.nextExpiry == 0 || o.ExpiresAt < e.ground.nextExpiry) {
			e.ground.nextExpiry = o.ExpiresAt
		}
		e.worldEvent(id, o, false)
	}
	return nil
}

func (e *Engine) expireGround() {
	if e.ground.nextExpiry == 0 || e.deathRuntime.NowSeconds == nil {
		return
	}
	now := e.deathRuntime.NowSeconds()
	if now < e.ground.nextExpiry {
		return
	}
	e.ground.nextExpiry = 0
	var expired []EntityID
	for id, o := range e.ground.objects {
		if o.ExpiresAt == 0 {
			continue
		}
		if o.ExpiresAt <= now {
			expired = append(expired, id)
		} else if e.ground.nextExpiry == 0 || o.ExpiresAt < e.ground.nextExpiry {
			e.ground.nextExpiry = o.ExpiresAt
		}
	}
	slices.Sort(expired)
	for _, id := range expired {
		e.removeGround(id)
	}
}

type groundRequest []GroundObject

func (r groundRequest) apply(e *Engine) (struct{}, error) { return struct{}{}, e.InstallGround(r) }
func (e *Engine) EnqueueGround(ctx context.Context, objects []GroundObject) error {
	frozen := make(groundRequest, len(objects))
	for i, o := range objects {
		frozen[i] = o.clone()
	}
	_, err := submitOwner(ctx, e, frozen)
	return err
}
