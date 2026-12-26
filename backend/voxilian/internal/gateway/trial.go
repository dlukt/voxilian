package gateway

import (
	"context"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"strings"
)

type TrialVisitor interface {
	Trial(context.Context, sim.TrialVisit) (string, error)
}

func parseTrial(args string) (uint32, string, bool) {
	handle, name, found := strings.Cut(args, " ")
	n, ok := serviceNumber(handle, 32)
	return n, name, found && ok && sim.ValidTrialName(name)
}

func (h *PersonalHandler) visitTrainer(ctx context.Context, sid session.ID, args string) error {
	handle, name, ok := parseTrial(args)
	if !ok {
		return invalidIntent()
	}
	f := h.Fanout
	owner, err := f.presence.Snapshot(sid)
	if err != nil {
		return err
	}
	npc, ok := f.presence.ResolveHandle(sid, NetEntityID(handle))
	if !ok {
		return invalidHandle()
	}
	if h.Trials == nil {
		return retryAction()
	}
	text, err := h.Trials.Trial(ctx, sim.TrialVisit{Student: owner.EntityID, Teacher: npc, Name: name})
	if err != nil {
		return actionError(err)
	}
	reply := proto.Said{From: uint32(owner.OwnNetID), Channel: 0, Text: text}
	return f.privateFrame(sid, proto.OpcodeSaid, reply.Encode)
}
