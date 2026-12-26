package world

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleAtlas = `[atlas]
version = 1
min = [-64,-1,-32]
max = [64,15,32]
floor = "grass"
layers = ["first", "second"]
home = "first"
underworld = [48,0,0]

[site.first]
name = "Saltwind"
position = [0,0,0]
[site.second]
name = "North"
position = [2,0,-20]

[node.stone]
id = 4096
alignment = -1
position = [-8,0,14]

[volume.safe]
min = [-4,-1,-4]
max = [4,15,4]
flags = ["hometown","no_combat"]
[volume.rest]
min = [0,0,-4]
max = [4,3,4]
flags = ["sanctuary"]
[volume.dark]
min = [32,-1,-32]
max = [64,15,32]
flags = ["underworld"]

[island.north]
min = [-32,-1,-32]
max = [32,15,-16]
[district.depths]
id = 2
min = [32,-1,-32]
max = [64,15,32]

[portal.depths]
min = [4,0,9]
max = [6,4,10]
destination = [40,0,-12]
`

const firstLayer = `[brush.b_roof]
material = "copper"
boxes = [[-18,3,-7,-13,4,1]]
[brush.a_wall]
material = "brick"
boxes = [[-18,0,-7,-13,4,1],[31,0,-32,33,5,32]]
`

const secondLayer = `[brush.door]
material = "air"
boxes = [[-18,0,-5,-13,3,-2]]
`

