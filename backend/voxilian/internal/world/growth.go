package world

import (
	"fmt"
	"maps"
	"path/filepath"
)

const tileSide = 8

type tile struct{ x, z int }

func tileAt(x, z int) tile {
	return tile{x &^ (tileSide - 1), z &^ (tileSide - 1)}
}

type growthSpec struct {
	Growth struct {
		Version    uint32  `toml:"version"`
		Encounters [][]int `toml:"encounters"`
	} `toml:"growth"`
}

// Build the mask once. Each tile is wholly in one chunk and district.
// Bound coordinates before integer offset arithmetic on file values.
func (w *atlas) protectedTiles(dir string) (map[tile]bool, error) {
	var spec growthSpec
	if err := readWorldFile(filepath.Join(dir, "growth.toml"), &spec); err != nil {
		return nil, err
	}
	g := spec.Growth
	if g.Version != Version || len(g.Encounters) == 0 || len(g.Encounters) > 512 {
		return nil, fmt.Errorf("%w: growth header", ErrInvalidWorld)
	}
	w.protected = make(map[Encounter]bool)
	reserved := make(map[tile]bool)
	for i, d := range g.Encounters {
		if len(d) != 3 || d[2] < 0 || d[2] > 64 {
			return nil, fmt.Errorf("%w: encounter %d", ErrInvalidWorld, i)
		}
		area := Encounter{Center: Vec3{X: float64(d[0]), Z: float64(d[1])}, Radius: d[2]}
		if !w.bounds.Contains(area.Center) || w.protected[area] {
			return nil, fmt.Errorf("%w: invalid or duplicate encounter %d", ErrInvalidWorld, i)
		}
		w.protected[area] = true
		x, z, r := d[0], d[1], d[2]
		start := tileAt(x-r, z-r)
		for a := start.x; a <= x+r; a += tileSide {
			for b := start.z; b <= z+r; b += tileSide {
				c := w.cellAt(Vec3{X: float64(a), Z: float64(b)})
				if c == nil || c.district != 0 {
					return nil, fmt.Errorf("%w: encounter %d outside surface", ErrInvalidWorld, i)
				}
				reserved[tile{a, b}] = true
			}
		}
	}
	protect := func(p Vec3) { reserved[tileAt(int(p.X), int(p.Z))] = true }
	for _, n := range w.landmarks.Nodes {
		protect(n.Position)
	}
	for _, s := range w.landmarks.Sites {
		protect(s.Position)
	}
	for _, cell := range w.cells {
		for _, gate := range cell.portals {
			protect(gate.Destination)
		}
	}
	return reserved, nil
}

// ValidateEncounters compares the authored mask with the real surface
// population before any entity is published. Districts are fixed terrain.
func (w *atlas) ValidateEncounters(hostile []Encounter) error {
	if w.info.Mode != ModeProcedural {
		return nil
	}
	wanted := make(map[Encounter]bool)
	for _, area := range hostile {
		cell := w.cellAt(area.Center)
		if cell == nil {
			return fmt.Errorf("%w: encounter outside map at %v", ErrInvalidWorld, area.Center)
		}
		if cell.district == 0 {
			wanted[area] = true
		}
	}
	if !maps.Equal(wanted, w.protected) {
		return fmt.Errorf("%w: catalog and growth encounters differ", ErrInvalidWorld)
	}
	return nil
}

func (w *atlas) grow(dir string) error {
	reserved, err := w.protectedTiles(dir)
	if err != nil {
		return err
	}
	rng := newTerrainRoll(w.info.Seed)
	accents := [...]Material{MatMoss, MatSoil, MatGravel, MatSand}
	for cell, region := range w.cells {
		if region.district != 0 {
			continue
		}
		accent := accents[rng.draw(int(cell.X), int(cell.Z), 0x243f6a88)&3]
		for i := range region.chunks {
			origin, _ := ChunkOrigin(cell, uint32(i))
			for z := 0; z < ChunkEdgeVoxels; z += tileSide {
				for x := 0; x < ChunkEdgeVoxels; x += tileSide {
					a, b := int(origin.X)+x, int(origin.Z)+z
					if reserved[tile{a, b}] {
						continue
					}
					part := growthTile{&region.chunks[i], x + ChunkEdgeVoxels*z}
					if part.open(w, a, b) {
						part.generate(rng.draw(a, b, 0), accent)
					}
				}
			}
		}
	}
	return nil
}

// All operations wrap at 32 bits. See §4.5 for the unsigned-word
// formula and signed 64-bit implementation in the Godot fixture.
type terrainRoll uint32

func mixWord(x uint32) uint32 {
	for range 2 {
		x = (x ^ (x >> 16)) * 0x045d9f3b
	}
	return x ^ (x >> 16)
}

func newTerrainRoll(seed uint64) terrainRoll {
	return terrainRoll(mixWord(mixWord(uint32(seed)^0x9e3779b9) ^ uint32(seed>>32)))
}

func (r terrainRoll) draw(x, z int, s uint32) uint32 {
	return mixWord(mixWord(uint32(r)^s^uint32(x)) ^ uint32(z))
}

type growthTile struct {
	chunk  *Chunk
	offset int
}

func (g growthTile) open(w *atlas, a, b int) bool {
	const side = ChunkEdgeVoxels
	for z := range tileSide {
		for x := range tileSide {
			index := g.offset + x + side*z
			if g.chunk[index] != MatGrass {
				return false
			}
			for h := 1; h < side; h++ {
				if g.chunk[index+h*side*side] != MatAir {
					return false
				}
			}
			p := Vec3{X: float64(a + x), Z: float64(b + z)}
			if w.VolumeFlagsAt(p) != 0 {
				return false
			}
			if _, ok := w.PortalAt(p); ok {
				return false
			}
		}
	}
	return true
}

func (g growthTile) generate(r uint32, accent Material) {
	const side = ChunkEdgeVoxels
	center := g.offset + 3 + int(r>>3&1) + (3+int(r>>4&1))*side
	h := 4 + int(r>>5&3)
	paint := func(lo, hi, y0, y1 int, round bool, m Material) {
		for z := lo; z <= hi; z++ {
			for x := lo; x <= hi; x++ {
				if round && (x == lo || x == hi) && (z == lo || z == hi) {
					continue
				}
				for y := y0; y < y1; y++ {
					g.chunk[center+x+z*side+(y-FloorY)*side*side] = m
				}
			}
		}
	}
	paint(-2, 2, -1, 0, true, accent)
	switch r & 7 {
	case 3, 4:
		paint(-2, 2, h-2, h, true, MatLeaves)
		paint(-1, 1, h, h+2, false, MatLeaves)
		paint(0, 0, 0, h, false, MatTimber)
	case 5:
		paint(-1, 1, 0, 1, false, MatSlate)
		paint(0, 0, 1, h, false, MatLimestone)
		paint(0, 0, h, h+1, false, MatCopper)
	case 6:
		paint(-1, 1, 0, 2, false, MatStone)
		paint(0, 1, 2, h-1, false, MatStone)
	case 7:
		paint(-1, 1, -1, 1, false, MatWater)
	}
}
