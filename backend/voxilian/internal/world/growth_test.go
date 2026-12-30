package world

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestProceduralWholeMap(t *testing.T) {
	build := func(seed uint64) WorldSource {
		t.Helper()
		info := Info{Mode: ModeProcedural, Version: 1, Seed: seed}
		w, err := Load("../../world.toml", "../../seed/world", info)
		if err != nil {
			t.Fatal(err)
		}
		if w.Info() != info {
			t.Fatal(w.Info())
		}
		if err = w.ValidateRelease(); err != nil {
			t.Fatal(err)
		}
		return w
	}
	a, b, lo, hi := build(0), build(0), build(1), build(1<<63)
	var chunks, changedLo, changedHi int
	for x := -18; x < 18; x++ {
		for z := -8; z < 8; z++ {
			c := CellCoord{int32(x), int32(z)}
			for i := range uint32(ChunksPerCell) {
				ca, ok := a.Chunk(c, i)
				cb, bok := b.Chunk(c, i)
				if !ok || !bok || ca != cb {
					t.Fatalf("non-deterministic %v, chunk %d", c, i)
				}
				chunks++
				cl, _ := lo.Chunk(c, i)
				ch, _ := hi.Chunk(c, i)
				if ca != cl {
					changedLo++
				}
				if ca != ch {
					changedHi++
				}
				if (ca != cl || ca != ch) && a.InteriorAt(c) != 0 {
					t.Fatal("interior changed", c)
				}
			}
		}
	}
	if chunks != 2304 || changedLo < 200 || changedHi < 200 {
		t.Fatal(chunks, changedLo, changedHi)
	}
	t.Logf("verified %d chunks, changed %d with bit 0 and %d with bit 63", chunks, changedLo, changedHi)
}

func TestWorldLoadRejectsUnknownDescriptors(t *testing.T) {
	for _, info := range []Info{{}, {Version: 2}, {Mode: 2, Version: 1}, {Mode: 0, Version: 1, Seed: 7}, {Mode: 1, Version: 2}} {
		w, err := Load("../../world.toml", "../../seed/world", info)
		if w != nil || !errors.Is(err, ErrInvalidWorld) {
			t.Fatal(info, w, err)
		}
	}
}

func TestProceduralRejectsBadReserves(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../seed/world")); err != nil {
		t.Fatal(err)
	}
	info := Info{Mode: ModeProcedural, Version: 1, Seed: math.MaxUint64}
	for _, bad := range []string{"[]", "[[1,2]]", "[[1,2,3,4]]", "[[1,2,-1]]", "[[1,2,65]]", "[[1,2,3],[1,2,3]]", "[[500,0,4]]", "[[0,256,1]]", "[[0,250,10]]", "[[9223372036854775807,0,3]]", "[[1,2,3]]\nother=1"} {
		if err := os.WriteFile(filepath.Join(dir, "growth.toml"), []byte("[growth]\nversion=1\nencounters="+bad+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if w, err := Load("../../world.toml", dir, info); w != nil || !errors.Is(err, ErrInvalidWorld) {
			t.Fatal(bad, err)
		}
	}
}

func TestGeneratedCollisionAndProtectedBorders(t *testing.T) {
	a, err := LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Load("../../world.toml", "../../seed/world", Info{Mode: ModeProcedural, Version: 1, Seed: math.MaxUint64})
	if err != nil {
		t.Fatal(err)
	}
	// An outer row of a valid view can extend past the published atlas.
	for _, c := range []CellCoord{{-19, 0}, {18, 0}, {0, 8}, {0, -9}, {math.MinInt32, math.MaxInt32}} {
		for _, source := range []WorldSource{a, b} {
			for i := range uint32(ChunksPerCell) {
				chunk, ok := source.Chunk(c, i)
				if !ok {
					t.Fatal("missing boundary", c, i)
				}
				for _, m := range chunk {
					if m != MatStone {
						t.Fatal("atlas exterior", c, i, m)
					}
				}
			}
		}
	}
	var changes int
	for x := -18; x < 18; x++ {
		for z := -8; z < 8; z++ {
			cell := CellCoord{int32(x), int32(z)}
			if a.InteriorAt(cell) != b.InteriorAt(cell) {
				t.Fatal(cell)
			}
			for i := range uint32(ChunksPerCell) {
				origin, _ := ChunkOrigin(cell, i)
				c, _ := a.Chunk(cell, i)
				g, _ := b.Chunk(cell, i)
				for j, m := range g {
					p := Vec3{X: origin.X + float64(j%16) + 0.25, Y: origin.Y + float64(j/256), Z: origin.Z + float64(j/16%16) + 0.75}
					if b.SolidAt(p) != (m != MatAir) {
						t.Fatal("collision mismatch", p, m)
					}
					if p.Y != 0 {
						continue
					}
					da, pa := a.PortalAt(p)
					db, pb := b.PortalAt(p)
					if a.VolumeFlagsAt(p) != b.VolumeFlagsAt(p) || a.IslandAt(p) != b.IslandAt(p) || pa != pb || da != db {
						t.Fatal("metadata mismatch", p)
					}
					if m != c[j] {
						changes++
						u, v := j%8, j/16%8
						if a.VolumeFlagsAt(p) != 0 || pa || u == 0 || u == 7 || v == 0 || v == 7 || c[j] != MatAir || c[j-256] != MatGrass {
							t.Fatal("blocked protected route", p, m)
						}
					}
				}
			}
		}
	}
	if changes < 1000 {
		t.Fatal("too few generated obstacles", changes)
	}
}
