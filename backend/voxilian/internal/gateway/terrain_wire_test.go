package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/world"
)

// At 20 Hz the deterministic journey clock advances 50 ms per owner
// tick. Count complete *received* frames at the physical writer's tick,
// independently of when the sender reserved them.
func checkTerrainWire(t *testing.T, frames []wsFrame, w world.WorldSource) {
	t.Helper()
	var tick uint32
	var count, total, burst, bytes, peak, maxBytes, windows int
	progress := make(map[proto.Cell]uint32)
	for _, fr := range frames {
		h, d, err := proto.DecodeFrame(fr.raw)
		if err != nil {
			t.Fatal(err)
		}
		if h.Opcode == proto.OpcodeCellSnapshot {
			cell, err := proto.DecodeCellSnapshot(d)
			if err != nil {
				t.Fatal(err)
			}
			if n, ok := progress[cell.Cell]; ok && n != world.ChunksPerCell {
				t.Fatal("incomplete visit", cell.Cell, n)
			}
			if w.Info().Mode == world.ModeClassic {
				progress[cell.Cell] = 0
			}
			continue
		}
		if h.Opcode != proto.OpcodeChunkFragment {
			continue
		}
		m, err := proto.DecodeChunkFragment(d)
		if err != nil {
			t.Fatal(err)
		}
		if n, ok := progress[m.Cell]; !ok || n != m.ChunkIdx || m.FragCount != 1 || m.FragIdx != 0 || len(fr.raw) != fragmentOverhead+len(m.Bytes) {
			t.Fatal("fragment without introduction", m.Cell, m.ChunkIdx, n)
		}
		chunk, err := world.DecodeChunk(m.Bytes)
		expected, ok := w.Chunk(world.CellCoord(m.Cell), m.ChunkIdx)
		if !ok || err != nil || chunk != expected {
			t.Fatal("chunk mismatch", m.Cell, m.ChunkIdx, err)
		}
		progress[m.Cell]++
		if count == 0 || tick != h.Tick {
			tick = h.Tick
			burst, bytes = 0, 0
			windows++
		}
		count++
		burst++
		bytes += len(fr.raw)
		total += len(fr.raw)
		peak = max(peak, burst)
		maxBytes = max(maxBytes, bytes)
		if burst > 8 || bytes > 6144 {
			t.Fatalf("physical burst at tick %d: %d frames, %d bytes", tick, burst, bytes)
		}
	}
	for c, n := range progress {
		if n != world.ChunksPerCell {
			t.Fatal("incomplete last visit", c, n)
		}
	}
	t.Logf("terrain mode %d: %d complete frames, %d bytes, %d active 50 ms windows, peak %d frames and %d bytes", w.Info().Mode, count, total, windows, peak, maxBytes)
}

type delayedTerrainProbe struct{ *terrainProbe }

func (p delayedTerrainProbe) ChunkFragment(m proto.ChunkFragment) error {
	if p.chunks == 0 {
		p.now = p.now.Add(50 * time.Millisecond)
	}
	return p.terrainProbe.ChunkFragment(m)
}
func TestTerrainDelayedAdmission(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	reg, _ := NewWorldPresenceRegistry(testPolicy(), w)
	b, err := reg.prepareBaseline(entryPreview(), NewPresentationIndex(), nil)
	if err != nil {
		t.Fatal(err)
	}
	p := delayedTerrainProbe{&terrainProbe{t: t, source: w, now: worldRuntimeBase}}
	s, err := NewTerrainStream(w, func() uint32 { return uint32(p.now.Sub(worldRuntimeBase) / (50 * time.Millisecond)) })
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return p.now }
	s.wait = func(ctx context.Context, d time.Duration) error { p.now = p.now.Add(d); return ctx.Err() }
	if err = s.sendBaseline(t.Context(), b, p); err != nil {
		t.Fatal(err)
	}
	if p.maxBurst > 8 || p.maxBytes > 6144 {
		t.Fatal("burst after writer stall", p.maxBurst, p.maxBytes)
	}
}

func TestTerrainDelayedByteWindow(t *testing.T) {
	now := worldRuntimeBase
	tick := uint32(7)
	s := &TerrainStream{tick: func() uint32 { return tick }, now: func() time.Time { return now }}
	var b terrainBudget
	m := proto.ChunkFragment{Bytes: make([]byte, 6000-fragmentOverhead)}
	if d := b.admit(now, tick, 6000); d != 0 {
		t.Fatal(d)
	}
	now = now.Add(75 * time.Millisecond)
	tick++
	s.written(&b, m)
	if d := b.admit(now, tick, 145); d != 50*time.Millisecond {
		t.Fatal("cross-window byte burst", d)
	}
	if d := b.admit(now, tick, 144); d != 0 {
		t.Fatal("unnecessarily wasted window", d)
	}
}
