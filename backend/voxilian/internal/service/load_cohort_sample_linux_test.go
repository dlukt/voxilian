//go:build linux

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/world"
)

type cohortSample struct {
	Joined, Cells, Chunks     int
	Frames, Bytes, Cleared    uint64
	Retirement, Span, Longest time.Duration
}

func (s *cohortSample) add(mode uint8, latency time.Duration, b loadtest.Stats) error {
	chunks := 0
	if mode == world.ModeClassic {
		chunks = 49 * world.ChunksPerCell
	}
	if latency <= 0 || b.Cells != 49 || b.Chunks != chunks || b.Frames < uint64(57+chunks) || b.Bytes < b.Frames*proto.HeaderSize || b.HP <= 0 || b.Inventory == 0 {
		return errors.New("incomplete reconnect baseline")
	}
	s.Joined++
	s.Cells += b.Cells
	s.Chunks += b.Chunks
	s.Frames += b.Frames
	s.Bytes += b.Bytes
	s.Longest = max(s.Longest, latency)
	return nil
}

func (g *loadGroup) rejoinCohort(t *testing.T, ctx context.Context, p *binaryProcess, mode uint8, old []viewerTrace) ([]viewerTrace, cohortSample) {
	t.Helper()
	const closed = "vox_outbound_state_drops_total/closed"
	before, _ := sampleLoad(t, p).Counter(closed)
	begin := time.Now()
	g.disconnectViewers()
	g.checkDepartures(t, p, old)
	sample := cohortSample{Retirement: time.Since(begin)}
	after, _ := sampleLoad(t, p).Counter(closed)
	n := len(g.actors) - g.active
	if after < before || after-before > 1024*uint64(n) {
		t.Fatal("unexplained discarded state", before, after)
	}
	sample.Cleared = after - before
	start := time.Now()
	g.join(t, ctx, p, g.active, len(g.actors), 16)
	sample.Span = time.Since(start)
	current := g.checkViewers(t, p, old)
	for i, a := range g.actors[g.active:] {
		if err := sample.add(mode, a.entry, a.client.EntryStats()); err != nil {
			t.Fatal(i, err)
		}
	}
	// Each member must continue through a full ACK window after entry.
	waitFor(t, "all new sessions acknowledging live frames", func() bool {
		for i, a := range g.actors[g.active:] {
			if err := a.client.Err(); err != nil {
				t.Fatal("rejoined slot", i, err)
			}
			if a.client.Stats().Frames <= a.client.EntryFrames()+1024 {
				return false
			}
		}
		return true
	})
	return current, sample
}
