package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"maps"
	"slices"
)

const maxRifts = 4096

type shadowRift struct {
	origin, dest world.Vec3
	expires      uint64
}
type riftNetwork struct {
	anchors    map[int64]world.Vec3
	live       map[EntityID]shadowRift
	cells      map[world.CellCoord][]EntityID
	nextExpiry uint64
}

func (e *Engine) legalRiftPoint(pos world.Vec3) bool {
	if !e.legalTransit(pos) {
		return false
	}
	if portals, ok := e.collision.(interface {
		PortalAt(world.Vec3) (world.Vec3, bool)
	}); ok {
		if _, active := portals.PortalAt(pos); active {
			return false
		}
	}
	for _, r := range e.rifts.live {
		if distanceSquared(pos, r.origin) <= 4 || distanceSquared(pos, r.dest) <= 4 {
			return false
		}
	}
	return true
}
func (e *Engine) riftReady(o GroundObject) bool {
	r := &e.rifts
	if len(r.live)+len(r.anchors) > maxRifts || !e.legalRiftPoint(o.Position) {
		return false
	}
	dest, ok := r.anchors[o.ID]
	if !ok {
		return len(r.live)+len(r.anchors) < maxRifts
	}
	return distanceSquared(o.Position, dest) >= 400 && e.legalRiftPoint(dest) && e.registry.nextEntityID != 0
}

func (e *Engine) riftEvent(id EntityID, r shadowRift, removed bool) {
	if e.worldEvents != nil {
		e.worldEvents(WorldEvent{Entity: id, Kind: KindRift, Proto: 147, Position: r.origin, Tick: e.CurrentTick(), Removed: removed})
	}
}

func (e *Engine) openRift(o GroundObject, participants []*entity) error {
	if !e.riftReady(o) {
		return ErrActionDenied
	}
	net := &e.rifts
	target, ok := net.anchors[o.ID]
	if !ok {
		if net.anchors == nil {
			net.anchors = map[int64]world.Vec3{}
		}
		net.anchors[o.ID] = o.Position
		for _, p := range participants {
			e.notify(p.id, "The prism remembers this place. Carry it at least 20 metres to open a rift.")
		}
		return nil
	}
	delete(net.anchors, o.ID)
	if net.live == nil {
		net.live = make(map[EntityID]shadowRift)
		net.cells = make(map[world.CellCoord][]EntityID)
	}
	id := e.registry.nextEntityID
	e.registry.nextEntityID++
	r := shadowRift{origin: o.Position, dest: target, expires: e.elapsedTicks + uint64(e.tickHz*30)}
	net.live[id] = r
	for _, cell := range areaCells(r.origin, 1) {
		net.cells[cell] = append(net.cells[cell], id)
	}
	if net.nextExpiry == 0 || r.expires < net.nextExpiry {
		net.nextExpiry = r.expires
	}
	e.riftEvent(id, r, false)
	return nil
}

func (e *Engine) expireRifts() {
	net := &e.rifts
	if net.nextExpiry == 0 || e.elapsedTicks < net.nextExpiry {
		return
	}
	net.nextExpiry = 0
	for _, id := range slices.Sorted(maps.Keys(net.live)) {
		r := net.live[id]
		if e.elapsedTicks < r.expires {
			if net.nextExpiry == 0 || r.expires < net.nextExpiry {
				net.nextExpiry = r.expires
			}
			continue
		}
		for _, cell := range areaCells(r.origin, 1) {
			net.cells[cell] = slices.DeleteFunc(net.cells[cell], func(k EntityID) bool { return k == id })
			if len(net.cells[cell]) == 0 {
				delete(net.cells, cell)
			}
		}
		delete(net.live, id)
		e.riftEvent(id, r, true)
	}
}

func (e *Engine) crossRift(p *entity, prev world.Vec3) bool {
	if !p.isPlayer || prev == p.position {
		return false
	}
	for _, id := range e.rifts.cells[p.cell] {
		r := e.rifts.live[id]
		d := distanceSquared(p.position, r.origin)
		if d <= 1 && distanceSquared(prev, r.origin) > 1 && e.legalTransit(r.origin) && e.clearSight(p.position, r.origin, d) {
			return e.travel(p, r.dest) == nil
		}
	}
	return false
}
