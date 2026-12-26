package world

import "fmt"

func (w *atlas) regions(doc *atlasFile) error {
	if len(doc.Volumes) > 512 || len(doc.Islands) > 64 || len(doc.Districts) > 128 {
		return fmt.Errorf("%w: region limit", ErrInvalidWorld)
	}
	ids := make(map[uint16]bool)
	for _, key := range ordered(doc.Districts) {
		d := doc.Districts[key]
		b, ok := box(d.Min, d.Max)
		if !worldKey.MatchString(key) || !ok || !b.aligned() || !w.bounds.includes(b) || d.ID == 0 || ids[d.ID] {
			return fmt.Errorf("%w: district %s", ErrInvalidWorld, key)
		}
		ids[d.ID] = true
		for c := range b.cells {
			cell := w.cells[c]
			if cell.district != 0 {
				return fmt.Errorf("%w: overlapping district at %v", ErrInvalidWorld, c)
			}
			cell.district = d.ID
		}
		if !w.sealed(b) {
			return fmt.Errorf("%w: walkable district edge at %s", ErrInvalidWorld, key)
		}
	}
	for _, key := range ordered(doc.Islands) {
		d := doc.Islands[key]
		b, ok := box(d.Min, d.Max)
		if !ok || !worldKey.MatchString(key) || !w.bounds.includes(b) {
			return fmt.Errorf("%w: island %s", ErrInvalidWorld, key)
		}
		for c := range b.cells {
			cell := w.cells[c]
			cell.islands = append(cell.islands, b)
		}
	}
	for _, key := range ordered(doc.Volumes) {
		d := doc.Volumes[key]
		b, ok := box(d.Min, d.Max)
		if !worldKey.MatchString(key) || !ok || !w.bounds.includes(b) || len(d.Flags) == 0 {
			return fmt.Errorf("%w: volume %s", ErrInvalidWorld, key)
		}
		var bits VolumeFlags
		for _, label := range d.Flags {
			bit, ok := flagsByName[label]
			if !ok || bit == Interior || bits&bit != 0 {
				return fmt.Errorf("%w: volume %s flag %q", ErrInvalidWorld, key, label)
			}
			bits |= bit
		}
		for c := range b.cells {
			cell := w.cells[c]
			if len(cell.volumes) >= 64 {
				return fmt.Errorf("%w: too many volumes at %v", ErrInvalidWorld, c)
			}
			cell.volumes = append(cell.volumes, taggedBox{b, bits})
		}
	}
	portals, err := compilePortals(doc.Portals, w.bounds, w.SolidAt)
	if err != nil {
		return err
	}
	for _, gate := range portals {
		b := gate.Box
		for x := b.Min.X; x < b.Max.X; x++ {
			for z := b.Min.Z; z < b.Max.Z; z++ {
				if w.SolidAt(Vec3{x, 0, z}) {
					return fmt.Errorf("%w: blocked trigger %q", ErrInvalidWorld, gate.Name)
				}
			}
		}
		for c := range b.cells {
			cell := w.cells[c]
			cell.portals = append(cell.portals, gate)
		}
	}
	return nil
}

// Test one face per metre. Either side may provide the barrier.
func (w *atlas) sealed(b Box) bool {
	open := func(x, z float64) bool { return !w.SolidAt(Vec3{X: x, Z: z}) }
	for x := b.Min.X; x < b.Max.X; x++ {
		for _, edge := range [2]float64{b.Min.Z, b.Max.Z} {
			if open(x, edge-1) && open(x, edge) {
				return false
			}
		}
	}
	for z := b.Min.Z; z < b.Max.Z; z++ {
		for _, edge := range [2]float64{b.Min.X, b.Max.X} {
			if open(edge-1, z) && open(edge, z) {
				return false
			}
		}
	}
	return true
}

func (w *atlas) installLandmarks(doc *atlasFile) error {
	var l Landmarks
	occupied := make(map[Vec3]bool)
	place := func(key string, coords []int) (Vec3, bool) {
		p, ok := point(coords)
		_, trigger := w.PortalAt(p)
		if !ok || !worldKey.MatchString(key) || p.Y != 0 || trigger || w.SolidAt(p) || occupied[p] {
			return Vec3{}, false
		}
		occupied[p] = true
		return p, true
	}
	var home bool
	for _, key := range ordered(doc.Sites) {
		d := doc.Sites[key]
		p, ok := place(key, d.Position)
		if !ok || w.VolumeFlagsAt(p)&(NoMagic|Arena|Underworld) != 0 {
			return fmt.Errorf("%w: site %s", ErrInvalidWorld, key)
		}
		if key == doc.Atlas.Home {
			l.Home, home = p, true
		}
		l.Sites = append(l.Sites, TravelSite{d.Name, p})
	}
	if !home || !ValidTravelSites(l.Sites) || w.VolumeFlagsAt(l.Home)&Hometown == 0 {
		return fmt.Errorf("%w: invalid sites or home", ErrInvalidWorld)
	}
	under, ok := place("underworld", doc.Atlas.Underworld)
	if !ok || w.VolumeFlagsAt(under)&(Underworld|Interior) != Underworld|Interior {
		return fmt.Errorf("%w: Underworld arrival", ErrInvalidWorld)
	}
	l.Underworld = under
	var ids uint16
	for _, key := range ordered(doc.Nodes) {
		d := doc.Nodes[key]
		p, ok := place(key, d.Position)
		if !ok || d.ID == 0 || d.ID > 4096 || d.ID == 1024 || d.ID&(d.ID-1) != 0 || ids&d.ID != 0 || d.Alignment < -1 || d.Alignment > 1 || d.ID != 4096 && d.Alignment != 0 || w.VolumeFlagsAt(p)&NoMagic != 0 {
			return fmt.Errorf("%w: mana node %s", ErrInvalidWorld, key)
		}
		ids |= d.ID
		l.Nodes = append(l.Nodes, Node{d.ID, p, d.Alignment})
	}
	w.landmarks = l
	return nil
}
