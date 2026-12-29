package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

type PersonalSim interface {
	EnqueueSetGifts(context.Context, sim.EntityID, bool) error
	EnqueuePersonalAction(context.Context, sim.EntityID, sim.PersonalAction) (sim.PlayerStatus, error)
	EnqueueChat(context.Context, sim.ChatRequest) ([]sim.EntityID, error)
}

// ItemUser coordinates trusted use with persistence before reporting
// success. The last parameter limits 116 to food.
type ItemUser interface {
	MoveItem(context.Context, sim.ItemAction) error
	UseItem(context.Context, sim.EntityID, int64, bool) error
}

type NodeMelder interface {
	Meld(context.Context, sim.EntityID, sim.EntityID) error
}

// PersonalHandler belongs downstream of GameplayIngressHandler. The
// general intent rate gate has already charged exactly once.
type PersonalHandler struct {
	Trials TrialVisitor
	Nodes  NodeMelder
	Banker Banker
	Sim    PersonalSim
	Fanout *FanoutRuntime
	Items  ItemUser
	Group  func(characterID int64) uint64
	Muted  func(context.Context, int64) (bool, error)
	Next   MessageHandler
}

func invalidIntent() error {
	return &ClientError{Code: proto.ErrorCodeProtocol, Message: "invalid gameplay request"}
}
func invalidHandle() error {
	return &ClientError{Code: proto.ErrorCodeInvalidHandle, Message: "invalid handle"}
}
func retryAction() error {
	return &ClientError{Code: proto.ErrorCodeRetry, Message: "action unavailable, retry"}
}
func actionError(err error) error {
	var lesson *sim.LessonShortfall
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sim.ErrConfirmPotion):
		return &ClientError{Code: proto.ErrorCodeActionDenied, Message: "This permanently removes a school and may reduce maximum health. Use the same potion again to confirm."}
	case errors.Is(err, sim.ErrEntityNotFound), errors.Is(err, sim.ErrEntityNotPlayer):
		return invalidHandle()
	case errors.As(err, &lesson):
		kind := "skills"
		if lesson.Spell {
			kind = "spells in this school"
		}
		return &ClientError{Code: proto.ErrorCodeActionDenied, Message: fmt.Sprintf(
			"Your best three tier %d %s total %d of %d points required for this lesson.", lesson.Tier, kind, lesson.Have, lesson.Need)}
	case errors.Is(err, sim.ErrCombatCooldown):
		return &ClientError{Code: proto.ErrorCodeActionDenied, Message: "Wait one second between attacks."}
	case errors.Is(err, sim.ErrActionDenied), errors.Is(err, sim.ErrPlayerNotAlive):
		return &ClientError{Code: proto.ErrorCodeActionDenied, Message: "Action denied. Check your range and requirements."}
	case errors.Is(err, sim.ErrPersistenceUnavailable), errors.Is(err, sim.ErrCellHandoffRequired), errors.Is(err, sim.ErrPlayerBusy), errors.Is(err, sim.ErrSimIngressFull), errors.Is(err, sim.ErrEngineStopped), errors.Is(err, sim.ErrEngineNotRunning):
		return retryAction()
	default:
		return fmt.Errorf("gateway: gameplay: %w", err)
	}
}

