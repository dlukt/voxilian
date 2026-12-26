package sim

import (
	"fmt"

	"github.com/dlukt/voxilian/internal/world"
)

type falseReading struct {
	target       CharacterID
	epoch, until uint64
	cell         world.CellCoord
}

func (e *Engine) quarry(id EntityID) *entity {
	p, err := e.registry.lookup(id)
	if err != nil || !p.isPlayer || p.name == "" || p.lifeState != PlayerLifeAlive || p.vitals.HP <= 0 || p.recoveryRequired {
		return nil
	}
	return p
}

func (e *Engine) murderer() *entity {
	id, ok := e.registry.liveEntityForCharacter(e.lastMurderer)
	if !ok {
		return nil
	}
	return e.quarry(id)
}

func (e *Engine) misdirect(p *entity) bool {
	if c := p.condition("cloak", e.CurrentTick()); c != nil {
		roll, _ := RollD100(e.rng)
		return roll < c.amount
	}
	return false
}

func (e *Engine) wrongCell(real world.CellCoord) world.CellCoord {
	// Use another known travel location when possible. A small isolated
	// world without landmarks still needs a distinct, bounded reading.
	var cells []world.CellCoord
	for _, s := range e.travelSites {
		if c, err := world.CellForPosition(s.Position); err == nil && c != real {
			cells = append(cells, c)
		}
	}
	if len(cells) > 0 {
		i, _ := rollBounded(e.rng, 0, len(cells)-1)
		return cells[i]
	}
	c := real
	d, _ := rollBounded(e.rng, 3, 12)
	if c.X > 0 {
		c.X -= int32(d)
	} else {
		c.X += int32(d)
	}
	return c
}

func (e *Engine) reportCell(id EntityID, name string, cell world.CellCoord) {
	e.notify(id, fmt.Sprintf("You sense %s in cell (%d, %d).", name, cell.X, cell.Z))
}

func (e *Engine) seance(a *entity, c *pendingCast) error {
	p := e.murderer()
	if p == nil {
		return ErrActionDenied
	}
	cache := a.seance
	cell := p.cell
	if cache.target == p.characterID && cache.epoch == a.deathEpoch && cache.until > e.elapsedTicks {
		cell = cache.cell
	} else {
		chance := min(99, max(15, c.power/2+a.karma()/3+min(a.vitals.MaxHP, 100)/4))
		roll, _ := RollD100(e.rng)
		if roll > chance || e.misdirect(p) {
			cell = e.wrongCell(p.cell)
			duration := min(300, max(60, 300-7*c.power/5-a.karma()))
			seconds, _ := rollBounded(e.rng, duration/2, duration)
			a.seance = falseReading{p.characterID, a.deathEpoch, e.elapsedTicks + uint64(e.tickHz*seconds), cell}
			if p.condition("cloak", e.CurrentTick()) != nil {
				e.notify(p.id, "Your cloak confused a seance.")
			}
		} else {
			e.notify(p.id, "A seance has located you.")
		}
	}
	e.reportCell(a.id, p.name, cell)
	e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, 0)
	return nil
}
