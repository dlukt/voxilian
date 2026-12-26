package sim

import (
	"math"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

const (
	maxAreas       = 4096
	maxCasterAreas = 8
)

type areaSpell struct {
	ritual    *ritual
	period    uint32
	suspended bool
	timedSpell
	center world.Vec3
	radius int
	cells  []world.CellCoord
	ended  bool
}

type areaIndex struct {
	order   []*areaSpell
	cells   map[world.CellCoord][]*areaSpell
	sources map[EntityID][]*areaSpell
	dirty   bool
}

func (s SpellProfile) areaRadius() int {
	if s.Range == 0 {
		return 20
	}
	return s.Range
}

func areaCells(center world.Vec3, radius int) []world.CellCoord {
	edge := func(v float64) int64 { return int64(math.Floor(v / world.CellSizeMeters)) }
	r := float64(radius)
	var cells []world.CellCoord
	for x := max(int64(math.MinInt32), edge(center.X-r)); x <= min(int64(math.MaxInt32), edge(center.X+r)); x++ {
		for z := max(int64(math.MinInt32), edge(center.Z-r)); z <= min(int64(math.MaxInt32), edge(center.Z+r)); z++ {
			cells = append(cells, world.CellCoord{X: int32(x), Z: int32(z)})
		}
	}
	return cells
}

// The cell index is only a candidate list. Crossing a cell boundary,
// entering a warded volume or stepping behind a wall takes effect now.
func (e *Engine) covers(area *areaSpell, p *entity) bool {
	return !area.suspended && e.inArea(area, p)
}
func (e *Engine) inArea(area *areaSpell, p *entity) bool {
	if area.ended || area.duration != 0 && e.CurrentTick()-area.start >= area.duration {
		return false
	}
	d2 := distanceSquared(area.center, p.position)
	return d2 <= float64(area.radius*area.radius) && e.collision.VolumeFlagsAt(p.position)&world.NoMagic == 0 && e.clearSight(area.center, p.position, d2)
}

func (e *Engine) roomAt(p *entity, key string) *areaSpell {
	var best *areaSpell
	for _, a := range e.areas.cells[p.cell] {
		if a.spell.Effect == key && (best == nil || a.power > best.power) && e.covers(a, p) {
			best = a
		}
	}
	return best
}

func (index *areaIndex) compact() {
	if index.dirty {
		index.order = slices.DeleteFunc(index.order, func(a *areaSpell) bool { return a.ended })
		index.dirty = false
	}
}

func (e *Engine) areaReady(p *entity, s SpellProfile) bool {
	idx := &e.areas
	if s.Effect == "" || s.areaRadius() < 1 || s.areaRadius() > 96 || e.collision.VolumeFlagsAt(p.position)&world.NoMagic != 0 {
		return false
	}
	if len(idx.order) >= maxAreas {
		idx.compact()
	}
	if len(idx.order) >= maxAreas || len(idx.sources[p.id]) >= maxCasterAreas || !s.song() && !s.personalChannel() && s.ritualGoal() == 0 && e.roomAt(p, s.Effect) != nil {
		return false
	}
	for _, a := range idx.sources[p.id] {
		if a.spell.Effect == s.Effect && !s.song() {
			return false
		}
	}
	return true
}

func (e *Engine) startArea(p *entity, c *pendingCast, ms int) (*areaSpell, error) {
	s := c.spell
	if !e.areaReady(p, s) {
		return nil, ErrActionDenied
	}
	if s.Duration > 0 {
		ms = s.Duration * 1000
	}
	ticks, err := CastTicks(ms, e.tickHz)
	if err != nil || ticks >= 1<<31 || ticks == 0 && s.Drain <= 0 {
		return nil, ErrInvalidCastTiming
	}
	a := &areaSpell{
		timedSpell: timedSpell{source: p.id, spell: s, power: c.power, start: e.CurrentTick(), duration: uint32(ticks)},
		center:     p.position, radius: s.areaRadius(),
	}
	a.cells = areaCells(a.center, a.radius)
	idx := &e.areas
	if idx.cells == nil {
		idx.cells = make(map[world.CellCoord][]*areaSpell)
		idx.sources = make(map[EntityID][]*areaSpell)
	}
	for _, cell := range a.cells {
		idx.cells[cell] = append(idx.cells[cell], a)
	}
	idx.sources[p.id] = append(idx.sources[p.id], a)
	idx.order = append(idx.order, a)
	return a, nil
}

func forgetArea[K comparable](index map[K][]*areaSpell, key K, area *areaSpell) {
	kept := slices.DeleteFunc(index[key], func(x *areaSpell) bool { return x == area })
	if len(kept) == 0 {
		delete(index, key)
	} else {
		index[key] = kept
	}
}

// Eagerly remove lookup entries but compact the release-order slice
// only after traversal. A pulse can remove another field in the same tick.
func (e *Engine) endArea(a *areaSpell) {
	if a.ended {
		return
	}
	a.ended = true
	e.leaveRitual(a)
	idx := &e.areas
	idx.dirty = true
	for _, cell := range a.cells {
		forgetArea(idx.cells, cell, a)
	}
	forgetArea(idx.sources, a.source, a)
	if a.period != 0 {
		if p, err := e.registry.lookup(a.source); err == nil {
			if a.spell.Effect == "feign_death" && p.conditions["feign_death"] == &a.timedSpell {
				delete(p.conditions, "feign_death")
			}
			e.combatEffect(EffectInterrupted, p.id, p, a.spell.ID, 0)
		}
	}
}

func (e *Engine) endAreas(id EntityID) {
	for len(e.areas.sources[id]) > 0 {
		e.endArea(e.areas.sources[id][0])
	}
}

func (e *Engine) stepAreas(tick uint32) {
	for _, a := range e.areas.order {
		if a.ended {
			continue
		}
		if a.duration != 0 && tick-a.start >= a.duration {
			e.endArea(a)
			continue
		}
		if a.period != 0 {
			e.serviceChannel(a, tick)
		}
	}
	if len(e.rituals) > 0 {
		e.stepRituals()
	}
	e.areas.compact()
}
