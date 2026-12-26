package world

import (
	"bytes"
	"flag"
	"fmt"
	"math"
	"os"
	"testing"
)

var updateVectors = flag.Bool("update-world-vectors", false, "write procedural Godot fixtures after an intentional world revision")

func TestGeneratedGodotFixtures(t *testing.T) {
	// Low and high unsigned words avoid any text-format precision loss.
	type sample struct {
		x, z int32
		i    uint32
	}
	points := []sample{
		{-5, -4, 1}, {-3, 4, 0}, {4, 2, 3}, {7, 4, 0}, {11, 1, 1},
		{9, -4, 0}, {-7, 0, 0}, {2, -3, 3}, {1, -1, 2}, {-3, 0, 0},
		{-2, -2, 2}, {0, 0, 0}, {0, -6, 3}, {6, 5, 0}, {-4, 5, 0},
		{2, -6, 2}, {3, -7, 3}, {-3, -5, 2}, {-4, 2, 3}, {-2, 6, 2}, {8, 4, 2}, {8, 6, 0},
	}
	var out bytes.Buffer
	seeds := []uint64{0, 1 << 63, 0xdeadbeef01020304, math.MaxUint64}
	for n, seed := range seeds {
		w, err := Load("../../world.toml", "../../seed/world", Info{Mode: ModeProcedural, Version: 1, Seed: seed})
		if err != nil {
			t.Fatal(err)
		}
		for i, p := range points {
			chunk, ok := w.Chunk(CellCoord{p.x, p.z}, p.i)
			if !ok {
				t.Fatal(p)
			}
			data, err := EncodeChunk(chunk)
			if err != nil {
				t.Fatal(err)
			}
			if out.Len() > 0 {
				out.WriteByte('\n')
			}
			fmt.Fprintf(&out, "[vector.s%d_%02d]\nseed = [%d, %d]\nchunk = [%d, %d, %d]\nbytes = \"%x\"\n", n, i, uint32(seed), uint32(seed>>32), p.x, p.z, p.i, data)
		}
	}
	const path = "../../../../testdata/world/procedural.toml"
	if *updateVectors {
		if err := os.WriteFile(path, out.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, out.Bytes()) {
		t.Fatal("generated terrain differs from the Godot corpus, review the version before regenerating")
	}
}
