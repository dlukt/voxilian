package gateway

import (
	"context"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

type Trader interface {
	Trade(context.Context, sim.TradeRequest) error
}

// TradeHandler sits downstream of the shared 103–120 admission gate.
type TradeHandler struct {
	Fanout *FanoutRuntime
	Trades Trader
	Next   MessageHandler
}

func (h *TradeHandler) Handle(ctx context.Context, sid session.ID, header proto.Header, d *proto.Decoder, send SendFunc) error {
	p := h.Fanout.presence
	var r sim.TradeRequest
	var items []uint32
	switch header.Opcode {
	case proto.OpcodeOffer:
		msg, err := proto.DecodeOffer(d)
		if err != nil {
			return invalidIntent()
		}
		target, ok := p.ResolveHandle(sid, NetEntityID(msg.Target))
		if !ok {
			return invalidHandle()
		}
		r.Action, r.Target, items = sim.OpenTrade, target, msg.Items
	case proto.OpcodeCounter:
		msg, err := proto.DecodeCounter(d)
		if err != nil {
			return invalidIntent()
		}
		r.Action, items = sim.CounterTrade, msg.Items
	case proto.OpcodeAccept:
		if _, err := proto.DecodeAccept(d); err != nil {
			return invalidIntent()
		}
		r.Action = sim.AcceptTrade
	case proto.OpcodeCancel:
		if _, err := proto.DecodeCancel(d); err != nil {
			return invalidIntent()
		}
		r.Action = sim.CancelTrade
	default:
		if h.Next == nil {
			return nil
		}
		return h.Next.Handle(ctx, sid, header, d, send)
	}
	actor, err := p.Snapshot(sid)
	if err != nil {
		return err
	}
	r.Actor = actor.EntityID
	if r.Action == sim.OpenTrade {
		peer, ok := p.Controller(r.Target)
		if !ok || !h.Fanout.isReady(peer) {
			return invalidHandle()
		}
		if _, visible, err := p.VisibleHandle(peer, r.Actor); err != nil || !visible {
			return invalidHandle()
		}
	}
	if r.Action == sim.AcceptTrade || r.Action == sim.CounterTrade {
		r.Revision = h.Fanout.tradeRevision(sid)
		if r.Revision == 0 {
			return actionError(sim.ErrActionDenied)
		}
	}
	if len(items) > sim.TradeSideLimit {
		return invalidIntent()
	}
	for _, handle := range items {
		id, ok := p.ResolveInventory(sid, NetEntityID(handle))
		if !ok {
			return invalidHandle()
		}
		r.Items = append(r.Items, id)
	}
	return actionError(h.Trades.Trade(ctx, r))
}
