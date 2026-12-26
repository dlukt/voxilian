package gateway

import (
	"context"
	"errors"
	"sync"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/world"
)

// One work item per incomplete cell. The pointer is a subscription
// identity, so a late completion never advances a new visit to the
// same coordinates. Only the sender goroutine advances next.
type terrainCell struct {
	coord  world.CellCoord
	next   uint32
	ctx    context.Context
	cancel context.CancelFunc
}

type terrainSender struct {
	stream *TerrainStream
	sid    session.ID
	writer OutboundProducer
	budget terrainBudget
	ctx    context.Context
	cancel context.CancelFunc
	wake   chan struct{}
	done   chan struct{}

	mu      sync.Mutex
	pending map[world.CellCoord]*terrainCell
}

func newTerrainSender(stream *TerrainStream, sid session.ID, p OutboundProducer, b terrainBudget) *terrainSender {
	ctx, cancel := context.WithCancel(context.Background())
	return &terrainSender{stream: stream, sid: sid, writer: p, budget: b, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), pending: make(map[world.CellCoord]*terrainCell)}
}

// replace is called after admission of all required 203s. It never
// touches the writer or waits for the worker. Canceling a cell wakes
// a pacing or capacity wait and leaves an admitted write definitive.
func (s *terrainSender) replace(delta SubscriptionDelta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	for _, c := range delta.Exited {
		if item := s.pending[c]; item != nil {
			item.cancel()
			delete(s.pending, c)
		}
	}
	for _, c := range delta.Entered {
		if s.pending[c] != nil {
			continue
		}
		if len(s.pending) >= AOICellCount {
			return errors.New("gateway: terrain coverage overflow")
		}
		ctx, cancel := context.WithCancel(s.ctx)
		s.pending[c] = &terrainCell{coord: c, ctx: ctx, cancel: cancel}
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

func (s *terrainSender) nextCell() *terrainCell {
	s.mu.Lock()
	defer s.mu.Unlock()
	var first *terrainCell
	for _, item := range s.pending {
		if first == nil || world.CompareCellCoords(item.coord, first.coord) < 0 {
			first = item
		}
	}
	return first
}

func (s *terrainSender) advance(item *terrainCell) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[item.coord] != item {
		return
	}
	item.next++
	if item.next == world.ChunksPerCell {
		item.cancel()
		delete(s.pending, item.coord)
	}
}

func (s *terrainSender) send(item *terrainCell) error {
	m, err := s.stream.fragment(proto.Cell(item.coord), item.next)
	if err != nil {
		return err
	}
	if err = s.stream.pace(item.ctx, &s.budget, m, nil); err != nil {
		return err
	}
	if err = item.ctx.Err(); err != nil {
		return err
	}
	if err = s.writer.SendCritical(item.ctx, s.sid, proto.OpcodeChunkFragment, proto.MessageVersion1, func(e *proto.Encoder) error { m.Encode(e); return nil }); err != nil {
		return err
	}
	s.stream.written(&s.budget, m)
	return nil
}

func (s *terrainSender) run() error {
	defer s.cancel()
	for s.ctx.Err() == nil {
		item := s.nextCell()
		if item == nil {
			select {
			case <-s.ctx.Done():
				return nil
			case <-s.wake:
			}
			continue
		}
		if err := s.send(item); err != nil {
			if s.ctx.Err() != nil {
				return nil
			}
			if item.ctx.Err() != nil && errors.Is(err, context.Canceled) {
				continue
			}
			return err
		}
		s.advance(item)
	}
	return nil
}
