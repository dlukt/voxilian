package gateway

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

type Banker interface {
	Vault(context.Context, sim.ServiceRequest, sim.VaultClaim) (sim.VaultView, error)
	Bank(context.Context, sim.ServiceRequest) (int64, error)
}

type serviceCommand struct {
	item uint32
	kind sim.ServiceKind
	npc  uint32
	qty  uint16
}

func serviceNumber(text string, bits int) (uint32, bool) {
	if len(text) == 0 || text[0] < '1' || text[0] > '9' {
		return 0, false
	}
	n, err := strconv.ParseUint(text, 10, bits)
	return uint32(n), err == nil
}

func parseService(text string) (serviceCommand, bool) {
	var c serviceCommand
	if len(text) > 512 {
		return c, false
	}
	parts := strings.Split(text, " ")
	if len(parts) < 3 || len(parts) > 4 {
		return c, false
	}
	npc, ok := serviceNumber(parts[1], 32)
	if !ok {
		return c, false
	}
	c.npc = npc
	switch parts[0] {
	case "/vault":
		switch parts[2] {
		case "list":
			c.kind = sim.VaultList
			return c, len(parts) == 3
		case "store":
			c.kind = sim.VaultStore
		case "retrieve":
			c.kind = sim.VaultRetrieve
		default:
			return c, false
		}
		if len(parts) != 4 {
			return c, false
		}
		c.item, ok = serviceNumber(parts[3], 32)
		return c, ok
	case "/bank":
		switch parts[2] {
		case "balance":
			c.kind = sim.BankBalance
			return c, len(parts) == 3
		case "withdraw":
			c.kind = sim.BankWithdraw
		case "deposit":
			c.kind = sim.BankDeposit
		default:
			return c, false
		}
		if len(parts) != 4 {
			return c, false
		}
		qty, ok := serviceNumber(parts[3], 16)
		c.qty = uint16(qty)
		return c, ok
	}
	return c, false
}

// Fail closed for a service command accidentally sent to a public
// channel. Malformed commands must never enter chat or its fanout.
func reservedService(text string) bool {
	prefix := strings.ToLower(strings.TrimSpace(text))
	return strings.HasPrefix(prefix, "/trial") || strings.HasPrefix(prefix, "/apply") || strings.HasPrefix(prefix, "/inspect") || strings.HasPrefix(prefix, "/bank") || strings.HasPrefix(prefix, "/vault")
}

func (h *PersonalHandler) service(ctx context.Context, sid session.ID, text string) error {
	if args, ok := strings.CutPrefix(text, "/trial "); ok {
		return h.visitTrainer(ctx, sid, args)
	}
	if args, ok := strings.CutPrefix(text, "/apply "); ok {
		return h.applyWand(ctx, sid, args)
	}
	if handle, ok := strings.CutPrefix(text, "/inspect "); ok {
		return h.inspect(ctx, sid, handle)
	}
	c, ok := parseService(text)
	if !ok {
		return invalidIntent()
	}
	f := h.Fanout
	sender, err := f.presence.Snapshot(sid)
	if err != nil {
		return err
	}
	npc, ok := f.presence.ResolveHandle(sid, NetEntityID(c.npc))
	if !ok {
		return invalidHandle()
	}
	if h.Banker == nil {
		return retryAction()
	}
	r := sim.ServiceRequest{Actor: sender.EntityID, NPC: npc, Kind: c.kind, Qty: c.qty}
	if c.kind == sim.VaultList || c.kind == sim.VaultStore || c.kind == sim.VaultRetrieve {
		return h.vault(ctx, sender, r, NetEntityID(c.item))
	}
	balance, err := h.Banker.Bank(ctx, r)
	if err != nil {
		return actionError(err)
	}
	reply := proto.Said{From: uint32(sender.OwnNetID), Channel: 0, Text: fmt.Sprintf("Balance %d", balance)}
	return f.privateFrame(sid, proto.OpcodeSaid, reply.Encode)
}

type wandUser interface {
	UseWand(context.Context, sim.WandAction) error
}

func wandHandles(args string) (uint32, uint32, bool) {
	left, right, ok := strings.Cut(args, " ")
	item, first := serviceNumber(left, 32)
	target, second := serviceNumber(right, 32)
	return item, target, ok && first && second
}

func (h *PersonalHandler) applyWand(ctx context.Context, sid session.ID, args string) error {
	source, target, ok := wandHandles(args)
	if !ok {
		return invalidIntent()
	}
	p := h.Fanout.presence
	holder, err := p.Snapshot(sid)
	if err != nil {
		return err
	}
	item, ok := p.ResolveInventory(sid, NetEntityID(source))
	if !ok {
		return invalidHandle()
	}
	r := sim.WandAction{Actor: holder.EntityID, Item: item}
	if r.Target, ok = p.ResolveHandle(sid, NetEntityID(target)); !ok {
		if r.Gear, ok = p.ResolveInventory(sid, NetEntityID(target)); !ok {
			return invalidHandle()
		}
	}
	user, ok := h.Items.(wandUser)
	if !ok {
		return retryAction()
	}
	return actionError(user.UseWand(ctx, r))
}

type equipmentInspector interface {
	EnqueueInspect(context.Context, sim.EntityID, int64) (string, error)
}

func (h *PersonalHandler) inspect(ctx context.Context, sid session.ID, handle string) error {
	n, ok := serviceNumber(handle, 32)
	if !ok {
		return invalidIntent()
	}
	f := h.Fanout
	owner, err := f.presence.Snapshot(sid)
	if err != nil {
		return err
	}
	item, ok := f.presence.ResolveInventory(sid, NetEntityID(n))
	if !ok {
		return invalidHandle()
	}
	inspector, ok := h.Sim.(equipmentInspector)
	if !ok {
		return retryAction()
	}
	desc, err := inspector.EnqueueInspect(ctx, owner.EntityID, item)
	if err != nil {
		return actionError(err)
	}
	reply := proto.Said{From: uint32(owner.OwnNetID), Channel: 0, Text: desc}
	return f.privateFrame(sid, proto.OpcodeSaid, reply.Encode)
}
