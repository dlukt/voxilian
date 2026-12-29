package gateway

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// PresentationIndex holds server-side presentation data for the ready world.
// Never traverse the simulation registry from a gateway goroutine.
type PresentationIndex struct {
	mu        sync.RWMutex
	lifecycle uint64 // public additions, withdrawals and relocations during admission
	entities  map[sim.EntityID]EntityPresentation
	cells     map[world.CellCoord]map[sim.EntityID]struct{}
}

func NewPresentationIndex() *PresentationIndex {
	return &PresentationIndex{entities: make(map[sim.EntityID]EntityPresentation), cells: make(map[world.CellCoord]map[sim.EntityID]struct{})}
}
func (i *PresentationIndex) Entity(id sim.EntityID) (EntityPresentation, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	p, ok := i.entities[id]
	return p, ok
}
func (i *PresentationIndex) EntitiesInCell(cell world.CellCoord) []EntityPresentation {
	i.mu.RLock()
	entries := make([]EntityPresentation, 0, len(i.cells[cell]))
	for id := range i.cells[cell] {
		entries = append(entries, i.entities[id])
	}
	i.mu.RUnlock()
	slices.SortFunc(entries, func(a, b EntityPresentation) int { return cmp.Compare(a.EntityID, b.EntityID) })
	return entries
}
func (i *PresentationIndex) unlink(p EntityPresentation) {
	c, _ := world.CellForPosition(p.Position)
	delete(i.cells[c], p.EntityID)
	if len(i.cells[c]) == 0 {
		delete(i.cells, c)
	}
}
func (i *PresentationIndex) putLocked(p EntityPresentation, cell world.CellCoord) {
	if previous, ok := i.entities[p.EntityID]; ok {
		prev, _ := world.CellForPosition(previous.Position)
		if prev != cell {
			i.unlink(previous)
		}
	}
	if i.cells[cell] == nil {
		i.cells[cell] = make(map[sim.EntityID]struct{})
	}
	i.cells[cell][p.EntityID] = struct{}{}
	i.entities[p.EntityID] = p
}
func (i *PresentationIndex) Put(p EntityPresentation) error {
	if p.EntityID == 0 {
		return ErrPresenceInvalidIdentity
	}
	cell, err := world.CellForPosition(p.Position)
	if err != nil {
		return err
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.putLocked(p, cell)
	i.lifecycle++
	return nil
}
func (i *PresentationIndex) Remove(id sim.EntityID) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if p, ok := i.entities[id]; ok {
		i.unlink(p)
		delete(i.entities, id)
		i.lifecycle++
	}
}

// PlayerFanout is the production world lifecycle. Late updates from
// detached entities must never recreate a retired public presentation.
type PlayerFanout struct {
	*FanoutRuntime
	Index  *PresentationIndex
	Engine *sim.Engine
}

func (f *PlayerFanout) OnMovement(u sim.MovementUpdate) {
	i := f.Index
	cell, err := world.CellForPosition(u.Position)
	if err != nil {
		return
	}
	i.mu.Lock()
	p, ok := i.entities[u.EntityID]
	if ok {
		p.Position, p.Yaw, p.Speed, p.Tick = u.Position, u.Yaw, u.Speed, u.Tick
		i.putLocked(p, cell)
	}
	i.mu.Unlock()
	if ok {
		f.FanoutRuntime.OnMovement(u)
	}
}

func (f *PlayerFanout) BootstrapSession(ctx context.Context, sid session.ID) error {
	presence, err := f.presence.Snapshot(sid)
	if err != nil {
		return err
	}
	id := presence.EntityID
	var v sim.PlayerView
	plan := f.presence.entryPlan(sid)
	if plan != nil {
		// The staged player is intentionally absent from the live simulation.
		v = plan.player.View
	} else {
		v, err = f.Engine.EnqueuePlayerView(ctx, id)
		if err != nil {
			return err
		}
		if err = f.Index.Put(EntityPresentation{Appearance: sim.Appearance{Karma: int(v.Durable.Karma)}, EntityID: id, Kind: sim.KindPlayer, Position: v.Entity.Position, Yaw: v.Entity.Yaw, Speed: v.Entity.Speed, Tick: f.Engine.CurrentTick()}); err != nil {
			return err
		}
	}
	if err = f.FanoutRuntime.BootstrapSession(ctx, sid); err == nil {
		if err = f.SendStatus(id, v.Status); err == nil {
			err = f.syncInventory(v)
			if err == nil && (plan != nil || len(v.Durable.Spells)+len(v.Durable.Skills) > 0) {
				err = f.sendAbilities(v)
			}
			if err == nil {
				err = f.restorePractice(v)
			}
		}
	}
	if err != nil {
		if cleanup := f.RemovePresence(context.WithoutCancel(ctx), sid, id); cleanup != nil {
			f.ForgetSession(sid)
		}
	}
	return err
}
func (f *PlayerFanout) RemovePresence(ctx context.Context, sid session.ID, id sim.EntityID) error {
	f.membership.Lock()
	f.Index.Remove(id)
	f.membership.Unlock()
	return f.FanoutRuntime.RemovePresence(ctx, sid, id)
}
