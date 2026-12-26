package sim

import (
	"context"
	"github.com/dlukt/voxilian/internal/world"
)

// Values are the ledger movement kinds in §9.8.1.
type ItemActionKind int16

const (
	PickupItem ItemActionKind = 3 + iota
	DropItem
	PutItem
	UnpackItem
	GiveItem
	EquipItem
	TradeItem
)

type ItemAction struct {
	Kind                  ItemActionKind
	Actor, Target, Ground EntityID
	Item, Container       int64
	Qty                   uint16
}

// Owner is the effective owner even for a nested placement. Only
// ground items have no owner. The Store derives the SQL location kind.
type ItemPlace struct {
	Owner        CharacterID
	Parent       int64
	Slot, Region string
	Position     world.Vec3
}
type ItemMove struct {
	Kind     ItemActionKind
	Item     PlayerInventoryItemState
	From, To ItemPlace
	Qty      int32
}

type itemPlan struct {
	container func(int32) bool
	Players   []PlayerView
	Moves     []ItemMove
	At        int64
	pickups   []EntityID
	drops     []GroundObject
}

type giftPreference struct {
	id      EntityID
	enabled bool
}

func (r giftPreference) apply(e *Engine) (struct{}, error) {
	return struct{}{}, e.SetGifts(r.id, r.enabled)
}
func (e *Engine) EnqueueSetGifts(ctx context.Context, id EntityID, enabled bool) error {
	_, err := submitOwner(ctx, e, giftPreference{id, enabled})
	return err
}
func (e *Engine) SetGifts(id EntityID, enabled bool) error {
	p, err := e.itemParticipant(id)
	if err != nil {
		return err
	}
	p.acceptsGifts = enabled
	return nil
}
func (e *Engine) itemParticipant(id EntityID) (*entity, error) {
	p, err := e.resolveActivePlayer(id)
	if err != nil {
		return nil, err
	}
	if p.durable == nil || p.vitals.HP <= 0 || p.portalInFlight {
		return nil, ErrActionDenied
	}
	return p, nil
}
func (e *Engine) contact(a, b world.Vec3) bool {
	d2 := distanceSquared(a, b)
	return d2 <= 4 && e.clearSight(a, b, d2)
}

func directPlace(owner CharacterID, it PlayerInventoryItemState) ItemPlace {
	return ItemPlace{Owner: owner, Slot: it.Slot}
}
func packPlace(owner CharacterID) ItemPlace { return ItemPlace{Owner: owner, Slot: "pack"} }

func (p *itemPlan) move(k ItemActionKind, item PlayerInventoryItemState, from, to ItemPlace, qty int32) {
	p.Moves = append(p.Moves, ItemMove{Kind: k, Item: item, From: from, To: to, Qty: qty})
}

// planItemAction reads only current owner facts. Mutations here touch
// detached views and cannot authorize a different request later.
func (e *Engine) planItemAction(r ItemAction) (itemPlan, error) {
	actor, err := e.itemParticipant(r.Actor)
	if err != nil {
		return itemPlan{}, err
	}
	p := itemPlan{Players: []PlayerView{actor.view()}}
	if e.deathRuntime.NowSeconds != nil {
		p.At = e.deathRuntime.NowSeconds()
	}
	owner := actor.characterID
	if r.Kind == GiveItem {
		peer, err := e.itemParticipant(r.Target)
		if err != nil {
			return itemPlan{}, err
		}
		if peer == actor || !peer.acceptsGifts || !e.contact(actor.position, peer.position) {
			return itemPlan{}, ErrActionDenied
		}
		p.Players = append(p.Players, peer.view())
	}
	v := &p.Players[0]
	if it := v.direct(r.Item); it != nil && r.Kind != PickupItem {
		switch r.Kind {
		case PutItem, DropItem:
			if it.directOnly() || e.curseLocked(*it) || r.Kind == PutItem && it.bonded() {
				return itemPlan{}, ErrActionDenied
			}
		case GiveItem:
			if !e.canHandOff(*it) || it.directOnly() && int32(r.Qty) != it.Qty {
				return itemPlan{}, ErrActionDenied
			}
		case EquipItem:
			if e.expired(*it) || e.curseLocked(*it) {
				return itemPlan{}, ErrActionDenied
			}
		}
	}
	switch r.Kind {
	case PickupItem:
		o, ok := e.GroundObject(r.Ground)
		if !ok || !e.mayPickUp(actor, o, 2, p.At) {
			return itemPlan{}, ErrActionDenied
		}
		p.pickup(r.Ground, o)
	case DropItem:
		if err := p.dropRoot(r.Item); err != nil {
			return itemPlan{}, err
		}
	case PutItem:
		bag, err := v.extractRoot(r.Item)
		if err != nil {
			return itemPlan{}, err
		}
		// Resolve the destination after extraction. This rules out the
		// moving root and all its descendants without a separate cycle walk.
		dest, root, ok := v.owned(r.Container)
		if !ok || e.container == nil || !e.container(dest.ProtoID) {
			return itemPlan{}, ErrActionDenied
		}
		p.move(r.Kind, bag.item, directPlace(owner, bag.item), ItemPlace{Owner: owner, Parent: r.Container, Slot: "pack"}, bag.item.Qty)
		v.put(bag, r.Container, root)
	case UnpackItem:
		item, err := v.unpack(r.Item, r.Container)
		if err != nil {
			return itemPlan{}, err
		}
		p.move(r.Kind, item, ItemPlace{Owner: owner, Parent: r.Container, Slot: item.Slot}, packPlace(owner), item.Qty)
	case GiveItem:
		if err := p.give(e, r); err != nil {
			return itemPlan{}, err
		}
	case EquipItem:
		if e.jigAt(actor) != nil || actor.morph(e.CurrentTick()) != nil {
			return itemPlan{}, ErrActionDenied
		}
		if err := p.equip(e, actor, r.Item); err != nil {
			return itemPlan{}, err
		}
	default:
		return itemPlan{}, ErrActionDenied
	}
	for _, v := range p.Players {
		if err := ValidateInventory(v.Durable.Items, v.Contents); err != nil {
			return itemPlan{}, err
		}
	}
	return p, nil
}

