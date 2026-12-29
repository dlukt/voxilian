package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestNorthGateMatchesGodot(t *testing.T) {
	const root = "../../../../"
	const path = root + "worldbuilding/north_gate.json"
	var runtime, walk bytes.Buffer
	if err := run(backend, path, "runtime", &runtime); err != nil {
		t.Fatal(err)
	}
	if err := run(backend, path, "play", &walk); err != nil {
		t.Fatal(err)
	}
	var r runtimeSnapshot
	var p playtest
	if err := json.Unmarshal(runtime.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(walk.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.Format != 1 || r.WorldVersion != p.Version || r.Mode != "classic" ||
		r.Draft != "north_gate.json" || r.DraftHash != fmt.Sprintf("%x", sha1.Sum(source)) ||
		!slices.Equal(r.Min, []int{-576, -1, -256}) || !slices.Equal(r.Max, []int{576, 15, 256}) ||
		len(r.Materials) != 32 || r.Materials[0] != "air" || r.Materials[9] != "planks" ||
		strings.Contains(runtime.String(), `"note"`) {
		t.Fatal("wrong runtime identity, bounds, materials or editor data")
	}
	config, err := os.ReadFile(root + "unreal/Config/DefaultGame.ini")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), fmt.Sprintf("[Voxilian.NorthGate]\nSnapshotHash=%x\n", sha1.Sum(runtime.Bytes()))) {
		t.Fatal("stale North Gate snapshot pin, review changes and run bash tools/world_editor.sh runtime --update")
	}
	if r.WorldFiles["world.toml"] == "" || r.WorldFiles["seed/world/atlas.toml"] == "" || r.WorldFiles["seed/world/saltwind.toml"] == "" {
		t.Fatal("missing source versions")
	}
	for file, hash := range r.WorldFiles {
		data, err := os.ReadFile(backend + "/" + file)
		if err != nil || fmt.Sprintf("%x", sha1.Sum(data)) != hash {
			t.Fatalf("wrong source revision for %q", file)
		}
	}

	// Expand the merged Unreal boxes, then independently compare every
	// material (including air) to the RLE bytes handed to Godot.
	width, depth := r.Max[0]-r.Min[0], r.Max[2]-r.Min[2]
	voxels := make([]world.Material, width*depth*(r.Max[1]-r.Min[1]))
	index := func(x, y, z int) int {
		return x - r.Min[0] + width*(z-r.Min[2]+depth*(y-r.Min[1]))
	}
	for _, b := range r.Boxes {
		if b[0] <= 0 || b[0] >= len(r.Materials) {
			t.Fatal("invalid material", b)
		}
		for i := range 3 {
			if b[i+1] < r.Min[i] || b[i+4] > r.Max[i] || b[i+1] >= b[i+4] {
				t.Fatal("invalid box", b)
			}
		}
		for y := b[2]; y < b[5]; y++ {
			for z := b[3]; z < b[6]; z++ {
				for x := b[1]; x < b[4]; x++ {
					i := index(x, y, z)
					if voxels[i] != world.MatAir {
						t.Fatal("overlap", b)
					}
					voxels[i] = world.Material(b[0])
				}
			}
		}
	}
	const n = world.ChunkEdgeVoxels
	seen := map[world.CellCoord]bool{}
	for _, c := range p.Cells {
		cell := world.CellCoord{X: c.X, Z: c.Z}
		if seen[cell] {
			t.Fatal("duplicate cell", cell)
		}
		seen[cell] = true
		for i, data := range c.Chunks {
			chunk, err := world.DecodeChunk(data)
			if err != nil {
				t.Fatal(err)
			}
			origin, _ := world.ChunkOrigin(cell, uint32(i))
			for j, want := range chunk {
				x, y, z := int(origin.X)+j%n, int(origin.Y)+j/(n*n), int(origin.Z)+j/n%n
				if got := voxels[index(x, y, z)]; got != want {
					t.Fatalf("at (%d,%d,%d) Unreal %d, Godot %d", x, y, z, got, want)
				}
			}
		}
	}
	if len(seen)*world.ChunksPerCell*world.VoxelsPerChunk != len(voxels) {
		t.Fatal("incomplete coverage")
	}
}

func TestRuntimeNeedsCheckedDraft(t *testing.T) {
	blocked := draftFile(t, `{"format":1,"world_version":1,"pins":[],"brushes":[
		{"name":"Spawn","material":"stone","min":[0,0,0],"max":[1,1,1]}]}`)
	for _, path := range []string{"", blocked} {
		var out bytes.Buffer
		if err := run(backend, path, "runtime", &out); err == nil || out.Len() != 0 {
			t.Fatal("exported missing or invalid runtime draft")
		}
	}
}
