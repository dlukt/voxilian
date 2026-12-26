package sim

import (
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

// The prism binds the exact session and life, never just a reused name.
type hunter struct {
	id    EntityID
	epoch uint64
}
type hunt struct {
	target  hunter
	members []hunter
	cell    world.CellCoord
	until   uint64
}

func (e *Engine) beginHunt(id EntityID, players []*entity) error {
	p := e.quarry(id)
	if p == nil {
		return ErrActionDenied
	}
	h := &hunt{target: hunter{id, p.deathEpoch}, until: e.elapsedTicks + uint64(1800*e.tickHz)}
	for _, a := range players {
		if p == a {
			return ErrActionDenied
		}
		h.members = append(h.members, hunter{a.id, a.deathEpoch})
	}
	e.hunts = append(e.hunts, h)
	e.notify(id, "A hunting party is tracking you.")
	e.reportHunt(h, p)
	return nil
}

func (e *Engine) reportHunt(h *hunt, p *entity) {
	h.cell = p.cell
	cell := h.cell
	if e.misdirect(p) {
		cell = e.wrongCell(p.cell)
	}
	for _, member := range h.members {
		e.reportCell(member.id, p.name, cell)
	}
}

// All contributors receive the same reading once per actual cell change.
func (e *Engine) stepHunts() {
	e.hunts = slices.DeleteFunc(e.hunts, func(h *hunt) bool {
		h.members = slices.DeleteFunc(h.members, func(m hunter) bool {
			p, err := e.registry.lookup(m.id)
			return err != nil || p.recoveryRequired || p.deathEpoch != m.epoch || p.lifeState != PlayerLifeAlive
		})
		p := e.quarry(h.target.id)
		if p == nil || p.deathEpoch != h.target.epoch || len(h.members) == 0 || e.elapsedTicks >= h.until {
			for _, m := range h.members {
				e.notify(m.id, "The hunt has ended.")
			}
			if p != nil && p.deathEpoch == h.target.epoch {
				e.notify(p.id, "The hunt has ended.")
			}
			return true
		}
		if p.cell != h.cell {
			e.reportHunt(h, p)
		}
		return false
	})
}
