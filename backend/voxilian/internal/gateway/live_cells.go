package gateway

import (
	"errors"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Private reservations consume the epoch's allocator, including on
// partial failure. Concurrent inventory allocations share it. No new
// forward, reverse or viewer entries until every 203 is admitted.
type cellIntroduction struct {
	epoch   *presence
	handles map[sim.EntityID]NetEntityID
	fresh   []EntityPresentation
}

func (r *PresenceRegistry) reserveCells(snap PresenceSnapshot, rows []EntityPresentation) (cellIntroduction, error) {
	c := cellIntroduction{handles: make(map[sim.EntityID]NetEntityID, len(rows))}
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.bySess[snap.SessionID]
	if p == nil || p.entityID != snap.EntityID || p.center != snap.CenterCell {
		return cellIntroduction{}, ErrPresenceNotFound
	}
	c.epoch = p
	for _, row := range rows {
		h, ok := p.forward[row.EntityID]
		if !ok {
			var err error
			h, err = p.allocate()
			if err != nil {
				return cellIntroduction{}, err
			}
			c.fresh = append(c.fresh, row)
		}
		c.handles[row.EntityID] = h
	}
	return c, nil
}

func (r *PresenceRegistry) publishReserved(snap PresenceSnapshot, c cellIntroduction) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.bySess[snap.SessionID]
	if p == nil || p != c.epoch || p.center != snap.CenterCell {
		return ErrPresenceNotFound
	}
	missing := 0
	for id, h := range c.handles {
		if old, ok := p.forward[id]; !ok {
			missing++
		} else if old != h {
			return errors.New("gateway: conflicting cell introduction")
		}
	}
	if missing != len(c.fresh) {
		return errors.New("gateway: retired handle in cell introduction")
	}
	for _, row := range c.fresh {
		h := c.handles[row.EntityID]
		p.forward[row.EntityID] = h
		p.reverse[h] = row.EntityID
		r.addViewer(row.EntityID, snap.SessionID)
	}
	return nil
}

// publishCells uses one consistent capture of the new coverage for all
// introductions and departures. The owner's center and dynamics come
// from this exact movement. The index may be ahead by several ticks.
func (r *FanoutRuntime) publishCells(sid session.ID, entered []world.CellCoord, u sim.MovementUpdate) error {
	index, ok := r.source.(*PresentationIndex)
	if !ok {
		return ErrPresentationMissing
	}
	snap, err := r.presence.Snapshot(sid)
	if err != nil {
		return err
	}
	owner, ok := index.Entity(snap.EntityID)
	if !ok || owner.EntityID != u.EntityID {
		return ErrPresentationMissing
	}
	owner.Position, owner.Yaw, owner.Speed, owner.Tick = u.Position, u.Yaw, u.Speed, u.Tick
	rows, err := index.capture(snap.Cells)
	if err != nil {
		return err
	}
	in := make(map[world.CellCoord]bool, len(entered))
	for _, cell := range entered {
		in[cell] = true
	}
	desired := map[sim.EntityID]bool{owner.EntityID: true}
	var introductions, retained []EntityPresentation
	for _, p := range rows {
		if p.EntityID == owner.EntityID {
			continue
		}
		desired[p.EntityID] = true
		c, err := world.CellForPosition(p.Position)
		if err != nil {
			return err
		}
		if in[c] {
			introductions = append(introductions, p)
		} else {
			retained = append(retained, p)
		}
	}
	if in[snap.CenterCell] {
		introductions = append(introductions, owner)
	}
	if err := r.introduceCells(snap, entered, introductions); err != nil {
		return err
	}
	return r.finishCoverage(snap, retained, desired)
}

func (r *FanoutRuntime) introduceCells(snap PresenceSnapshot, entered []world.CellCoord, introductions []EntityPresentation) error {
	sid := snap.SessionID
	sortSubjects(introductions)
	c, err := r.presence.reserveCells(snap, introductions)
	if err != nil {
		return err
	}
	frames, err := cellFrames(entered, introductions, c.handles)
	if err != nil {
		return err
	}
	producer, err := r.producerFor(sid)
	if err != nil {
		return err
	}
	// The presentation index can already be ahead of an observer's
	// deferred stop. A self snapshot carries no input acknowledgement.
	r.meta.Lock()
	for _, p := range introductions {
		if p.EntityID != snap.EntityID {
			delete(r.stops, fanoutThrottleKey{sid: sid, entity: p.EntityID})
		}
	}
	r.meta.Unlock()
	for _, f := range frames {
		// A queued older position must never follow the fresh snapshot.
		for _, row := range f.Entities {
			producer.CancelState(StateKey{Kind: proto.OpcodeEntityMove, ID: uint64(row.Entity)})
		}
		if err := producer.TryCritical(sid, proto.OpcodeCellSnapshot, proto.MessageVersion1, func(e *proto.Encoder) error { f.Encode(e); return nil }); err != nil {
			return err
		}
	}
	if err = r.presence.publishReserved(snap, c); err != nil {
		return err
	}
	for _, p := range c.fresh {
		if err := r.afterCreate(sid, p, c.handles[p.EntityID]); err != nil {
			return err
		}
	}
	return nil
}

func (r *FanoutRuntime) finishCoverage(snap PresenceSnapshot, retained []EntityPresentation, desired map[sim.EntityID]bool) error {
	sid := snap.SessionID
	sortSubjects(retained)
	for _, p := range retained {
		_, created, err := r.presence.EnsureVisible(sid, p.EntityID)
		if err != nil {
			return err
		}
		if created {
			if err := r.emitCaptured(snap, p); err != nil {
				return err
			}
		}
	}
	visible, err := r.presence.VisibleEntities(sid)
	if err != nil {
		return err
	}
	for _, id := range visible {
		if !desired[id] {
			if err := r.removeViewerDestroy(sid, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// Called only for a center change, after committing the subscriptions
// and before any movement or combat delta can reference the new cells.
func (r *FanoutRuntime) changeCoverage(previous PresenceSnapshot, delta SubscriptionDelta, u sim.MovementUpdate) {
	sid := previous.SessionID
	if !previous.Streamed {
		r.reconcileVisibleSet(sid, nil)
		return
	}
	if err := r.publishCells(sid, delta.Entered, u); err != nil {
		r.failRecipient(sid, "coverage", err)
		return
	}
	r.refreshTerrain(sid, delta)
}
