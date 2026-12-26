package gateway

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/world"
)

const (
	maxChunksPerTick = 8
	terrainBytes     = 6144
	terrainWindow    = 50 * time.Millisecond
	fragmentOverhead = proto.HeaderSize + 8 + 4 + 2 + 2 + 2
)

// A session owns one budget, passed from the synchronous entry sender
// to the live terrain sender. Wire sequence numbers remain writer-owned.
type terrainBudget struct {
	tick         uint32
	count, bytes int
	until        time.Time
}

// admit reserves exactly one frame or returns a positive wait. A tick
// boundary and a wall-time window are independent. Tick equality alone
// matters so wrap cannot create an early burst.
func (b *terrainBudget) admit(now time.Time, tick uint32, size int) time.Duration {
	if now.Before(b.until) && b.bytes != 0 && b.bytes+size > terrainBytes {
		return b.until.Sub(now)
	}
	if tick == b.tick && b.count >= maxChunksPerTick {
		return 5 * time.Millisecond
	}
	if !now.Before(b.until) {
		b.bytes = 0
		b.until = now.Add(terrainWindow * time.Duration((size+terrainBytes-1)/terrainBytes))
	}
	if tick != b.tick {
		b.tick, b.count = tick, 0
	}
	b.count++
	b.bytes += size
	return 0
}

// TerrainStream shares immutable geometry and timing functions across
// sessions. No per-session queue of encoded chunks is retained.
type TerrainStream struct {
	entryReady func() bool
	source     world.WorldSource
	tick       TickFunc
	now        NowFunc
	wait       func(context.Context, time.Duration) error
}

func NewTerrainStream(w world.WorldSource, tick TickFunc) (*TerrainStream, error) {
	if w == nil || tick == nil {
		return nil, errors.New("gateway: terrain stream requires source and tick")
	}
	if err := w.ValidateRelease(); err != nil {
		return nil, err
	}
	return &TerrainStream{source: w, tick: tick, now: time.Now, wait: waitTerrain}, nil
}

func waitTerrain(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *TerrainStream) fragment(cell proto.Cell, index uint32) (proto.ChunkFragment, error) {
	chunk, ok := s.source.Chunk(world.CellCoord(cell), index)
	if !ok {
		return proto.ChunkFragment{}, fmt.Errorf("gateway: missing chunk %v/%d", cell, index)
	}
	data, err := world.EncodeChunk(chunk)
	if err != nil {
		return proto.ChunkFragment{}, err
	}
	return proto.ChunkFragment{Cell: cell, ChunkIdx: index, FragCount: 1, Bytes: data}, nil
}

func transferStatus(ctx context.Context, ready func() bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ready != nil && !ready() {
		return ErrWorldEntryRetry
	}
	return nil
}

// Live senders pass nil and use their subscription lifetime. Provisional
// entry must roll back when the next simulation tick may never arrive.
func (s *TerrainStream) pace(ctx context.Context, b *terrainBudget, m proto.ChunkFragment, ready func() bool) error {
	for {
		if err := transferStatus(ctx, ready); err != nil {
			return err
		}
		delay := b.admit(s.now(), s.tick(), len(m.Bytes)+fragmentOverhead)
		if delay == 0 {
			return nil
		}
		if err := s.wait(ctx, delay); err != nil {
			return err
		}
	}
}

// A synchronous write can cross both reservation boundaries while it
// waits for capacity or physical I/O. Since there is exactly one sender
// and one outstanding fragment, conservatively count that fragment in
// the completion tick and window too. Never refund a spent reservation.
func (s *TerrainStream) written(b *terrainBudget, m proto.ChunkFragment) {
	if tick := s.tick(); tick != b.tick {
		b.tick, b.count = tick, 1
	}
	now := s.now()
	size := fragmentOverhead + len(m.Bytes)
	if !now.Before(b.until) || size > terrainBytes {
		b.bytes = size
		b.until = now.Add(terrainWindow * time.Duration((size+terrainBytes-1)/terrainBytes))
	}
}

func (s *TerrainStream) sendBaseline(ctx context.Context, b *entryBaseline, sink BaselineSink) error {
	for _, f := range b.frames {
		if err := transferStatus(ctx, s.entryReady); err != nil {
			return err
		}
		if err := sink.CellSnapshot(f); err != nil {
			return err
		}
	}
	for _, m := range b.shops {
		if err := transferStatus(ctx, s.entryReady); err != nil {
			return err
		}
		if err := sink.ShopList(m); err != nil {
			return err
		}
	}
	if s.source.Info().Mode == world.ModeProcedural {
		return transferStatus(ctx, s.entryReady)
	}
	for _, f := range b.frames {
		for i := range uint32(world.ChunksPerCell) {
			m, err := s.fragment(f.Cell, i)
			if err != nil {
				return err
			}
			if err = s.pace(ctx, &b.budget, m, s.entryReady); err != nil {
				return err
			}
			if err = sink.ChunkFragment(m); err != nil {
				return err
			}
			s.written(&b.budget, m)
		}
	}
	return transferStatus(ctx, s.entryReady)
}
