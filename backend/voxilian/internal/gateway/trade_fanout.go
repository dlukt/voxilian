package gateway

import (
	"errors"
	"slices"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

type markedProducer interface {
	tryMarkedCritical(session.ID, uint16, uint16, func(*proto.Encoder) error, *flowMark) error
}

// Preview handles share the session's never-reused allocator. Nothing
// inserts them into either the world or private inventory reverse map.
type tradePreview struct {
	revision uint64
	mark     flowMark
	ids      map[int64]NetEntityID
	handles  []NetEntityID
}
type tradeFrames struct {
	retire  []NetEntityID
	preview proto.InventoryDelta
	update  proto.OfferUpdate
	mark    *flowMark
}

func (f *FanoutRuntime) tradeRevision(sid session.ID) uint64 {
	r := f.presence
	r.mu.RLock()
	p := r.bySess[sid]
	var preview *tradePreview
	if p != nil {
		preview = p.trade
	}
	r.mu.RUnlock()
	if preview != nil {
		flow, err := f.sessions.FlowState(sid)
		if err == nil && flow.Active && preview.mark.covered(flow.LastAck) {
			return preview.revision
		}
	}
	return 0
}

func (p *presence) previewSide(side sim.TradeSide) (proto.InventoryDelta, error) {
	var delta proto.InventoryDelta
	tree := make(map[int64][]sim.PlayerInventoryItemState)
	for _, c := range side.Contents {
		tree[c.ParentID] = append(tree[c.ParentID], c.Item)
	}
	var add func(sim.PlayerInventoryItemState, uint32) error
	add = func(it sim.PlayerInventoryItemState, parent uint32) error {
		if p.trade.ids[it.ID] != 0 || len(delta.Items) >= sim.TradeSideLimit {
			return sim.ErrActionDenied
		}
		h, err := p.allocate()
		if err != nil {
			return err
		}
		p.trade.ids[it.ID] = h
		p.trade.handles = append(p.trade.handles, h)
		delta.Items = append(delta.Items, proto.InventoryEntry{Item: uint32(h), Proto: uint16(it.ProtoID), Qty: uint16(it.Qty), Hits: it.Hits,
			Location: proto.InventoryLocationPreview, Container: parent, Slot: it.Slot})
		for _, c := range tree[it.ID] {
			if err := add(c, uint32(h)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := sim.ValidateInventory(side.Items, side.Contents); err != nil {
		return delta, err
	}
	for _, it := range side.Items {
		if err := add(it, 0); err != nil {
			return delta, err
		}
	}
	return delta, nil
}

func (r *PresenceRegistry) projectTrade(sid session.ID, ev sim.TradeEvent, i int) (tradeFrames, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out tradeFrames
	self, peer := ev.Sides[i], ev.Sides[1-i]
	p := r.bySess[sid]
	if p == nil || p.entityID != self.Player {
		return out, ErrPresenceNotFound
	}
	if old := p.trade; old != nil && (old.revision != ev.Revision || ev.Stage != sim.TradeUpdated) {
		out.retire = slices.Clone(old.handles)
		// Remove descendants before their parent.
		slices.Reverse(out.retire)
		p.trade = nil
	}
	if ev.Stage != sim.TradeUpdated {
		return out, nil
	}
	with := p.forward[peer.Player]
	if with == 0 || ev.Revision == 0 {
		return out, ErrPresenceNotFound
	}
	if p.trade == nil {
		p.trade = &tradePreview{revision: ev.Revision, ids: make(map[int64]NetEntityID)}
		delta, err := p.previewSide(peer)
		if err != nil {
			return out, err
		}
		out.preview = delta
		out.mark = &p.trade.mark
	}
	out.update.With = uint32(with)
	if ev.Accepted[i] {
		out.update.State |= 1
	}
	if ev.Accepted[1-i] {
		out.update.State |= 2
	}
	for n, side := range []sim.TradeSide{self, peer} {
		for _, it := range side.Items {
			h := p.inventory[it.ID]
			if n == 1 {
				h = p.trade.ids[it.ID]
			}
			if h == 0 {
				return out, errors.New("gateway: unannounced offer handle")
			}
			out.update.Items = append(out.update.Items, proto.OfferItem{Item: uint32(h), Qty: uint16(it.Qty)})
		}
	}
	return out, nil
}

func (f *FanoutRuntime) sendTrade(sid session.ID, ev sim.TradeEvent, i int) error {
	frames, err := f.presence.projectTrade(sid, ev, i)
	if err != nil {
		return err
	}
	for _, id := range frames.retire {
		if err = f.privateFrame(sid, proto.OpcodeEntityRemove, proto.EntityRemove{Entity: uint32(id)}.Encode); err != nil {
			return err
		}
	}
	if ev.Stage != sim.TradeUpdated {
		var result proto.TradeResult
		if ev.Stage == sim.TradeCompleted {
			result.OK = 1
		}
		return f.privateFrame(sid, proto.OpcodeTradeResult, result.Encode)
	}
	if len(frames.preview.Items) > 0 {
		if err = f.privateFrame(sid, proto.OpcodeInventoryDelta, frames.preview.Encode); err != nil {
			return err
		}
	}
	if frames.mark == nil {
		return f.privateFrame(sid, proto.OpcodeOfferUpdate, frames.update.Encode)
	}
	producer, err := f.producerFor(sid)
	if err != nil {
		return err
	}
	writer, ok := producer.(markedProducer)
	if !ok {
		return ErrFanoutNoProducer
	}
	return writer.tryMarkedCritical(sid, proto.OpcodeOfferUpdate, proto.MessageVersion1, func(e *proto.Encoder) error { frames.update.Encode(e); return nil }, frames.mark)
}

// OnTrade runs on the owner. Enqueue only to controllers with an active
// epoch. No socket wait or registry lock spans queue admission.
func (f *FanoutRuntime) OnTrade(ev sim.TradeEvent) {
	for i, s := range ev.Sides {
		sid, ok := f.presence.Controller(s.Player)
		if !ok || !f.isReady(sid) {
			continue
		}
		if err := f.sendTrade(sid, ev, i); err != nil {
			f.failRecipient(sid, "trade", err)
		}
	}
}
