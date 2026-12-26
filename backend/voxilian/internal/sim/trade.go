package sim

import (
	"bytes"
	"context"
	"maps"
	"math"
	"slices"
)

const TradeSideLimit = 32

type TradeAction uint8

const (
	OpenTrade TradeAction = iota + 1
	CounterTrade
	AcceptTrade
	CancelTrade
)

// Revision is supplied by the session's acknowledgment barrier. Neither
// a durable item ID nor a revision is accepted directly from the wire.
type TradeRequest struct {
	Action        TradeAction
	Actor, Target EntityID
	Revision      uint64
	Items         []int64
}

type TradeStage uint8

const (
	TradeUpdated TradeStage = iota + 1
	TradeCanceled
	TradeCompleted
)

type TradeSide struct {
	Player   EntityID
	Items    []PlayerInventoryItemState
	Contents []ContainedItem
}

type TradeEvent struct {
	Stage    TradeStage
	Revision uint64
	Sides    [2]TradeSide
	Accepted [2]bool
}

type exchange struct {
	terms    TradeEvent
	deadline uint64
}

func (e *Engine) publishTrade(x *exchange, stage TradeStage) {
	if e.tradeEvents == nil {
		return
	}
	ev := x.terms
	ev.Stage = stage
	for i := range ev.Sides {
		s := &ev.Sides[i]
		s.Items = slices.Clone(s.Items)
		for j := range s.Items {
			s.Items[j].Enchants = slices.Clone(s.Items[j].Enchants)
		}
		s.Contents = cloneContents(s.Contents)
	}
	e.tradeEvents(ev)
}

func (e *Engine) unlinkTrade(x *exchange) {
	for _, s := range x.terms.Sides {
		delete(e.trades, s.Player)
	}
}

func (e *Engine) cancelTrade(id EntityID) {
	if x := e.trades[id]; x != nil {
		e.unlinkTrade(x)
		e.publishTrade(x, TradeCanceled)
	}
}

func (e *Engine) tradeInRange(x *exchange) bool {
	var players [2]*entity
	for i, s := range x.terms.Sides {
		p, err := e.registry.lookup(s.Player)
		if err != nil || p.lifeState != PlayerLifeAlive || p.vitals.HP <= 0 || p.portalInFlight || p.recoveryRequired || p.durable == nil {
			return false
		}
		for _, it := range s.Items {
			if !e.canHandOff(it) {
				return false
			}
		}
		players[i] = p
	}
	return e.elapsedTicks < x.deadline && e.contact(players[0].position, players[1].position)
}

// Movement, deadlines and damage are observed even if neither player
// sends more input. Inventory validity is checked at each commit.
func (e *Engine) stepTrades() {
	if len(e.trades) == 0 {
		return
	}
	for _, id := range slices.Sorted(maps.Keys(e.trades)) {
		if x := e.trades[id]; x != nil && id == x.terms.Sides[0].Player && !e.tradeInRange(x) {
			e.cancelTrade(id)
		}
	}
}

func offerSide(p *entity, ids []int64) (TradeSide, error) {
	if len(ids) > TradeSideLimit {
		return TradeSide{}, ErrActionDenied
	}
	side := TradeSide{Player: p.id}
	v := p.view()
	for _, id := range ids {
		// Extraction also rejects repeated roots and contained item IDs.
		tree, err := v.extractRoot(id)
		if err != nil || tree.item.Qty < 1 || tree.item.Qty > math.MaxUint16 {
			return TradeSide{}, ErrActionDenied
		}
		if len(side.Items)+1+len(side.Contents)+len(tree.contents) > TradeSideLimit {
			return TradeSide{}, ErrActionDenied
		}
		side.Items = append(side.Items, tree.item)
		side.Contents = append(side.Contents, tree.contents...)
	}
	return side, nil
}

func sameTradeItem(a, b PlayerInventoryItemState) bool {
	return a.ID == b.ID && a.ProtoID == b.ProtoID && a.Qty == b.Qty && a.Hits == b.Hits && a.Slot == b.Slot && bytes.Equal(a.Enchants, b.Enchants)
}

// A preview binds all observable terms and the exact durable tree,
// including children and unexposed enchantments. Moving an unrelated
// item does not invalidate either side's consent.
func (s TradeSide) current(p *entity) bool {
	ids := make([]int64, len(s.Items))
	for i, it := range s.Items {
		ids[i] = it.ID
	}
	live, err := offerSide(p, ids)
	return err == nil && slices.EqualFunc(live.Items, s.Items, sameTradeItem) && slices.EqualFunc(live.Contents, s.Contents, func(a, b ContainedItem) bool {
		return a.ParentID == b.ParentID && a.RootID == b.RootID && sameTradeItem(a.Item, b.Item)
	})
}

func (e *Engine) validateTrade(id EntityID) {
	x := e.trades[id]
	if x == nil {
		return
	}
	if !e.tradeInRange(x) {
		e.cancelTrade(id)
		return
	}
	for _, s := range x.terms.Sides {
		p, _ := e.registry.lookup(s.Player)
		if !s.current(p) {
			e.cancelTrade(id)
			return
		}
	}
}

