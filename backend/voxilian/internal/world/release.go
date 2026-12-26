package world

import "fmt"

// ValidateRelease enforces the playable world's invariants at startup.
// Smaller authoring fixtures may exercise the loader independently.
func (w *atlas) ValidateRelease() error {
	l := w.landmarks
	if len(l.Sites) != 6 || len(l.Nodes) != 12 {
		return fmt.Errorf("%w: need six travel sites and twelve nodes", ErrInvalidWorld)
	}
	const town = Hometown | NoCombat | NoPK
	if l.Home != (Vec3{}) || w.VolumeFlagsAt(l.Home)&town != town {
		return fmt.Errorf("%w: unprotected home", ErrInvalidWorld)
	}
	id := w.cellAt(l.Underworld).district
	const protection = Underworld | NoMagic | NoPK | NoCombat | Interior
	var exit string
	for c, cell := range w.cells {
		if cell.district == id {
			base, _ := ChunkOrigin(c, 0)
			for x := base.X; x < base.X+CellSizeMeters; x++ {
				for z := base.Z; z < base.Z+CellSizeMeters; z++ {
					if w.VolumeFlagsAt(Vec3{X: x, Z: z})&protection != protection {
						return fmt.Errorf("%w: unprotected Underworld cell %v", ErrInvalidWorld, c)
					}
				}
			}
		} else {
			for _, v := range cell.volumes {
				if v.flags&Underworld != 0 {
					return fmt.Errorf("%w: Underworld outside its district at %v", ErrInvalidWorld, c)
				}
			}
		}
		for _, p := range cell.portals {
			if w.cellAt(p.Destination).district == id {
				return fmt.Errorf("%w: portal into Underworld %s", ErrInvalidWorld, p.Name)
			}
			if cell.district != id {
				continue
			}
			if p.Destination != l.Home || exit != "" && exit != p.Name {
				return fmt.Errorf("%w: invalid Underworld gate %s", ErrInvalidWorld, p.Name)
			}
			exit = p.Name
		}
	}
	if exit == "" || !w.canLeave(l.Underworld, id) {
		return fmt.Errorf("%w: no reachable Underworld gate", ErrInvalidWorld)
	}
	return nil
}

// Four-neighbor traversal deliberately cannot pass diagonal cracks.
func (w *atlas) canLeave(start Vec3, id uint16) bool {
	seen := map[Vec3]bool{start: true}
	q := []Vec3{start}
	for len(q) > 0 {
		p := q[0]
		q = q[1:]
		if _, ok := w.PortalAt(p); ok {
			return true
		}
		for _, n := range [...]Vec3{{X: p.X - 1, Z: p.Z}, {X: p.X + 1, Z: p.Z}, {X: p.X, Z: p.Z - 1}, {X: p.X, Z: p.Z + 1}} {
			if !seen[n] && !w.SolidAt(n) && w.cellAt(n).district == id {
				seen[n] = true
				q = append(q, n)
			}
		}
	}
	return false
}