func (h *PersonalHandler) Handle(ctx context.Context, sid session.ID, header proto.Header, d *proto.Decoder, send SendFunc) error {
	var action sim.PersonalAction
	switch header.Opcode {
	case proto.OpcodeRest:
		msg, err := proto.DecodeRest(d)
		if err != nil || msg.State > 1 {
			return invalidIntent()
		}
		action.Kind = sim.StopRest
		if msg.State == 1 {
			action.Kind = sim.StartRest
		}
	case proto.OpcodeSafetyToggle:
		if _, err := proto.DecodeSafetyToggle(d); err != nil {
			return invalidIntent()
		}
		action.Kind = sim.ToggleSafety
	case proto.OpcodeGet, proto.OpcodeDrop, proto.OpcodePut, proto.OpcodeGive:
		return h.moveItem(ctx, sid, header.Opcode, d)
	case proto.OpcodeEat:
		msg, err := proto.DecodeEat(d)
		if err != nil {
			return invalidIntent()
		}
		return h.use(ctx, sid, msg.Item, true)
	case proto.OpcodeUse:
		msg, err := proto.DecodeUse(d)
		if err != nil {
			return invalidIntent()
		}
		switch msg.Kind {
		case proto.UseKindManaNode:
			snap, err := h.Fanout.presence.Snapshot(sid)
			if err != nil {
				return err
			}
			node, ok := h.Fanout.presence.ResolveHandle(sid, NetEntityID(msg.ID))
			if !ok {
				return invalidHandle()
			}
			if h.Nodes == nil {
				return retryAction()
			}
			return actionError(h.Nodes.Meld(ctx, snap.EntityID, node))
		case proto.UseKindItem:
			return h.use(ctx, sid, msg.ID, false)
		case proto.UseKindSkill:
			if msg.ID == 0 {
				return invalidIntent()
			}
			action = sim.PersonalAction{Kind: sim.UseSkill, SkillID: uint16(msg.ID)}
		default:
			return invalidIntent()
		}
	case proto.OpcodeSay:
		msg, err := proto.DecodeSay(d)
		if err != nil || msg.Channel == sim.ChatGroup {
			return invalidIntent()
		}
		return h.chat(ctx, sid, msg.Channel, msg.Text)
	case proto.OpcodeSayGroup:
		msg, err := proto.DecodeSayGroup(d)
		if err != nil {
			return invalidIntent()
		}
		return h.chat(ctx, sid, sim.ChatGroup, msg.Text)
	default:
		if h.Next == nil {
			return nil
		}
		return h.Next.Handle(ctx, sid, header, d, send)
	}
	snap, err := h.Fanout.presence.Snapshot(sid)
	if err != nil {
		return err
	}
	status, err := h.Sim.EnqueuePersonalAction(ctx, snap.EntityID, action)
	if err != nil {
		return actionError(err)
	}
	return h.Fanout.SendStatus(snap.EntityID, status)
}

func (h *PersonalHandler) use(ctx context.Context, sid session.ID, handle uint32, foodOnly bool) error {
	p := h.Fanout.presence
	snap, err := p.Snapshot(sid)
	if err != nil {
		return err
	}
	item, ok := p.ResolveInventory(sid, NetEntityID(handle))
	if !ok {
		return invalidHandle()
	}
	if h.Items == nil {
		return retryAction()
	}
	return actionError(h.Items.UseItem(ctx, snap.EntityID, item, foodOnly))
}

func (h *PersonalHandler) chat(ctx context.Context, sid session.ID, channel uint8, text string) error {
	if channel == 0 {
		return h.service(ctx, sid, text)
	}
	if reservedService(text) {
		return invalidIntent()
	}
	req := sim.ChatRequest{Channel: channel, Text: text}
	if !req.Valid() {
		return invalidIntent()
	}
	f := h.Fanout
	sender, err := f.presence.Snapshot(sid)
	if err != nil {
		return err
	}
	if channel == sim.ChatSpeech && strings.Fields(text)[0] == "/gifts" {
		return h.gifts(ctx, sender, text)
	}
	if h.Muted == nil {
		return retryAction()
	}
	req.Muted, err = h.Muted(ctx, sender.CharacterID)
	if err != nil {
		return retryAction()
	}
	viewer := func(p PresenceSnapshot) sim.ChatViewer {
		v := sim.ChatViewer{Entity: p.EntityID}
		if channel == sim.ChatGroup && h.Group != nil {
			v.Group = h.Group(p.CharacterID)
		}
		return v
	}
	req.Speaker = viewer(sender)
	for _, recipient := range f.readySubset(f.presence.Viewers(sender.EntityID)) {
		if p, err := f.presence.Snapshot(recipient); err == nil {
			req.Viewers = append(req.Viewers, viewer(p))
		}
	}
	audience, err := h.Sim.EnqueueChat(ctx, req)
	if err != nil {
		return actionError(err)
	}
	for _, entity := range audience {
		// Resolve again after owner admission. A leave/takeover cannot
		// transfer this delivery to a new controller or a recycled handle.
		recipient, ok := f.presence.Controller(entity)
		if !ok || !f.isReady(recipient) {
			continue
		}
		handle, visible, err := f.presence.VisibleHandle(recipient, sender.EntityID)
		if err != nil || !visible {
			continue
		}
		msg := proto.Said{From: uint32(handle), Channel: channel, Text: text}
		_ = f.privateFrame(recipient, proto.OpcodeSaid, msg.Encode)
	}
	return nil
}
