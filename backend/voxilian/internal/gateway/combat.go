package gateway

import (
	"context"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

type AttackIngress interface {
	EnqueuePlayerAttack(context.Context, sim.EntityID, sim.EntityID) (sim.AttackResult, error)
}
type SpellCaster interface {
	Cast(context.Context, sim.EntityID, sim.EntityID, uint16) error
}

// EquipmentCaster accepts only a resolved private inventory identity.
type EquipmentCaster interface {
	CastItem(context.Context, sim.EntityID, int64, uint16) error
}

// CombatHandler resolves handles only in the authenticated controller's
// current world presence. Range, cooldowns and legality belong to the owner.
type CombatHandler struct {
	Presence *PresenceRegistry
	Attacks  AttackIngress
	Casts    SpellCaster
	Next     MessageHandler
}

func (h *CombatHandler) Handle(ctx context.Context, sid session.ID, header proto.Header, d *proto.Decoder, send SendFunc) error {
	var handle uint32
	var spell uint16
	switch header.Opcode {
	case proto.OpcodeAttack:
		m, err := proto.DecodeAttack(d)
		if err != nil {
			return invalidIntent()
		}
		handle = m.Target
	case proto.OpcodeCast:
		m, err := proto.DecodeCast(d)
		if err != nil || m.Spell == 0 {
			return invalidIntent()
		}
		handle, spell = m.Target, m.Spell
	default:
		if h.Next == nil {
			return nil
		}
		return h.Next.Handle(ctx, sid, header, d, send)
	}
	source, err := h.Presence.Snapshot(sid)
	if err != nil {
		return err
	}
	var target sim.EntityID
	if handle != 0 || spell == 0 {
		var ok bool
		target, ok = h.Presence.ResolveHandle(sid, NetEntityID(handle))
		if !ok {
			if spell != 0 {
				if id, owned := h.Presence.ResolveInventory(sid, NetEntityID(handle)); owned {
					casts, available := h.Casts.(EquipmentCaster)
					if !available {
						return retryAction()
					}
					return actionError(casts.CastItem(ctx, source.EntityID, id, spell))
				}
			}
			return invalidHandle()
		}
	}
	if spell != 0 {
		return actionError(h.Casts.Cast(ctx, source.EntityID, target, spell))
	}
	_, err = h.Attacks.EnqueuePlayerAttack(ctx, source.EntityID, target)
	return actionError(err)
}
