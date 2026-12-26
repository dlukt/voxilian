package world

import (
	"bytes"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
)

func TestChunkContract(t *testing.T) {
	for _, tc := range []struct {
		cell   CellCoord
		idx    uint32
		origin Vec3
	}{
		{CellCoord{-2, 3}, 3, Vec3{-48, -1, 112}},
		{CellCoord{-1, -1}, 0, Vec3{-32, -1, -32}},
		{CellCoord{1, 1}, 2, Vec3{32, -1, 48}},
		{CellCoord{math.MinInt32, math.MaxInt32}, 1, Vec3{-68719476720, -1, 68719476704}},
	} {
		got, ok := ChunkOrigin(tc.cell, tc.idx)
		if !ok || got != tc.origin {
			t.Fatal(got, ok)
		}
		c, i, j, ok := VoxelAt(got)
		if !ok || c != tc.cell || i != tc.idx || j != 0 {
			t.Fatal(c, i, j, ok)
		}
	}
	if _, ok := ChunkOrigin(CellCoord{}, 4); ok {
		t.Fatal("invalid index")
	}
	for _, p := range []Vec3{{0, -1.001, 0}, {0, 15, 0}, {0, math.NaN(), 0}, {math.Inf(1), 0, 1}, {68719476736, 0, 0}} {
		if _, _, _, ok := VoxelAt(p); ok {
			t.Fatal("invalid point", p)
		}
	}
	if c, i, j, ok := VoxelAt(Vec3{-math.SmallestNonzeroFloat64, 0, 0}); !ok || c != (CellCoord{-1, 0}) || i != 1 || j != 271 {
		t.Fatal("west of origin", c, i, j, ok)
	}
	c, i, j, ok := VoxelAt(Vec3{-.001, 14.999, -16.001})
	if !ok || c != (CellCoord{-1, -1}) || i != 1 || j != 4095 {
		t.Fatal(c, i, j, ok)
	}
	c, i, j, ok = VoxelAt(Vec3{-45.0, 0, 112})
	if !ok || c != (CellCoord{-2, 3}) || i != 3 || j != 259 {
		t.Fatal(c, i, j, ok)
	}
	raw, err := os.ReadFile("../../../../testdata/world/chunk_v1.hex")
	if err != nil {
		t.Fatal(err)
	}
	wire, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var chunk Chunk
	for j := range 256 {
		chunk[j] = MatGrass
	}
	chunk[259], chunk[260], chunk[511] = MatPlanks, MatPlanks, MatTimber
	code, err := EncodeChunk(chunk)
	if err != nil || !bytes.Equal(code, wire) {
		t.Fatalf("%x %v", code, err)
	}
	if got, err := DecodeChunk(wire); err != nil || got != chunk {
		t.Fatal("round-trip", err)
	}
	for n := range len(wire) {
		if _, err := DecodeChunk(wire[:n]); !errors.Is(err, ErrInvalidChunk) {
			t.Fatal(n, err)
		}
	}
}

func TestChunkLimits(t *testing.T) {
	var chunk Chunk
	for i := range chunk {
		chunk[i] = Material(i % int(materialCount))
	}
	code, err := EncodeChunk(chunk)
	if err != nil || len(code) != 12289 {
		t.Fatal(len(code), err)
	}
	if got, err := DecodeChunk(code); err != nil || got != chunk {
		t.Fatal(err)
	}
	chunk[4095] = materialCount
	if _, err := EncodeChunk(chunk); !errors.Is(err, ErrInvalidChunk) {
		t.Fatal(err)
	}
	for _, wire := range [][]byte{{}, {0, 0, 16, 1}, {1, 0, 0, 1}, {1, 1, 16, 1}, {1, 0, 16, 255}, {1, 0, 8, 2, 0, 8, 2}, {1, 0, 16, 0, 2}, {1, 0, 16, 0, 2, 0, 1}, append(code, 0, 0, 0)} {
		if got, err := DecodeChunk(wire); !errors.Is(err, ErrInvalidChunk) || got != (Chunk{}) {
			t.Fatal(len(wire), err)
		}
	}
}

func FuzzChunk(f *testing.F) {
	f.Add([]byte{1, 0, 16, 0})
	f.Add([]byte{1, 0, 8, 2, 0, 8, 3})
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := DecodeChunk(b)
		if err != nil {
			return
		}
		encoded, err := EncodeChunk(c)
		if err != nil || !bytes.Equal(b, encoded) {
			t.Fatal("non-canonical", err)
		}
	})
}
