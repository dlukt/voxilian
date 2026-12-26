package gateway

import (
	"context"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

// Decode the two handle spaces separately. The owner checks that
// resolved items still occupy the expected location before moving them.
func (h *PersonalHandler) moveItem(ctx context.Context, sid session.ID, opcode uint16, d *proto.Decoder) error {
	p := h.Fanout.presence
	snap, err := p.Snapshot(sid)
	if err != nil {
		return err
	}
	action := sim.ItemAction{Actor: snap.EntityID}
	var item, parent uint32
	switch opcode {
	case proto.OpcodeGet:
		msg, err := proto.DecodeGet(d)
		if err != nil {
			return invalidIntent()
		}
		if msg.Entity == msg.Item {
			ground, ok := p.ResolveHandle(sid, NetEntityID(msg.Entity))
			if !ok {
				return invalidHandle()
			}
			action.Kind, action.Ground = sim.PickupItem, ground
		} else {
			action.Kind, item, parent = sim.UnpackItem, msg.Item, msg.Entity
		}
	case proto.OpcodeDrop:
		msg, err := proto.DecodeDrop(d)
		if err != nil {
			return invalidIntent()
		}
		action.Kind, item = sim.DropItem, msg.Item
	case proto.OpcodePut:
		msg, err := proto.DecodePut(d)
		if err != nil {
			return invalidIntent()
		}
		action.Kind, item, parent = sim.PutItem, msg.Item, msg.Container
	case proto.OpcodeGive:
		msg, err := proto.DecodeGive(d)
		if err != nil {
			return invalidIntent()
		}
		target, ok := p.ResolveHandle(sid, NetEntityID(msg.Target))
		if !ok {
			return invalidHandle()
		}
		action.Kind, action.Target, action.Qty, item = sim.GiveItem, target, msg.Qty, msg.Item
	default:
		return invalidIntent()
	}
	if action.Kind != sim.PickupItem {
		id, ok := p.ResolveInventory(sid, NetEntityID(item))
		if !ok {
			return invalidHandle()
		}
		action.Item = id
	}
	if action.Kind == sim.PutItem || action.Kind == sim.UnpackItem {
		id, ok := p.ResolveInventory(sid, NetEntityID(parent))
		if !ok {
			return invalidHandle()
		}
		action.Container = id
	}
	if h.Items == nil {
		return retryAction()
	}
	return actionError(h.Items.MoveItem(ctx, action))
}

func (h *PersonalHandler) gifts(ctx context.Context, sender PresenceSnapshot, text string) error {
	reply := "Gifts disabled."
	switch text {
	case "/gifts on":
		reply = "Gifts enabled."
	case "/gifts off":
	default:
		return invalidIntent()
	}
	if err := h.Sim.EnqueueSetGifts(ctx, sender.EntityID, text == "/gifts on"); err != nil {
		return actionError(err)
	}
	return h.Fanout.privateReply(sender, reply)
}

func (f *FanoutRuntime) privateReply(sender PresenceSnapshot, text string) error {
	msg := proto.Said{From: uint32(sender.OwnNetID), Channel: sim.ChatSpeech, Text: text}
	return f.privateFrame(sender.SessionID, proto.OpcodeSaid, msg.Encode)
}