func worldFiles(t *testing.T, atlas, layer string) string {
	t.Helper()
	dir := t.TempDir()
	for name, s := range map[string]string{"atlas": atlas, "first": layer, "second": secondLayer} {
		if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestClassicAtlas(t *testing.T) {
	dir := worldFiles(t, sampleAtlas, firstLayer)
	w, err := LoadClassic("../../world.toml", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if info := w.Info(); info != (Info{ModeClassic, 0, 1}) {
		t.Fatal(info)
	}
	sites := w.Landmarks()
	if len(sites.Nodes) != 1 || sites.Nodes[0].ID != 4096 || sites.Nodes[0].Alignment != -1 || len(sites.Sites) != 2 || sites.Home != (Vec3{}) || sites.Underworld != (Vec3{X: 48}) {
		t.Fatal(sites)
	}
	sites.Sites[0].Name = "changed"
	sites.Nodes[0].ID = 0
	if w.Landmarks().Sites[0].Name != "Saltwind" || w.Landmarks().Nodes[0].ID == 0 {
		t.Fatal("mutable landmarks")
	}
	for _, tc := range []struct {
		p Vec3
		m Material
	}{
		{Vec3{-64, -1, -32}, MatGrass}, {Vec3{-18, 0, -7}, MatBrick}, {Vec3{-17, 2.9, -4}, MatAir}, {Vec3{-17, 3, -4}, MatCopper}, {Vec3{-17, 0, -2}, MatBrick}, {Vec3{-13, 0, 0}, MatAir}, {Vec3{63.99, 0, 0}, MatAir}, {Vec3{64, 0, 0}, MatStone},
	} {
		c, i, j, ok := VoxelAt(tc.p)
		chunk, exists := w.Chunk(c, i)
		if !ok || !exists || chunk[j] != tc.m || w.SolidAt(tc.p) != (tc.m != MatAir) {
			t.Fatal(tc, c, i, j, chunk[j])
		}
		chunk[j] = MatSnow
		again, _ := w.Chunk(c, i)
		if again[j] != tc.m {
			t.Fatal("mutable chunk")
		}
	}
	if _, ok := w.Chunk(CellCoord{}, 4); ok {
		t.Fatal("out of range chunk")
	}
	if !w.SolidAt(Vec3{Y: math.NaN()}) || !w.SolidAt(Vec3{Y: 15}) {
		t.Fatal("invalid coordinate")
	}
	if w.VolumeFlagsAt(Vec3{}) != Hometown|NoCombat|Sanctuary || w.VolumeFlagsAt(Vec3{X: -.1}) != Hometown|NoCombat || w.VolumeFlagsAt(Vec3{Y: 3}) != Hometown|NoCombat || w.VolumeFlagsAt(Vec3{X: 4}) != 0 {
		t.Fatal("overlapping box")
	}
	if w.InteriorAt(CellCoord{1, 0}) != 2 || w.InteriorAt(CellCoord{}) != 0 || w.VolumeFlagsAt(sites.Underworld) != Interior|Underworld {
		t.Fatal("district")
	}
	if !w.IslandAt(sites.Sites[1].Position) || w.IslandAt(Vec3{Z: -16}) {
		t.Fatal("island")
	}
	if dst, ok := w.PortalAt(Vec3{X: 4, Z: 9}); !ok || dst != (Vec3{40, 0, -12}) {
		t.Fatal(dst, ok)
	}
	if _, ok := w.PortalAt(Vec3{X: 6, Z: 9}); ok {
		t.Fatal("portal edge")
	}
}

func TestAtlasRejectsInvalidInput(t *testing.T) {
	for _, tc := range [][2]string{
		{"version = 1", "version = 0"}, {"[-64,-1,-32]", "[-65,-1,-32]"}, {"[64,15,32]", "[64000,15,32]"}, {"[64,15,32]", "[64,12,32]"}, {"floor =", "ceiling ="}, {"grass", "air"}, {"grass", "unknown"}, {"\"first\", \"second\"", "\"first\", \"first\""}, {"\"first\", \"second\"", "\"../first\""}, {"home = \"first\"", "home = \"wrong\""}, {"[48,0,0]", "[0,0,0]"}, {"[48,0,0]", "[33,1,1]"}, {"[0,0,0]", "[4,0,9]"}, {"[0,0,0]", "[-18,0,-7]"}, {"North", "SALTWIND"}, {"id = 4096", "id = 1024"}, {"id = 4096", "id = 1"}, {"id = 4096", "id = 17"}, {"alignment = -1", "alignment = 2"}, {"[-8,0,14]", "[2,0,-20]"}, {"hometown", "unknown"}, {"\"sanctuary\"", "\"sanctuary\",\"sanctuary\""}, {"id = 2", "id = 0"}, {"[district.depths]\nid = 2\nmin = [32", "[district.depths]\nid = 2\nmin = [33"}, {"[4,0,9]", "[4,0,-99]"}, {"[40,0,-12]", "[31,0,-12]"}, {"[40,0,-12]", "[5,0,9]"},
	} {
		text := strings.Replace(sampleAtlas, tc[0], tc[1], 1)
		if text == sampleAtlas {
			t.Fatal("unchanged", tc)
		}
		if w, err := LoadClassic("../../world.toml", worldFiles(t, text, firstLayer)); !errors.Is(err, ErrInvalidWorld) || w != nil {
			t.Errorf("%v returned %v", tc, err)
		}
	}
	for _, bad := range []string{"", "[brush.wall]", "[brush.wall]\nmaterial='unknown'\nboxes=[[0,0,0,1,1,1]]", "[brush.wall]\nmaterial='air'\nboxes=[[0,-1,0,1,1,1]]", "[brush.wall]\nmaterial='brick'\nboxes=[[1,0,0,2,1]]", strings.Repeat("a", maxWorldFile+1)} {
		if w, err := LoadClassic("../../world.toml", worldFiles(t, sampleAtlas, bad)); !errors.Is(err, ErrInvalidWorld) || w != nil {
			t.Error(len(bad), err)
		}
	}
}

func TestAtlasRegionsAndLookupCost(t *testing.T) {
	for _, extra := range []string{
		`[district.second]
id=3
min=[32,-1,0]
max=[64,15,32]`,
		`[volume.portal]
min=[5,0,9]
max=[6,1,10]
flags=["interior"]`,
		`[node.second]
id=4096
position=[-9,0,14]`,
	} {
		if _, err := LoadClassic("../../world.toml", worldFiles(t, sampleAtlas+extra, firstLayer)); !errors.Is(err, ErrInvalidWorld) {
			t.Fatal(extra, err)
		}
	}
	for _, bad := range []string{
		strings.Replace(firstLayer, "33,5,32", "33,5,31", 1),
		strings.Replace(firstLayer, "31,0,-32,33,5,32", "31,0,-32,33,5,32],[5,0,9,6,1,10", 1),
	} {
		if _, err := LoadClassic("../../world.toml", worldFiles(t, sampleAtlas, bad)); !errors.Is(err, ErrInvalidWorld) {
			t.Fatal(bad, err)
		}
	}
	w, err := LoadClassic("../../world.toml", worldFiles(t, sampleAtlas, firstLayer))
	if err != nil {
		t.Fatal(err)
	}
	if allocs := testing.AllocsPerRun(1000, func() {
		w.SolidAt(Vec3{X: 1, Z: 1})
		w.VolumeFlagsAt(Vec3{})
		w.PortalAt(Vec3{X: 4, Z: 9})
		w.IslandAt(Vec3{Z: -25})
		w.InteriorAt(CellCoord{1, 0})
	}); allocs != 0 {
		t.Fatal("owner queries allocated", allocs)
	}
}
