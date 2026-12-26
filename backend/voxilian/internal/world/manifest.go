package world

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"

	"github.com/pelletier/go-toml/v2"
)

const maxWorldFile = 1 << 20

var worldKey = regexp.MustCompile("^[a-z][a-z0-9_]{0,47}$")
var materialNames = [materialCount]string{"air", "grass", "sand", "soil", "stone", "slate", "brick", "cobble", "water", "planks", "timber", "leaves", "reed", "canvas", "terracotta", "copper", "glass", "snow", "ice", "basalt", "ash", "ember", "obsidian", "crystal", "portal", "limestone", "moss", "iron", "cloth", "clay", "gravel", "shingle"}
var flagsByName = map[string]VolumeFlags{
	"safe_death":    SafeDeath,
	"no_pk":         NoPK,
	"no_combat":     NoCombat,
	"sanctuary":     Sanctuary,
	"triple_heal":   TripleHeal,
	"hometown":      Hometown,
	"kill_zone":     KillZone,
	"no_magic":      NoMagic,
	"no_mob_combat": NoMobCombat,
	"underworld":    Underworld,
	"interior":      Interior,
	"arena":         Arena,
	"newbie_area":   NewbieArea,
}

func readWorldFile(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxWorldFile+1))
	if err != nil {
		return err
	}
	if len(data) > maxWorldFile {
		return fmt.Errorf("%w: %s exceeds %d bytes", ErrInvalidWorld, path, maxWorldFile)
	}
	if err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(v); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrInvalidWorld, path, err)
	}
	return nil
}

// ValidateManifest checks the complete published vocabulary, including
// required zero values. These numbers also appear in compiled rules and
// cannot be changed by installing a different map.
func ValidateManifest(path string) error {
	var got map[string]map[string]int64
	if err := readWorldFile(path, &got); err != nil {
		return err
	}
	expected := map[string]map[string]int64{
		"geometry": {"chunk_edge": ChunkEdgeVoxels, "cell_size": CellSizeMeters, "aoi_radius": DefaultAOIRadiusMeters, "floor_y": FloorY, "voxel_size": 1},
		"format":   {"version": int64(Version), "chunk_encoding": int64(ChunkEncoding), "classic": int64(ModeClassic), "procedural": int64(ModeProcedural)},
		"material": {}, "volume": {},
	}
	for i, k := range materialNames {
		expected["material"][k] = int64(i)
	}
	for k, v := range flagsByName {
		expected["volume"][k] = int64(v)
	}
	for section, want := range expected {
		if !maps.Equal(got[section], want) {
			return fmt.Errorf("%w: %s: incompatible [%s]", ErrInvalidWorld, path, section)
		}
	}
	if len(got) != len(expected) {
		return fmt.Errorf("%w: %s: unexpected section", ErrInvalidWorld, path)
	}
	return nil
}

type portalDef struct {
	Min         []int `toml:"min"`
	Max         []int `toml:"max"`
	Destination []int `toml:"destination"`
}

func point(coords []int) (Vec3, bool) {
	if len(coords) != 3 {
		return Vec3{}, false
	}
	for _, n := range coords {
		if n < -2147483 || n > 2147483 {
			return Vec3{}, false
		}
	}
	return Vec3{float64(coords[0]), float64(coords[1]), float64(coords[2])}, true
}

func box(lo, hi []int) (Box, bool) {
	a, ok := point(lo)
	b, valid := point(hi)
	return Box{a, b}, ok && valid && a.X < b.X && a.Y < b.Y && a.Z < b.Z
}

func compilePortals(defs map[string]portalDef, bounds Box, solid func(Vec3) bool) ([]Portal, error) {
	if len(defs) > 256 {
		return nil, fmt.Errorf("%w: too many portals", ErrInvalidWorld)
	}
	out := make([]Portal, 0, len(defs))
	for _, key := range slices.Sorted(maps.Keys(defs)) {
		d := defs[key]
		b, ok := box(d.Min, d.Max)
		dest, valid := point(d.Destination)
		if !worldKey.MatchString(key) || !ok || !bounds.includes(b) || b.Min.Y > 0 || b.Max.Y <= 0 || !valid || dest.Y != 0 || !bounds.Contains(dest) || solid(dest) {
			return nil, fmt.Errorf("%w: portal %q has invalid bounds or destination", ErrInvalidWorld, key)
		}
		if b.Contains(dest) {
			return nil, fmt.Errorf("%w: portal %q lands in itself", ErrInvalidWorld, key)
		}
		for _, prev := range out {
			if b.intersects(prev.Box) || b.Contains(prev.Destination) || prev.Box.Contains(dest) {
				return nil, fmt.Errorf("%w: portals %q and %q overlap or chain", ErrInvalidWorld, key, prev.Name)
			}
		}
		out = append(out, Portal{key, b, dest})
	}
	return out, nil
}