func (e *Engine) replaceTradeSide(x *exchange, i int, p *entity, ids []int64) error {
	side, err := offerSide(p, ids)
	if err != nil {
		return err
	}
	for _, it := range side.Items {
		if !e.canHandOff(it) {
			return ErrActionDenied
		}
	}
	if e.tradeRevision == math.MaxUint64 {
		return ErrPlayerBusy
	}
	e.tradeRevision++
	x.terms.Revision = e.tradeRevision
	x.terms.Sides[i] = side
	x.terms.Accepted = [2]bool{}
	x.deadline = e.elapsedTicks + 120*uint64(e.tickHz)
	if e.trades == nil {
		e.trades = make(map[EntityID]*exchange)
	}
	for _, s := range x.terms.Sides {
		e.trades[s.Player] = x
	}
	e.publishTrade(x, TradeUpdated)
	return nil
}

// ApplyTrade returns a nonzero Transfer only for the final approval.
// At that point the normal transfer holds replace the active offer.
func (e *Engine) ApplyTrade(r TradeRequest) (Transfer, error) {
	e.validateTrade(r.Actor)
	x := e.trades[r.Actor]
	if r.Action == CancelTrade {
		if x == nil {
			return Transfer{}, ErrActionDenied
		}
		e.cancelTrade(r.Actor)
		return Transfer{}, nil
	}
	p, err := e.itemParticipant(r.Actor)
	if err != nil {
		return Transfer{}, err
	}
	if r.Action == OpenTrade {
		e.validateTrade(r.Target)
		peer, err := e.itemParticipant(r.Target)
		if err != nil {
			return Transfer{}, err
		}
		if p == peer || x != nil || e.trades[r.Target] != nil || !e.contact(p.position, peer.position) {
			return Transfer{}, ErrActionDenied
		}
		x = new(exchange)
		x.terms.Sides[1].Player = peer.id
		return Transfer{}, e.replaceTradeSide(x, 0, p, r.Items)
	}
	if x == nil || x.terms.Revision != r.Revision {
		return Transfer{}, ErrActionDenied
	}
	i := 0
	if x.terms.Sides[1].Player == r.Actor {
		i = 1
	}
	if _, err = e.itemParticipant(x.terms.Sides[1-i].Player); err != nil {
		return Transfer{}, err
	}
	if r.Action == CounterTrade {
		return Transfer{}, e.replaceTradeSide(x, i, p, r.Items)
	}
	if r.Action != AcceptTrade || x.terms.Accepted[i] || len(x.terms.Sides[0].Items)+len(x.terms.Sides[1].Items) == 0 {
		return Transfer{}, ErrActionDenied
	}
	if !x.terms.Accepted[1-i] {
		x.terms.Accepted[i] = true
		x.deadline = e.elapsedTicks + 120*uint64(e.tickHz)
		e.publishTrade(x, TradeUpdated)
		return Transfer{}, nil
	}
	tr, err := e.holdTrade(x)
	if err != nil {
		return Transfer{}, err
	}
	x.terms.Accepted[i] = true
	e.unlinkTrade(x)
	return tr, nil
}

func (e *Engine) holdTrade(x *exchange) (Transfer, error) {
	var plan itemPlan
	if e.deathRuntime.NowSeconds != nil {
		plan.At = e.deathRuntime.NowSeconds()
	}
	// Remove both sides before inserting either. This permits exchanges
	// between two full inventories while retaining the final size limit.
	var parcels [2][]parcel
	for i, side := range x.terms.Sides {
		p, err := e.itemParticipant(side.Player)
		if err != nil {
			return Transfer{}, err
		}
		v := p.view()
		for _, it := range side.Items {
			tree, err := v.extractRoot(it.ID)
			if err != nil {
				return Transfer{}, err
			}
			parcels[i] = append(parcels[i], tree)
		}
		plan.Players = append(plan.Players, v)
	}
	for i, trees := range parcels {
		v := &plan.Players[1-i]
		for _, tree := range trees {
			if inventorySpace(*v) < 1+len(tree.contents) {
				return Transfer{}, ErrActionDenied
			}
			it := tree.item
			plan.move(TradeItem, it, directPlace(plan.Players[i].Entity.CharacterID, it), packPlace(v.Entity.CharacterID), it.Qty)
			v.addPack(tree)
		}
		if ValidateInventory(v.Durable.Items, v.Contents) != nil {
			return Transfer{}, ErrActionDenied
		}
	}
	tr, err := e.holdTransfer(plan)
	if err == nil {
		e.transfers[tr.ID].trade = x
	}
	return tr, err
}

func (r TradeRequest) apply(e *Engine) (Transfer, error) { return e.ApplyTrade(r) }
func (e *Engine) EnqueueTrade(ctx context.Context, r TradeRequest) (Transfer, error) {
	if len(r.Items) > TradeSideLimit {
		return Transfer{}, ErrActionDenied
	}
	r.Items = slices.Clone(r.Items)
	return submitOwner(ctx, e, r)
}
