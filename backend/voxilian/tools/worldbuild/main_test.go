package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

const backend = "../.."

func draftFile(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.json")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPreviewMatchesAllServerVoxels(t *testing.T) {
	var buf bytes.Buffer
	if err := run(backend, "", "preview", &buf); err != nil {
		t.Fatal(err)
	}
	var s snapshot
	if err := json.Unmarshal(buf.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Materials) != 32 || s.Materials[0] != "air" || s.Materials[8] != "water" || len(s.Regions) != 19 || len(s.Markers) < 22 {
		t.Fatal("incomplete preview metadata")
	}
	w, err := world.LoadClassic(backend+"/world.toml", backend+"/seed/world")
	if err != nil {
		t.Fatal(err)
	}
	// Reconstruct each chunk independently via the server's signed voxel
	// indexing. A missing gate cut, overlapping boxes or a flipped axis fails.
	type key struct {
		cell world.CellCoord
		idx  uint32
	}
	chunks := map[key]*world.Chunk{}
	for _, b := range s.Boxes {
		if b[0] <= 0 || b[0] >= len(s.Materials) {
			t.Fatal("bad material", b)
		}
		for x := b[1]; x < b[4]; x++ {
			for y := b[2]; y < b[5]; y++ {
				for z := b[3]; z < b[6]; z++ {
					cell, idx, n, ok := world.VoxelAt(world.Vec3{X: float64(x), Y: float64(y), Z: float64(z)})
					k := key{cell, idx}
					if chunks[k] == nil {
						chunks[k] = new(world.Chunk)
					}
					if !ok || chunks[k][n] != world.MatAir {
						t.Fatal("overlap or invalid box", b)
					}
					chunks[k][n] = world.Material(b[0])
				}
			}
		}
	}
	if len(chunks) != 36*16*world.ChunksPerCell {
		t.Fatalf("got %d chunks", len(chunks))
	}
	for k, chunk := range chunks {
		if original, ok := w.Chunk(k.cell, k.idx); !ok || original != *chunk {
			t.Fatal("geometry differs at", k)
		}
	}
}

