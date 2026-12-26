package world

import (
	"fmt"
	"path/filepath"
	"slices"
)

type terrainLayer struct {
	Brushes map[string]struct {
		Material string  `toml:"material"`
		Boxes    [][]int `toml:"boxes"`
	} `toml:"brush"`
}

// Authoring inputs have independent byte and voxel budgets. A tiny
// document cannot demand unbounded painting by repeatedly naming a
// large rectangle.
func (w *atlas) paint(dir string, layers []string) error {
	seen := make(map[string]bool)
	budget := int64(64 << 20)
	for _, name := range layers {
		if !worldKey.MatchString(name) || seen[name] || name == "atlas" {
			return fmt.Errorf("%w: layer %q", ErrInvalidWorld, name)
		}
		seen[name] = true
		var layer terrainLayer
		if err := readWorldFile(filepath.Join(dir, name+".toml"), &layer); err != nil {
			return err
		}
		if len(layer.Brushes) == 0 {
			return fmt.Errorf("%w: layer %s empty", ErrInvalidWorld, name)
		}
		for _, key := range ordered(layer.Brushes) {
			brush := layer.Brushes[key]
			mat := slices.Index(materialNames[:], brush.Material)
			if !worldKey.MatchString(key) || mat < 0 || len(brush.Boxes) == 0 {
				return fmt.Errorf("%w: brush %s/%s", ErrInvalidWorld, name, key)
			}
			for i, coords := range brush.Boxes {
				if len(coords) != 6 {
					return fmt.Errorf("%w: %s/%s box %d needs six coordinates", ErrInvalidWorld, name, key, i)
				}
				b, ok := box(coords[:3], coords[3:])
				if !ok || !w.bounds.includes(b) || mat == int(MatAir) && b.Min.Y == FloorY {
					return fmt.Errorf("%w: %s/%s box %d", ErrInvalidWorld, name, key, i)
				}
				budget -= int64(b.Max.X-b.Min.X) * int64(b.Max.Y-b.Min.Y) * int64(b.Max.Z-b.Min.Z)
				if budget < 0 {
					return fmt.Errorf("%w: terrain budget exceeded", ErrInvalidWorld)
				}
				w.fill(b, Material(mat))
			}
		}
	}
	return nil
}

func (w *atlas) fill(b Box, material Material) {
	for x := b.Min.X; x < b.Max.X; x++ {
		for z := b.Min.Z; z < b.Max.Z; z++ {
			c, i, j, _ := VoxelAt(Vec3{x, b.Min.Y, z})
			chunk := &w.cells[c].chunks[i]
			for y := b.Min.Y; y < b.Max.Y; y++ {
				chunk[j] = material
				j += ChunkEdgeVoxels * ChunkEdgeVoxels
			}
		}
	}
}
