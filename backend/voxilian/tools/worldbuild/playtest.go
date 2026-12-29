package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

// Feed the test client the same canonical RLE it receives in classic mode.
// Cells are keyed explicitly so negative coordinates need no special case.
type playCell struct {
	X      int32                       `json:"x"`
	Z      int32                       `json:"z"`
	Chunks [world.ChunksPerCell][]byte `json:"chunks"`
}

type playtest struct {
	Version uint32     `json:"world_version"`
	Home    []int      `json:"home"`
	Pins    []marker   `json:"pins"`
	Portals []region   `json:"portals"`
	Cells   []playCell `json:"cells"`
}

func writePlaytest(out io.Writer, w world.WorldSource, a atlas, d draft) error {
	p := playtest{Version: world.Version, Home: xyz(w.Landmarks().Home), Pins: []marker{}}
	for _, pin := range d.Pins {
		p.Pins = append(p.Pins, marker{"pin", pin.Name, pin.Position, 0})
	}
	for _, id := range slices.Sorted(maps.Keys(a.Portal)) {
		gate := a.Portal[id]
		p.Portals = append(p.Portals, region{Kind: "portal", Name: id, Min: gate.Min, Max: gate.Max, Destination: gate.Destination})
	}
	const cell = world.CellSizeMeters
	for x := a.Atlas.Min[0]; x < a.Atlas.Max[0]; x += cell {
		for z := a.Atlas.Min[2]; z < a.Atlas.Max[2]; z += cell {
			item := playCell{X: int32(x / cell), Z: int32(z / cell)}
			for index := range uint32(world.ChunksPerCell) {
				chunk, ok := w.Chunk(world.CellCoord{X: item.X, Z: item.Z}, index)
				if !ok {
					return fmt.Errorf("missing terrain at %d, %d", x, z)
				}
				encoded, err := world.EncodeChunk(chunk)
				if err != nil {
					return err
				}
				item.Chunks[index] = encoded
			}
			p.Cells = append(p.Cells, item)
		}
	}
	return json.NewEncoder(out).Encode(p)
}
