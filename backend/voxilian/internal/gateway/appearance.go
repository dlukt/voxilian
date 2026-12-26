package gateway

import (
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

// Queue appearance changes alongside movement and bootstrap so a stat
// never races ahead of its create. The owner coalesces rejected updates.
func (f *PlayerFanout) OnAppearance(id sim.EntityID, state sim.Appearance) bool {
	if _, ok := f.Index.Entity(id); !ok || !f.adm.TryRLock() {
		return false
	}
	defer f.adm.RUnlock()
	if f.admClosed {
		return false
	}
	select {
	case f.events <- fanoutEvent{kind: fanoutAppearance, entity: id, appearance: state}:
		return true
	default:
		return false
	}
}

func (i *PresentationIndex) changeAppearance(id sim.EntityID, state sim.Appearance) (EntityPresentation, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	prev, ok := i.entities[id]
	if !ok || prev.Appearance == state {
		return prev, false
	}
	next := prev
	next.Appearance = state
	i.entities[id] = next
	return prev, true
}

func (r *FanoutRuntime) handleAppearance(id sim.EntityID, after sim.Appearance) {
	r.membership.Lock()
	defer r.membership.Unlock()
	index, ok := r.source.(*PresentationIndex)
	if !ok {
		return
	}
	subject, changed := index.changeAppearance(id, after)
	if !changed {
		return
	}
	before := subject.Appearance
	for _, sid := range r.readySubset(r.presence.Viewers(id)) {
		snap, err := r.presence.Snapshot(sid)
		if err != nil {
			continue
		}
		viewer, ok := r.source.Entity(snap.EntityID)
		if !ok {
			continue
		}
		prior := viewer.Appearance
		if id == snap.EntityID {
			prior = before
		}
		r.changeVisual(sid, id, prior.Project(before, subject.Kind), viewer.Appearance.Project(after, subject.Kind))
	}
	if before.Senses == after.Senses && before.Karma == after.Karma {
		return
	}
	// The changed entity can also be the observer. Update all other
	// subjects it can see, even if none of them moved this tick.
	sid, ok := r.presence.Controller(id)
	if !ok || !r.isReady(sid) {
		return
	}
	others, err := r.presence.VisibleEntities(sid)
	if err != nil {
		return
	}
	for _, other := range others {
		if other == id {
			continue
		}
		p, ok := r.source.Entity(other)
		if !ok {
			continue
		}
		r.changeVisual(sid, other, before.Project(p.Appearance, p.Kind), after.Project(p.Appearance, p.Kind))
	}
}

func (r *FanoutRuntime) changeVisual(sid session.ID, id sim.EntityID, before, after sim.VisualState) {
	if before == after {
		return
	}
	h, ok, err := r.presence.VisibleHandle(sid, id)
	if err == nil && ok {
		_ = r.sendVisual(sid, h, before, after)
	}
}

func (r *FanoutRuntime) sendVisual(sid session.ID, h NetEntityID, before, after sim.VisualState) error {
	for i, field := range [...]struct{ prev, next, max int32 }{
		{int32(before.Flags), int32(after.Flags), 255},
		{int32(before.Proto), int32(after.Proto), 65535},
		{int32(before.Kind), int32(after.Kind), 255},
	} {
		if field.prev == field.next {
			continue
		}
		msg := proto.Stat{Entity: uint32(h), Stat: proto.StatEntry{StatID: uint8(14 + i), Value: field.next, Max: field.max, CurMax: field.max}}
		if err := r.privateFrame(sid, proto.OpcodeStat, msg.Encode); err != nil {
			return err
		}
	}
	return nil
}

func (r *FanoutRuntime) afterCreate(sid session.ID, subject EntityPresentation, h NetEntityID) error {
	if subject.Appearance != (sim.Appearance{}) {
		snap, err := r.presence.Snapshot(sid)
		if err != nil {
			return err
		}
		if viewer, ok := r.source.Entity(snap.EntityID); ok {
			v := viewer.Appearance.Project(subject.Appearance, subject.Kind)
			if err = r.sendVisual(sid, h, sim.VisualState{}, v); err != nil {
				return err
			}
		}
	}
	return r.emitShop(sid, subject, h)
}
