package world

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
)

type boundsDef struct {
	Min []int `toml:"min"`
	Max []int `toml:"max"`
}

type atlasFile struct {
	Atlas struct {
		Version    uint32   `toml:"version"`
		Min        []int    `toml:"min"`
		Max        []int    `toml:"max"`
		Floor      string   `toml:"floor"`
		Layers     []string `toml:"layers"`
		Home       string   `toml:"home"`
		Underworld []int    `toml:"underworld"`
	} `toml:"atlas"`
	Volumes map[string]struct {
		Min   []int    `toml:"min"`
		Max   []int    `toml:"max"`
		Flags []string `toml:"flags"`
	} `toml:"volume"`
	Sites map[string]struct {
		Name     string `toml:"name"`
		Position []int  `toml:"position"`
	} `toml:"site"`
	Nodes map[string]struct {
		ID        uint16 `toml:"id"`
		Alignment int    `toml:"alignment"`
		Position  []int  `toml:"position"`
	} `toml:"node"`
	Portals   map[string]portalDef `toml:"portal"`
	Districts map[string]struct {
		ID  uint16 `toml:"id"`
		Min []int  `toml:"min"`
		Max []int  `toml:"max"`
	} `toml:"district"`
	Islands map[string]boundsDef `toml:"island"`
}

type taggedBox struct {
	Box
	flags VolumeFlags
}
type terrainCell struct {
	chunks   [ChunksPerCell]Chunk
	district uint16
	volumes  []taggedBox
	islands  []Box
	portals  []Portal
}
type atlas struct {
	info      Info
	bounds    Box
	landmarks Landmarks
	protected map[Encounter]bool
	cells     map[CellCoord]*terrainCell
}

// LoadClassic builds and validates the whole map off the owner.
// A startup failure never returns a partially usable source.
func LoadClassic(manifest, dir string) (WorldSource, error) {
	return Load(manifest, dir, Info{Mode: ModeClassic, Version: Version})
}

// Load constructs the exact descriptor sent in welcome. Both modes use
// a single backing store for collision, terrain and region queries.
func Load(manifest, dir string, info Info) (WorldSource, error) {
	if info.Version != Version || info.Mode > ModeProcedural || info.Mode == ModeClassic && info.Seed != 0 {
		return nil, fmt.Errorf("%w: unsupported descriptor %+v", ErrInvalidWorld, info)
	}
	if err := ValidateManifest(manifest); err != nil {
		return nil, err
	}
	var spec atlasFile
	if err := readWorldFile(filepath.Join(dir, "atlas.toml"), &spec); err != nil {
		return nil, err
	}
	a := spec.Atlas
	b, ok := box(a.Min, a.Max)
	floor := slices.Index(materialNames[:], a.Floor)
	if !ok || !b.aligned() || a.Version != Version || floor <= 0 || len(a.Layers) < 1 || len(a.Layers) > 32 {
		return nil, fmt.Errorf("%w: atlas header", ErrInvalidWorld)
	}
	cells := int64(b.Max.X-b.Min.X) / CellSizeMeters * (int64(b.Max.Z-b.Min.Z) / CellSizeMeters)
	if cells > 1024 {
		return nil, fmt.Errorf("%w: %d cells", ErrInvalidWorld, cells)
	}
	w := &atlas{info: info, bounds: b, cells: make(map[CellCoord]*terrainCell, cells)}
	for c := range b.cells {
		v := new(terrainCell)
		for i := range v.chunks {
			for j := range ChunkEdgeVoxels * ChunkEdgeVoxels {
				v.chunks[i][j] = Material(floor)
			}
		}
		w.cells[c] = v
	}
	if err := w.paint(dir, a.Layers); err != nil {
		return nil, err
	}
	if err := w.regions(&spec); err != nil {
		return nil, err
	}
	if err := w.installLandmarks(&spec); err != nil {
		return nil, err
	}
	if info.Mode == ModeProcedural {
		if err := w.grow(dir); err != nil {
			return nil, err
		}
	}
	return w, nil
}
func (b Box) aligned() bool {
	return b.Min.Y == FloorY && b.Max.Y == FloorY+ChunkEdgeVoxels && int(b.Min.X)%CellSizeMeters == 0 && int(b.Min.Z)%CellSizeMeters == 0 && int(b.Max.X)%CellSizeMeters == 0 && int(b.Max.Z)%CellSizeMeters == 0
}

// cells visits a whole-metre brush in the canonical X then Z order.
func (b Box) cells(yield func(CellCoord) bool) {
	lo, _ := CellForPosition(b.Min)
	hi, _ := CellForPosition(Vec3{X: b.Max.X - 1, Z: b.Max.Z - 1})
	for x := lo.X; x <= hi.X; x++ {
		for z := lo.Z; z <= hi.Z; z++ {
			if !yield(CellCoord{x, z}) {
				return
			}
		}
	}
}

func (w *atlas) Info() Info { return w.info }
func (w *atlas) Landmarks() Landmarks {
	out := w.landmarks
	out.Nodes = slices.Clone(out.Nodes)
	out.Sites = slices.Clone(out.Sites)
	return out
}
func (w *atlas) InteriorAt(c CellCoord) uint16 {
	if cell := w.cells[c]; cell != nil {
		return cell.district
	}
	return 0
}
func (w *atlas) Chunk(c CellCoord, index uint32) (Chunk, bool) {
	if index >= ChunksPerCell {
		return Chunk{}, false
	}
	if cell := w.cells[c]; cell != nil {
		return cell.chunks[index], true
	}
	var rock Chunk
	for i := range rock {
		rock[i] = MatStone
	}
	return rock, true
}
func (w *atlas) SolidAt(p Vec3) bool {
	c, i, j, ok := VoxelAt(p)
	if !ok {
		return true
	}
	cell := w.cells[c]
	return cell == nil || cell.chunks[i][j] != MatAir
}
func (w *atlas) cellAt(p Vec3) *terrainCell {
	if !w.bounds.Contains(p) {
		return nil
	}
	c, _ := CellForPosition(p)
	return w.cells[c]
}
func (w *atlas) VolumeFlagsAt(p Vec3) VolumeFlags {
	cell := w.cellAt(p)
	if cell == nil {
		return VolumeNone
	}
	var result VolumeFlags
	if cell.district != 0 {
		result |= Interior
	}
	for _, v := range cell.volumes {
		if v.Contains(p) {
			result |= v.flags
		}
	}
	return result
}
func (w *atlas) IslandAt(p Vec3) bool {
	if cell := w.cellAt(p); cell != nil {
		for _, area := range cell.islands {
			if area.Contains(p) {
				return true
			}
		}
	}
	return false
}
func (w *atlas) PortalAt(p Vec3) (Vec3, bool) {
	if cell := w.cellAt(p); cell != nil {
		for _, gate := range cell.portals {
			if gate.Box.Contains(p) {
				return gate.Destination, true
			}
		}
	}
	return Vec3{}, false
}

// Ordered names also make diagnostics and travel choice order stable.
func ordered[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
