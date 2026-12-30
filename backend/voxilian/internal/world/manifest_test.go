package world

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSharedManifest(t *testing.T) {
	const path = "../../world.toml"
	if err := ValidateManifest(path); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "world.toml")
	for _, change := range [][2]string{{"chunk_edge = 16", "chunk_edge = 8"}, {"floor_y = -1", "floor_y = 0"}, {"aoi_radius = 96", ""}, {"air = 0", ""}, {"version = 1", "version = 2"}, {"cell_size = 32", "cell_size = 32.0"}, {"no_pk = 2", "no_pk = 4"}, {"interior = 1024", "interior = 1024\ninterior = 1024"}, {"[volume]", "[drift]"}, {"[material]", "[material]\nextra=32"}, {"[format]", "[unsupported]\n[format]"}} {
		text := strings.Replace(string(src), change[0], change[1], 1)
		if text == string(src) {
			t.Fatal(change)
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if err := ValidateManifest(file); !errors.Is(err, ErrInvalidWorld) {
			t.Fatal(change, err)
		}
	}
	if err := ValidateManifest(file + ".missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestPortalContract(t *testing.T) {
	var doc struct {
		Portals map[string]portalDef `toml:"portal"`
	}
	if err := readWorldFile("../../../../testdata/world/portal.toml", &doc); err != nil {
		t.Fatal(err)
	}
	bounds := Box{Vec3{-512, -1, -64}, Vec3{512, 15, 64}}
	open := func(Vec3) bool { return false }
	portals, err := compilePortals(doc.Portals, bounds, open)
	if err != nil || len(portals) != 2 || portals[1].Name != "west_gate" {
		t.Fatal(portals, err)
	}
	if portals[0].Name != "east_gate" || portals[0].Destination != (Vec3{-15, 0, -2}) {
		t.Fatal(portals[0])
	}
	for _, gate := range portals {
		a, b := gate.Box.Min, gate.Box.Max
		if !gate.Box.Contains(a) || !gate.Box.Contains(Vec3{b.X - .001, b.Y - .001, b.Z - .001}) {
			t.Fatal("inside", gate)
		}
		for _, point := range []Vec3{
			{a.X - .001, a.Y, a.Z}, {a.X, a.Y - .001, a.Z}, {a.X, a.Y, a.Z - .001},
			{b.X, a.Y, a.Z}, {a.X, b.Y, a.Z}, {a.X, a.Y, b.Z},
		} {
			if gate.Box.Contains(point) {
				t.Fatal("outside", gate, point)
			}
		}
	}
	p := portals[1]
	if p.Destination != (Vec3{-306, 0, 7}) || !p.Box.Contains(Vec3{-19, 0, -4}) || !p.Box.Contains(Vec3{-17.01, 2, -3}) {
		t.Fatal(p)
	}
	for _, outside := range []Vec3{{-17, 0, -2}, {-18, 3, -2}, {-18, 0, 0}, {-19.001, 0, -3}, {-18, -1, -1}, {math.NaN(), 0, -1}} {
		if p.Box.Contains(outside) {
			t.Fatal(outside)
		}
	}
	if _, err := compilePortals(doc.Portals, bounds, func(v Vec3) bool { return v.X == -306 }); !errors.Is(err, ErrInvalidWorld) {
		t.Fatal("blocked", err)
	}
	bad := doc.Portals["west_gate"]
	for _, tc := range []struct {
		name           string
		min, max, dest []int
	}{
		{"outside", []int{-550, 0, 1}, []int{-11, 2, 2}, bad.Destination},
		{"missing", nil, bad.Max, bad.Destination},
		{"high", []int{-19, 1, -4}, bad.Max, bad.Destination},
		{"empty", bad.Min, bad.Min, bad.Destination},
		{"short", bad.Min, bad.Max, []int{1, 2}},
		{"extra", bad.Min, bad.Max, []int{1, 2, 3, 4}},
		{"trap", bad.Min, bad.Max, bad.Min},
		{"loop", bad.Min, bad.Max, []int{-309, 0, 7}},
		{"nowhere", bad.Min, bad.Max, []int{-309, 4, 0}},
		{"far", bad.Min, bad.Max, []int{512, 0, 1}},
		{"clash", []int{-309, 0, 6}, []int{-308, 1, 7}, bad.Destination},
		{"bad name", bad.Min, bad.Max, bad.Destination},
	} {
		entries := map[string]portalDef{"east_gate": doc.Portals["east_gate"], tc.name: {Min: tc.min, Max: tc.max, Destination: tc.dest}}
		if _, err := compilePortals(entries, bounds, open); !errors.Is(err, ErrInvalidWorld) {
			t.Fatal(tc.name, err)
		}
	}
}
