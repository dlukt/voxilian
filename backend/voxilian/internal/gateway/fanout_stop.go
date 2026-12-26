package gateway

import (
	"cmp"
	"slices"

	"github.com/dlukt/voxilian/internal/sim"
)

// Stops share the visibility epoch and lifetime of the throttle. A
// moving entity will supply further samples. A stationary entity may
// never produce another, so retain at most its most recent stop.
type pendingStop struct {
	key    fanoutThrottleKey
	handle NetEntityID
	update sim.MovementUpdate
}

func (r *FanoutRuntime) throttled(key fanoutThrottleKey, h NetEntityID, u sim.MovementUpdate) bool {
	r.meta.Lock()
	defer r.meta.Unlock()
	delete(r.stops, key)
	th := r.throttle[key]
	if !th.sent || u.Tick-th.last >= r.stride {
		return false
	}
	if u.Speed == 0 && r.ready[key.sid] {
		r.stops[key] = pendingStop{key, h, u}
	}
	return true
}

// OnMovementTick joins the same bounded FIFO as the movement samples.
// A full queue delays the check until a later pulse. Never block or
// access presence from the simulation owner.
func (r *FanoutRuntime) OnMovementTick(tick uint32) {
	if r.stride <= 1 || !r.adm.TryRLock() {
		return
	}
	defer r.adm.RUnlock()
	if r.admClosed {
		return
	}
	select {
	case r.events <- fanoutEvent{kind: fanoutMovementTick, update: sim.MovementUpdate{Tick: tick}}:
	default:
	}
}

func (r *FanoutRuntime) dueStops(tick uint32) []pendingStop {
	r.meta.Lock()
	defer r.meta.Unlock()
	var due []pendingStop
	for k, p := range r.stops {
		th, ok := r.throttle[k]
		if !ok || !r.ready[k.sid] {
			delete(r.stops, k)
			continue
		}
		elapsed := tick - th.last
		if elapsed >= r.stride && elapsed < 1<<31 {
			due = append(due, p)
			delete(r.stops, k)
		}
	}
	return due
}

func (r *FanoutRuntime) flushStops(tick uint32) {
	r.membership.Lock()
	defer r.membership.Unlock()
	due := r.dueStops(tick)
	slices.SortFunc(due, func(a, b pendingStop) int {
		if a.key.sid != b.key.sid {
			return cmp.Compare(a.key.sid, b.key.sid)
		}
		return cmp.Compare(a.key.entity, b.key.entity)
	})
	for _, p := range due {
		k := p.key
		h, visible, err := r.presence.VisibleHandle(k.sid, k.entity)
		if err != nil || !visible || h != p.handle || r.staleAfterRelocation(k.entity, p.update.Tick) {
			continue
		}
		owner, controlled := r.presence.Controller(k.entity)
		// The throttle charges this tick. Position and input anchor are
		// exactly those from the final authoritative sample.
		p.update.Tick = tick
		r.sendMove(k.sid, p.update, controlled && owner == k.sid)
	}
}
