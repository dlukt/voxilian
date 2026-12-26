package sim

import (
	"fmt"
	"math"

	"github.com/dlukt/voxilian/internal/world"
)

// Saved positions are rounded to the closest millimetre. At the
// exclusive upper face of an open voxel that can put the saved point
// just inside a wall. Only cross integer planes that could have been
// rounded up, and never cross a district or change death routing.
func recoveryPosition(w world.WorldSource, p world.Vec3, pending bool) (world.Vec3, error) {
	invalid := func() (world.Vec3, error) {
		return world.Vec3{}, fmt.Errorf("%w: incompatible player placement %v", world.ErrInvalidPosition, p)
	}
	cell, err := world.CellForPosition(p)
	if err != nil || p.Y != 0 || (w.VolumeFlagsAt(p)&world.Underworld != 0) != pending {
		return invalid()
	}
	if !w.SolidAt(p) {
		return p, nil
	}
	const mm = 0.001
	for _, offset := range [...]world.Vec3{{X: mm}, {Z: mm}, {X: mm, Z: mm}} {
		if offset.X != 0 && math.Trunc(p.X) != p.X || offset.Z != 0 && math.Trunc(p.Z) != p.Z {
			continue
		}
		q := world.Vec3{X: p.X - offset.X, Z: p.Z - offset.Z}
		c, err := world.CellForPosition(q)
		if err == nil && w.InteriorAt(c) == w.InteriorAt(cell) && !w.SolidAt(q) && (w.VolumeFlagsAt(q)&world.Underworld != 0) == pending {
			return q, nil
		}
	}
	return invalid()
}
