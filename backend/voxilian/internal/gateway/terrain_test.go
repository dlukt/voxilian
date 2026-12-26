package gateway

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/world"
)

func TestTerrainBudget(t *testing.T) {
	var p terrainBudget
	at := time.Unix(100, 0)
	for n := range 8 {
		if d := p.admit(at, math.MaxUint32, 768); d != 0 {
			t.Fatal(n, d)
		}
	}
	if d := p.admit(at, 0, 1); d != 50*time.Millisecond {
		t.Fatal("byte window ignored or extra idle credit", d)
	}
	at = at.Add(time.Hour)
	for range 8 {
		if d := p.admit(at, 0, 20); d != 0 {
			t.Fatal(d)
		}
	}
	if d := p.admit(at.Add(time.Hour), 0, 100); d <= 0 {
		t.Fatal("same tick burst")
	}
	at = at.Add(time.Hour)
	if d := p.admit(at, 1, 100); d != 0 {
		t.Fatal(d)
	}
	if d := p.admit(at, 2, 12319); d != 50*time.Millisecond {
		t.Fatal("oversize needs its own window", d)
	}
	at = at.Add(50 * time.Millisecond)
	if d := p.admit(at, 3, 12319); d != 0 {
		t.Fatal(d)
	}
	if d := p.admit(at.Add(120*time.Millisecond), 4, 30); d != 30*time.Millisecond {
		t.Fatal("missing debt", d)
	}
	if d := p.admit(at.Add(150*time.Millisecond), 5, 30); d != 0 {
		t.Fatal(d)
	}
}

type terrainProbe struct {
	t                                                                    *testing.T
	source                                                               world.WorldSource
	frames                                                               []proto.CellSnapshot
	shops                                                                []proto.ShopList
	now                                                                  time.Time
	start                                                                time.Time
	chunks, bytes, burst, maxBurst, maxBytes, burstBytes, fail, attempts int
	last                                                                 time.Time
}

func (p *terrainProbe) record() error {
	p.attempts++
	if p.attempts == p.fail {
		return context.DeadlineExceeded
	}
	return nil
}
func (p *terrainProbe) CellSnapshot(f proto.CellSnapshot) error {
	if p.chunks != 0 {
		p.t.Fatal("late cell")
	}
	p.frames = append(p.frames, f)
	return p.record()
}
func (p *terrainProbe) ShopList(m proto.ShopList) error {
	if len(p.frames) == 0 || p.chunks != 0 {
		p.t.Fatal("wrong listing order")
	}
	p.shops = append(p.shops, m)
	return p.record()
}
func (p *terrainProbe) ChunkFragment(m proto.ChunkFragment) error {
	if m.FragIdx != 0 || m.FragCount != 1 || m.Cell != p.frames[p.chunks/4].Cell || m.ChunkIdx != uint32(p.chunks%4) {
		p.t.Fatal("fragment order", m)
	}
	data, err := world.DecodeChunk(m.Bytes)
	expected, ok := p.source.Chunk(world.CellCoord(m.Cell), m.ChunkIdx)
	if err != nil || !ok || data != expected {
		p.t.Fatal("bad chunk", m.Cell, m.ChunkIdx, err)
	}
	if p.last != p.now {
		p.burst, p.burstBytes = 0, 0
		p.last = p.now
	}
	p.chunks++
	p.burst++
	b := 30 + len(m.Bytes)
	p.bytes += b
	p.burstBytes += b
	p.maxBytes = max(p.maxBytes, p.burstBytes)
	p.maxBurst = max(p.maxBurst, p.burst)
	return p.record()
}

func TestPacedTerrainThroughBaselineSink(t *testing.T) {
	for _, info := range []world.Info{{Mode: world.ModeClassic, Version: 1}, {Mode: world.ModeProcedural, Version: 1, Seed: math.MaxUint64}} {
		w, err := world.Load("../../world.toml", "../../seed/world", info)
		if err != nil {
			t.Fatal(err)
		}
		reg, _ := NewWorldPresenceRegistry(testPolicy(), w)
		index := NewPresentationIndex()
		if err = index.Put(EntityPresentation{EntityID: 400, Kind: 3, Proto: 100}); err != nil {
			t.Fatal(err)
		}
		for _, fail := range []int{0, 1, 50, 53} {
			if info.Mode == world.ModeProcedural && fail > 50 {
				continue
			}
			b, err := reg.prepareBaseline(entryPreview(), index, nil)
			if err != nil {
				t.Fatal(err)
			}
			b.shops = []proto.ShopList{{Vendor: 2}}
			start := time.Unix(100, 0)
			p := &terrainProbe{t: t, source: w, start: start, now: start, fail: fail}
			stream, err := NewTerrainStream(w, func() uint32 { return uint32(p.now.Sub(start) / (50 * time.Millisecond)) })
			if err != nil {
				t.Fatal(err)
			}
			stream.now = func() time.Time { return p.now }
			stream.wait = func(ctx context.Context, d time.Duration) error {
				if d <= 0 {
					t.Fatal("spin")
				}
				p.now = p.now.Add(d)
				return ctx.Err()
			}
			err = stream.sendBaseline(t.Context(), b, p)
			if fail != 0 {
				if !errors.Is(err, context.DeadlineExceeded) || p.attempts != fail {
					t.Fatal(fail, p.attempts, err)
				}
				continue
			}
			if err != nil || len(p.frames) != 49 || len(p.shops) != 1 {
				t.Fatal(err, len(p.frames), len(p.shops))
			}
			if info.Mode == world.ModeProcedural {
				if p.chunks != 0 || p.now != start {
					t.Fatal("procedural sent or waited for terrain")
				}
			} else {
				if p.chunks != 196 || p.maxBurst > 8 || p.maxBytes > 6144 || p.now.Sub(start) < 1200*time.Millisecond {
					t.Fatal(p.chunks, p.maxBurst, p.maxBytes, p.now.Sub(start))
				}
				t.Logf("Saltwind terrain %d frames, %d bytes in %s, peak window %d bytes and %d frames", p.chunks, p.bytes, p.now.Sub(start), p.maxBytes, p.maxBurst)
			}
		}
	}
}

func TestPacingStopsOnCancellation(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewTerrainStream(w, func() uint32 { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	b := &entryBaseline{frames: make([]proto.CellSnapshot, 4)}
	p := &terrainProbe{t: t, source: w}
	ctx, cancel := context.WithCancel(t.Context())
	s.wait = func(c context.Context, d time.Duration) error { cancel(); return waitTerrain(c, d) }
	defer cancel()
	if err = s.sendBaseline(ctx, b, p); !errors.Is(err, context.Canceled) || p.chunks > 8 || p.chunks == 0 {
		t.Fatal(p.chunks, err)
	}
}
