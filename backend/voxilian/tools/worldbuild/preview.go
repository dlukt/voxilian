package main

import (
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/world"
)

type marker struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Position []int  `json:"position"`
	Radius   int    `json:"radius,omitempty"`
}

type region struct {
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Min         []int    `json:"min"`
	Max         []int    `json:"max"`
	Flags       []string `json:"flags,omitempty"`
	Destination []int    `json:"destination,omitempty"`
}

type snapshot struct {
	Min       []int    `json:"min"`
	Max       []int    `json:"max"`
	Materials []string `json:"materials"`
	Boxes     [][7]int `json:"boxes"` // material ID, inclusive min XYZ, exclusive max XYZ
	Markers   []marker `json:"markers"`
	Regions   []region `json:"regions"`
	Draft     draft    `json:"draft"`
}

func xyz(v world.Vec3) []int { return []int{int(v.X), int(v.Y), int(v.Z)} }

func preview(w world.WorldSource, a atlas, c *content.Catalog, materials []string, d draft) snapshot {
	s := snapshot{Min: a.Atlas.Min, Max: a.Atlas.Max, Materials: materials, Draft: d}
	s.Boxes = boxes(w, s.Min, s.Max)
	l := w.Landmarks()
	for _, site := range l.Sites {
		s.Markers = append(s.Markers, marker{"site", site.Name, xyz(site.Position), 0})
	}
	s.Markers = append(s.Markers, marker{"arrival", "Underworld", xyz(l.Underworld), 0})
	for _, name := range slices.Sorted(maps.Keys(a.Portal)) {
		p := a.Portal[name]
		center := []int{(p.Min[0] + p.Max[0] - 1) >> 1, 0, (p.Min[2] + p.Max[2] - 1) >> 1}
		s.Markers = append(s.Markers, marker{"portal", name, center, 0})
		s.Regions = append(s.Regions, region{Kind: "portal", Name: name, Min: p.Min, Max: p.Max, Destination: p.Destination})
	}
	for _, name := range slices.Sorted(maps.Keys(a.Node)) {
		s.Markers = append(s.Markers, marker{"node", name, a.Node[name].Position, 0})
	}
	for _, name := range slices.Sorted(maps.Keys(a.Volume)) {
		v := a.Volume[name]
		s.Regions = append(s.Regions, region{Kind: "volume", Name: name, Min: v.Min, Max: v.Max, Flags: v.Flags})
	}
	for _, name := range slices.Sorted(maps.Keys(a.District)) {
		v := a.District[name]
		s.Regions = append(s.Regions, region{Kind: "district", Name: name, Min: v.Min, Max: v.Max})
	}
	for _, name := range slices.Sorted(maps.Keys(a.Island)) {
		v := a.Island[name]
		s.Regions = append(s.Regions, region{Kind: "island", Name: name, Min: v.Min, Max: v.Max})
	}
	for _, mob := range c.Mobs() {
		for _, spawn := range mob.Spawns {
			s.Markers = append(s.Markers, marker{mob.Role, mob.Key, xyz(spawn.Center), spawn.Radius})
		}
	}
	return s
}

// Merge equal, solid voxels after all carving. One Unreal instance per box,
// never one actor per voxel. Work in a detached grid, leaving the server data
// untouched. Keep floor boxes separate so a native Landscape can replace them.
func boxes(w world.WorldSource, lo, hi []int) [][7]int {
	width, depth := hi[0]-lo[0], hi[2]-lo[2]
	plane := width * depth
	grid := make([]world.Material, plane*(hi[1]-lo[1]))
	const edge, cell = world.ChunkEdgeVoxels, world.CellSizeMeters
	for x := lo[0]; x < hi[0]; x += cell {
		for z := lo[2]; z < hi[2]; z += cell {
			c := world.CellCoord{X: int32(x / cell), Z: int32(z / cell)}
			for index := range uint32(world.ChunksPerCell) {
				chunk, _ := w.Chunk(c, index)
				origin, _ := world.ChunkOrigin(c, index)
				start := int(origin.X) - lo[0] + (int(origin.Z)-lo[2])*width
				for y := range edge {
					for row := range edge {
						offset := start + y*plane + row*width
						copy(grid[offset:offset+edge], chunk[(y*edge+row)*edge:])
					}
				}
			}
		}
	}
	var result [][7]int
	for i, m := range grid {
		if m == world.MatAir {
			continue
		}
		x, z, y := i%width, i%plane/width, i/plane
		dx, dz, dy := 1, 1, 1
		for x+dx < width && grid[i+dx] == m {
			dx++
		}
		same := func(start, rows int) bool {
			for r := range rows {
				base := start + r*width
				for _, v := range grid[base : base+dx] {
					if v != m {
						return false
					}
				}
			}
			return true
		}
		for z+dz < depth && same(i+width*dz, 1) {
			dz++
		}
		for y > 0 && y+dy < hi[1]-lo[1] && same(i+dy*plane, dz) {
			dy++
		}
		for h := range dy {
			for r := range dz {
				start := i + h*plane + r*width
				clear(grid[start : start+dx])
			}
		}
		x, y, z = x+lo[0], y+lo[1], z+lo[2]
		result = append(result, [7]int{int(m), x, y, z, x + dx, y + dy, z + dz})
	}
	return result
}
