package gateway

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// entryBaseline is private to one admission. Only frames and shops
// cross the wire. The other fields survive through catch-up after 219.
type entryBaseline struct {
	budget   terrainBudget
	player   sim.PlayerEntry
	subjects []EntityPresentation
	handles  map[sim.EntityID]NetEntityID
	frames   []proto.CellSnapshot
	shops    []proto.ShopList
}

func (b *entryBaseline) owner() EntityPresentation {
	s := b.player.View.Entity
	return EntityPresentation{EntityID: s.ID, Kind: sim.KindPlayer, Appearance: b.player.Appearance, Tick: b.player.Tick, Position: s.Position, Yaw: s.Yaw, Speed: s.Speed}
}

// One lock spans all cells so an entity crossing a cell boundary during
// capture cannot disappear or appear twice. Sorting and encoding run
// outside the lock. The number of copied records is bounded per cell.
func (i *PresentationIndex) capture(cells []world.CellCoord) ([]EntityPresentation, error) {
	rows, _, err := i.captureAt(cells)
	return rows, err
}

func (i *PresentationIndex) captureAt(cells []world.CellCoord) ([]EntityPresentation, uint64, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	var rows []EntityPresentation
	for _, c := range cells {
		if len(i.cells[c]) > proto.MaxArrayCount {
			return nil, 0, fmt.Errorf("gateway: cell %v exceeds the snapshot limit", c)
		}
		for id := range i.cells[c] {
			rows = append(rows, i.entities[id])
		}
	}
	return rows, i.lifecycle, nil
}

func wireEntry(p EntityPresentation, h NetEntityID) (proto.EntityEntry, error) {
	if h == 0 || p.EntityID == 0 || p.Kind == 0 || p.Yaw > sim.MaxYaw {
		return proto.EntityEntry{}, ErrPresenceInvalidIdentity
	}
	pos, err := WirePosition(p.Position)
	if err != nil {
		return proto.EntityEntry{}, err
	}
	return proto.EntityEntry{Entity: uint32(h), Kind: p.Kind, Proto: p.Proto, Pos: pos, Angle: p.Yaw, Speed: p.Speed}, nil
}

func sortSubjects(rows []EntityPresentation) {
	slices.SortFunc(rows, func(a, b EntityPresentation) int { return cmp.Compare(a.EntityID, b.EntityID) })
}

func cellFrames(cells []world.CellCoord, subjects []EntityPresentation, handles map[sim.EntityID]NetEntityID) ([]proto.CellSnapshot, error) {
	frames := make([]proto.CellSnapshot, len(cells))
	byCell := make(map[world.CellCoord]int, len(cells))
	for i, c := range cells {
		byCell[c] = i
		frames[i].Cell = proto.Cell(c)
	}
	for _, p := range subjects {
		c, err := world.CellForPosition(p.Position)
		if err != nil {
			return nil, err
		}
		i, ok := byCell[c]
		if !ok {
			return nil, errors.New("gateway: presentation outside coverage")
		}
		f := &frames[i]
		if len(f.Entities) == proto.MaxArrayCount {
			return nil, fmt.Errorf("gateway: cell %v exceeds the snapshot limit", c)
		}
		row, err := wireEntry(p, handles[p.EntityID])
		if err != nil {
			return nil, err
		}
		f.Entities = append(f.Entities, row)
	}
	return frames, nil
}

func (r *PresenceRegistry) prepareBaseline(player sim.PlayerEntry, index *PresentationIndex, shops *ShopCatalog) (*entryBaseline, error) {
	s := player.View.Entity
	if !s.IsPlayer || s.ID == 0 || s.CharacterID <= 0 {
		return nil, ErrPresenceInvalidIdentity
	}
	cells, err := r.coverage(s.Cell)
	if err != nil {
		return nil, err
	}
	b := &entryBaseline{player: player}
	rows, err := index.capture(cells)
	if err != nil {
		return nil, err
	}
	b.subjects = append(rows, b.owner())
	sortSubjects(b.subjects)
	b.handles = make(map[sim.EntityID]NetEntityID, len(b.subjects))
	next := NetEntityID(2)
	for _, p := range b.subjects {
		if b.handles[p.EntityID] != 0 {
			return nil, ErrPresenceInvalidIdentity
		}
		h := NetEntityID(1)
		if p.EntityID != s.ID {
			h = next
			next++
		}
		b.handles[p.EntityID] = h
		if list, ok := shops.List(h, p.Kind, p.Proto); ok {
			b.shops = append(b.shops, list)
		}
	}
	b.frames, err = cellFrames(cells, b.subjects, b.handles)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func (r *PresenceRegistry) activateBaseline(sid session.ID, b *entryBaseline, at time.Time) (PresenceSnapshot, error) {
	s := b.player.View.Entity
	return r.activate(sid, int64(s.CharacterID), s.ID, s.Cell, at, b)
}
