package gateway

import (
	"context"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

type Purchaser interface {
	Buy(context.Context, sim.EntityID, sim.EntityID, uint16, uint16) error
}

// ShopHandler is downstream of the shared gameplay rate gate. A
// listing is scoped by the live vendor, never by a client-supplied price.
type ShopHandler struct {
	Presence *PresenceRegistry
	Shop     Purchaser
	Next     MessageHandler
}

func (h *ShopHandler) Handle(ctx context.Context, sid session.ID, header proto.Header, d *proto.Decoder, send SendFunc) error {
	if header.Opcode != proto.OpcodeBuy {
		if h.Next == nil {
			return nil
		}
		return h.Next.Handle(ctx, sid, header, d, send)
	}
	m, err := proto.DecodeBuy(d)
	if err != nil || m.Qty == 0 || m.Listing == 0 {
		return invalidIntent()
	}
	buyer, err := h.Presence.Snapshot(sid)
	if err != nil {
		return err
	}
	npc, ok := h.Presence.ResolveHandle(sid, NetEntityID(m.Vendor))
	if !ok {
		return invalidHandle()
	}
	return actionError(h.Shop.Buy(ctx, buyer.EntityID, npc, m.Listing, m.Qty))
}