func (p *itemPlan) give(e *Engine, r ItemAction) error {
	from, to := &p.Players[0], &p.Players[1]
	qty := int32(r.Qty)
	item := from.direct(r.Item)
	if item == nil || qty <= 0 || qty > item.Qty {
		return ErrActionDenied
	}
	p.move(r.Kind, *item, directPlace(from.Entity.CharacterID, *item), packPlace(to.Entity.CharacterID), qty)
	if qty == item.Qty {
		bag, err := from.extractRoot(item.ID)
		if err != nil {
			return err
		}
		to.addPack(bag)
		return nil
	}
	if e.container != nil && e.container(item.ProtoID) || inventorySpace(*to) < 1 {
		return ErrActionDenied
	}
	for _, c := range from.Contents {
		if c.RootID == r.Item {
			return ErrActionDenied
		}
	}
	// The receiver's new direct item is added at completion, once its
	// database identity is known. Nothing is visible before commit.
	item.Qty -= qty
	return nil
}

func (p *itemPlan) equip(e *Engine, actor *entity, id int64) error {
	v := &p.Players[0]
	item := v.direct(id)
	if item == nil || e.equipment == nil {
		return ErrActionDenied
	}
	gear, ok := e.equipment(item.ProtoID)
	if !ok || gear.Slot == "" || gear.Slot == "pack" || item.Slot != "pack" && item.Slot != gear.Slot {
		return ErrActionDenied
	}
	owner := v.Entity.CharacterID
	change := func(it *PlayerInventoryItemState, slot string) {
		p.move(EquipItem, *it, directPlace(owner, *it), ItemPlace{Owner: owner, Slot: slot}, it.Qty)
		it.Slot = slot
	}
	if item.Slot == gear.Slot {
		change(item, "pack")
	} else {
		for i := range v.Durable.Items {
			old := &v.Durable.Items[i]
			if old.Slot == gear.Slot {
				if e.curseLocked(*old) {
					return ErrActionDenied
				}
				change(old, "pack")
			}
		}
		change(item, gear.Slot)
	}
	wear, err := e.loadout(&entity{durable: &v.Durable})
	if err == nil && wear.weaponItem.ID == id && wear.inheritance != "" && actor.skill(gear.Proficiency) < 50 {
		return ErrActionDenied
	}
	return err
}

func (p *itemPlan) dropRoot(id int64) error {
	v := &p.Players[0]
	bag, err := v.extractRoot(id)
	if err != nil {
		return err
	}
	pos := v.Entity.Position
	p.move(DropItem, bag.item, directPlace(v.Entity.CharacterID, bag.item), ItemPlace{Position: pos}, bag.item.Qty)
	bag.item.Slot = ""
	p.drops = append(p.drops, GroundObject{Kind: KindGroundItem, ID: id, Item: bag.item, Position: pos, Contents: bag.contents})
	return nil
}
