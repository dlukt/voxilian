package gateway

import (
	"context"
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

type castLog struct {
	actor, target sim.EntityID
	item          int64
	spell         uint16
	calls         int
}

func (l *castLog) Cast(_ context.Context, a, b sim.EntityID, spell uint16) error {
	l.actor, l.target, l.spell, l.item = a, b, spell, 0
	l.calls++
	return nil
}
func (l *castLog) CastItem(_ context.Context, a sim.EntityID, it int64, spell uint16) error {
	l.actor, l.target, l.spell, l.item = a, 0, spell, it
	l.calls++
	return nil
}

func TestEquipmentCastHandleNamespace(t *testing.T) {
	f := newFanoutFixture(t, 20)
	a, b := f.addSession(DefaultOutboundPolicy()), f.addSession(DefaultOutboundPolicy())
	f.activate(a, 11, 101, world.CellCoord{})
	f.activate(b, 12, 102, world.CellCoord{})
	const itemID int64 = 1<<41 + 73
	_, handle, err := f.presence.inventoryHandle(101, itemID, false)
	if err != nil {
		t.Fatal(err)
	}
	target, _, err := f.presence.EnsureVisible(a, 102)
	if err != nil || target == handle {
		t.Fatal(target, handle, err)
	}
	var log castLog
	h := CombatHandler{Presence: f.presence, Casts: &log}
	cast := func(sid session.ID, target NetEntityID) error {
		enc := proto.NewEncoder()
		proto.Cast{Spell: 13, Target: uint32(target)}.Encode(enc)
		p, err := enc.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return h.Handle(t.Context(), sid, proto.Header{Opcode: 104}, proto.NewDecoder(p), nil)
	}
	if err = cast(b, handle); err == nil || log.calls != 0 {
		t.Fatal(log, err)
	}
	if err = cast(a, handle); err != nil || log.actor != 101 || log.target != 0 || log.item != itemID || log.spell != 13 {
		t.Fatal(log, err)
	}
	if err = cast(a, target); err != nil || log.target != 102 || log.item != 0 {
		t.Fatal(log, err)
	}
	if _, _, err = f.presence.inventoryHandle(101, itemID, true); err != nil {
		t.Fatal(err)
	}
	if err = cast(a, handle); err == nil || log.calls != 2 {
		t.Fatal(log, err)
	}
	_, fresh, err := f.presence.inventoryHandle(101, itemID, false)
	if err != nil || handle == fresh {
		t.Fatal(handle, fresh, err)
	}
	if _, err = f.presence.Deactivate(a); err != nil {
		t.Fatal(err)
	}
	f.activate(a, 11, 103, world.CellCoord{})
	if err = cast(a, fresh); err == nil || log.calls != 2 {
		t.Fatal(log, err)
	}
}
