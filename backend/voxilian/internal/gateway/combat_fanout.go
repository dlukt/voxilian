package gateway

import (
	"slices"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Never reinsert a detached presentation from a late completion.
func (i *PresentationIndex) relocate(s sim.EntitySnapshot, tick uint32) {
	cell, err := world.CellForPosition(s.Position)
	if err != nil {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	p, ok := i.entities[s.ID]
	if !ok {
		return
	}
	p.Position, p.Yaw, p.Speed, p.Tick = s.Position, s.Yaw, s.Speed, tick
	i.putLocked(p, cell)
	i.lifecycle++
}

func (f *PlayerFanout) OnWorldEvent(ev sim.WorldEvent) {
	f.membership.Lock()
	defer f.membership.Unlock()
	if ev.Removed {
		f.Index.Remove(ev.Entity)
		for _, sid := range f.readySubset(f.presence.Viewers(ev.Entity)) {
			f.removeViewerDestroy(sid, ev.Entity)
		}
		f.clearRelocationTick(ev.Entity)
		return
	}
	p := EntityPresentation{Appearance: ev.Appearance, EntityID: ev.Entity, Tick: ev.Tick, Position: ev.Position, Kind: ev.Kind, Proto: ev.Proto}
	cell, err := world.CellForPosition(p.Position)
	if err != nil || f.Index.Put(p) != nil {
		return
	}
	for _, sid := range f.readySubset(f.presence.Subscribers(cell)) {
		f.addViewerCreate(sid, ev.Entity, nil)
	}
}

func (r *FanoutRuntime) OnCombatEvent(ev sim.CombatEvent) {
	r.membership.Lock()
	defer r.membership.Unlock()
	pos, err := WirePosition(ev.Position)
	if err != nil {
		return
	}
	for _, sid := range r.readySubset(r.presence.Viewers(ev.Target)) {
		h, visible, err := r.presence.VisibleHandle(sid, ev.Target)
		if err != nil || !visible {
			continue
		}
		msg := proto.Effect{ID: uint16(ev.Effect), Target: uint32(h), Pos: pos}
		if err := r.tryCritical(sid, proto.OpcodeEffect, func(e *proto.Encoder) error { msg.Encode(e); return nil }); err != nil {
			r.failRecipient(sid, "combat effect", err)
		}
	}
}

func (r *PresenceRegistry) removedInventory(owner sim.EntityID, current []sim.PlayerInventoryItemState) []int64 {
	keep := make(map[int64]bool, len(current))
	for _, i := range current {
		keep[i.ID] = true
	}
	var missing []int64
	r.mu.RLock()
	if p := r.byEntity[owner]; p != nil {
		for id := range p.inventory {
			if !keep[id] {
				missing = append(missing, id)
			}
		}
	}
	r.mu.RUnlock()
	slices.Sort(missing)
	return missing
}

// OnPlayerRefresh reconciles the complete committed private image.
// Retire old handles even when the new inventory is empty.
func (f *PlayerFanout) OnPlayerRefresh(view sim.PlayerView) {
	id := view.Entity.ID
	sid, ok := f.presence.Controller(id)
	if !ok || !f.isReady(sid) {
		return
	}
	if err := f.syncInventory(view); err != nil {
		f.failRecipient(sid, "inventory refresh", err)
		return
	}
	if err := f.SendStatus(id, view.Status); err != nil {
		f.failRecipient(sid, "status refresh", err)
		return
	}
	if err := f.restorePractice(view); err != nil {
		f.failRecipient(sid, "practice refresh", err)
	}
}