func TestDraftLayerAndCarving(t *testing.T) {
	base := backend + "/seed/world/atlas.toml"
	before, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	path := draftFile(t, `{"format":1,"world_version":1,"brushes":[
		{"name":"Wall","material":"stone","min":[-9,0,-38],"max":[-6,5,-37]},
		{"name":"Door","material":"air","min":[-8,0,-38],"max":[-7,3,-37]}],
		"pins":[{"name":"Weg","position":[-8,0,-38],"note":"Fußweg am Tor"}]}`)
	var buf bytes.Buffer
	if err := run(backend, path, "layer", &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(buf.String(), "[brush.b0000]\nmaterial = \"stone\"") ||
		!strings.Contains(buf.String(), "[brush.b0001]\nmaterial = \"air\"") || strings.Contains(buf.String(), "Weg") {
		t.Fatal("bad TOML layer", buf.String())
	}
	buf.Reset()
	if err := run(backend, path, "preview", &buf); err != nil {
		t.Fatal(err)
	}
	var s snapshot
	if err := json.Unmarshal(buf.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 5; y++ {
		for x := -9; x < -6; x++ {
			got := "air"
			for _, b := range s.Boxes {
				if b[1] <= x && x < b[4] && b[2] <= y && y < b[5] && b[3] <= -38 && -38 < b[6] {
					got = s.Materials[b[0]]
				}
			}
			if (got == "air") != (x == -8 && y < 3) || got != "air" && got != "stone" {
				t.Fatal(x, y, got)
			}
		}
	}
	if after, err := os.ReadFile(base); err != nil || !bytes.Equal(after, before) {
		t.Fatal("modified published atlas")
	}
}

func TestRejectedDraft(t *testing.T) {
	for name, fields := range map[string]string{
		"air floor":    `"air","min":[0,-1,0],"max":[1,1,1]`,
		"world edge":   `"slate","min":[575,0,0],"max":[577,1,1]`,
		"invalid name": `"quartz","min":[1,0,0],"max":[2,1,1]`,
		"empty bound":  `"slate","min":[0,0,0],"max":[0,1,1]`,
		"spawn":        `"stone","min":[0,0,0],"max":[1,1,1]`,
		"portal":       `"stone","min":[-88,0,-2],"max":[-87,1,-1]`,
		"blocked shop": `"stone","min":[2,0,1],"max":[3,1,2]`,
		"sealed town": `"stone","min":[-25,0,-25],"max":[25,1,-24]},
			{"name":"W","material":"stone","min":[-25,0,-25],"max":[-24,1,25]},
			{"name":"E","material":"stone","min":[24,0,-25],"max":[25,1,25]},
			{"name":"S","material":"stone","min":[-25,0,24],"max":[25,1,25]`,
	} {
		t.Run(name, func(t *testing.T) {
			path := draftFile(t, fmt.Sprintf(`{"format":1,"world_version":1,"pins":[],"brushes":[{"name":"Test","material":%s}]}`, fields))
			var buf bytes.Buffer
			err := run(backend, path, "layer", &buf)
			if err == nil || buf.Len() != 0 {
				t.Fatal("exported an invalid draft", err)
			}
			if name == "sealed town" && !strings.Contains(err.Error(), "unreachable site") {
				t.Fatal("expected a reachability error", err)
			}
		})
	}
	for _, data := range []string{
		`{}`, `{"format":1,"world_version":1,"pins":[],"brushes":[],"unknown":true}`,
		`{"format":1,"world_version":1,"pins":[],"brushes":[]}{}`,
		`{"format":1,"world_version":2,"pins":[],"brushes":[]}`,
	} {
		if _, err := readDraft(draftFile(t, data)); err == nil {
			t.Error("accepted", data)
		}
	}
}

func TestGodotSnapshot(t *testing.T) {
	path := draftFile(t, `{"format":1,"world_version":1,
		"brushes":[{"name":"Wall","material":"stone","min":[-9,0,-38],"max":[-6,5,-37]}],
		"pins":[{"name":"Tor","position":[-8,0,-38],"note":"draft only"}]}`)
	var buf bytes.Buffer
	if err := run(backend, path, "play", &buf); err != nil {
		t.Fatal(err)
	}
	var p playtest
	if err := json.Unmarshal(buf.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Cells) != 576 || p.Version != world.Version || len(p.Portals) != 3 || len(p.Pins) != 1 ||
		p.Pins[0].Name != "Tor" || strings.Contains(buf.String(), "draft only") {
		t.Fatal("incomplete or unexpected playtest data")
	}
	at, idx, offset, _ := world.VoxelAt(world.Vec3{X: -8, Z: -38})
	seen := map[world.CellCoord]bool{}
	for _, c := range p.Cells {
		pos := world.CellCoord{X: c.X, Z: c.Z}
		if seen[pos] {
			t.Fatal("duplicate cell")
		}
		seen[pos] = true
		for i, data := range c.Chunks {
			chunk, err := world.DecodeChunk(data)
			if err != nil {
				t.Fatal(err)
			}
			if pos == at && uint32(i) == idx && chunk[offset] != world.MatStone {
				t.Fatal("draft missing in test client")
			}
		}
	}
	if !seen[at] {
		t.Fatal("missing cell")
	}
}

func TestReliefStaysInDraft(t *testing.T) {
	var a atlas
	a.Atlas.Min, a.Atlas.Max = []int{-576, -1, -256}, []int{576, 15, 256}
	for _, tc := range []struct {
		x, radius, rise int
		accepted        bool
	}{
		{-220, 0, 0, true}, // ordinary vault note
		{-192, 1, -64, true},
		{415, 192, 64, true},
		{-193, 5, 1, false},
		{416, 5, 1, false},
		{0, -1, 0, false},
		{0, 193, 1, false},
		{0, 0, 1, false},
		{0, 5, -65, false},
		{0, 5, 65, false},
	} {
		d := draft{Pins: []pin{{Name: "Hill", Position: []int{tc.x, 0, 0}, Radius: tc.radius, Rise: tc.rise}}}
		layer, err := d.layer(a, nil)
		if (err == nil) != tc.accepted || len(layer) != 0 {
			t.Errorf("%+v: expected validation result and no server layer, got %q %v", tc, layer, err)
		}
	}
}
