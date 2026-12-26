package gateway

import (
	"errors"

	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

// Baseline data remains immutable between physical 219 and handoff.
// Drop it after handoff so the registry never retains a world image.
func (r *PresenceRegistry) entryPlan(sid session.ID) *entryBaseline {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if p := r.bySess[sid]; p != nil {
		return p.baseline
	}
	return nil
}

func (r *PresenceRegistry) finishBaseline(sid session.ID, b *entryBaseline) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.bySess[sid]
	if p == nil || p.baseline != b {
		return ErrPresenceNotFound
	}
	p.baseline = nil
	return nil
}

// Movement and appearance run on this dispatcher. World objects may
// also change on the owner while we are issuing the catch-up frames.
// Repeat a diff on lifecycle changes, handing off to live publication
// under the same lock as the final check. No outbound calls under lock.
// Bound the retries so pathological churn cannot strand the dispatcher.
func (r *FanoutRuntime) reconcileBaseline(snap PresenceSnapshot, b *entryBaseline) error {
	index, ok := r.source.(*PresentationIndex)
	if !ok || b.player.View.Entity.ID != snap.EntityID {
		return ErrPresentationMissing
	}
	if err := index.Put(b.owner()); err != nil {
		return err
	}
	before := b.subjects
	for attempt := range 8 {
		current, version, err := index.captureAt(snap.Cells)
		if err != nil {
			return err
		}
		sortSubjects(current)
		if err = r.diffBaseline(snap, b.player.Appearance, before, current, attempt == 0); err != nil {
			return err
		}
		index.mu.RLock()
		if version == index.lifecycle {
			r.setReady(snap.SessionID)
			index.mu.RUnlock()
			if err = r.presence.finishBaseline(snap.SessionID, b); err != nil {
				r.clearReady(snap.SessionID)
				return err
			}
			r.notifyExistingViewers(snap)
			return nil
		}
		index.mu.RUnlock()
		before = current
	}
	return errors.New("gateway: world changed throughout baseline handoff")
}

func (r *FanoutRuntime) diffBaseline(snap PresenceSnapshot, viewer sim.Appearance, before, after []EntityPresentation, initial bool) error {
	sid := snap.SessionID
	old := make(map[sim.EntityID]EntityPresentation, len(before))
	for _, p := range before {
		old[p.EntityID] = p
	}
	owner := false
	for _, p := range after {
		id := p.EntityID
		if id == snap.EntityID {
			owner = true
		}
		prev, retained := old[id]
		if !retained {
			if _, _, err := r.presence.EnsureVisible(sid, id); err != nil {
				return err
			}
			if err := r.emitCaptured(snap, p); err != nil {
				return err
			}
			continue
		}
		delete(old, id)
		h, visible, err := r.presence.VisibleHandle(sid, id)
		if err != nil || !visible {
			return ErrPresenceNotFound
		}
		var prior sim.VisualState
		if !initial {
			prior = viewer.Project(prev.Appearance, prev.Kind)
		}
		if err = r.sendVisual(sid, h, prior, viewer.Project(p.Appearance, p.Kind)); err != nil {
			return err
		}
		if prev.Position != p.Position || prev.Yaw != p.Yaw || prev.Speed != p.Speed {
			r.sendMove(sid, sim.MovementUpdate{EntityID: id, Tick: p.Tick, Position: p.Position, Yaw: p.Yaw, Speed: p.Speed}, id == snap.EntityID)
		}
	}
	if !owner {
		return ErrPresentationMissing
	}
	for _, p := range before {
		if _, gone := old[p.EntityID]; gone {
			if err := r.removeViewerDestroy(sid, p.EntityID); err != nil {
				return err
			}
		}
	}
	return nil
}
