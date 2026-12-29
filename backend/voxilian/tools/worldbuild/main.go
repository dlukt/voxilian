// Command worldbuild compiles a local editor draft against the shipped atlas.
// It needs no running server, database or account. The atlas is read-only.
package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/world"
	"github.com/pelletier/go-toml/v2"
)

type brush struct {
	Name     string `json:"name"`
	Material string `json:"material"`
	Min      []int  `json:"min"`
	Max      []int  `json:"max"`
}

type pin struct {
	Name     string `json:"name"`
	Position []int  `json:"position"`
	Note     string `json:"note"`
	Radius   int    `json:"radius,omitempty"`
	Rise     int    `json:"rise,omitempty"`
}

type draft struct {
	Format       int     `json:"format"`
	WorldVersion uint32  `json:"world_version"`
	Brushes      []brush `json:"brushes"`
	Pins         []pin   `json:"pins"`
	sourceHash   string
}

type bounds struct {
	Min []int `json:"min"`
	Max []int `json:"max"`
}

// These projections are read only after the server loader accepts the originals.
type atlas struct {
	Atlas struct {
		Min, Max []int
		Layers   []string
	}
	Portal map[string]struct {
		Min, Max, Destination []int
	}
	Volume map[string]struct {
		Min, Max []int
		Flags    []string
	}
	District map[string]bounds
	Island   map[string]bounds
	Node     map[string]struct {
		Position []int
	}
}

func readDraft(path string) (draft, error) {
	if path == "" {
		return draft{Format: 1, WorldVersion: world.Version, Brushes: []brush{}, Pins: []pin{}}, nil
	}
	var d draft
	f, err := os.Open(path)
	if err != nil {
		return d, err
	}
	defer f.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return d, err
	}
	if len(data) > limit || !utf8.Valid(data) {
		return d, errors.New("draft must be UTF-8 and at most 1 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return d, fmt.Errorf("draft: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF || d.Format != 1 || d.WorldVersion != world.Version ||
		d.Brushes == nil || d.Pins == nil || len(d.Brushes) > 4096 || len(d.Pins) > 512 {
		return d, errors.New("expected one format 1 draft for world v1 with brushes (0–4096) and pins (0–512)")
	}
	// Match Unreal's FSHA1 content identifier on the bytes actually parsed.
	d.sourceHash = fmt.Sprintf("%x", sha1.Sum(data))
	return d, nil
}

func (d draft) layer(a atlas, materials []string) ([]byte, error) {
	validPoint := func(p []int) bool {
		if len(p) != 3 {
			return false
		}
		for i, v := range p {
			if v < a.Atlas.Min[i] || v >= a.Atlas.Max[i] {
				return false
			}
		}
		return true
	}
	validName := func(s string) bool { return strings.TrimSpace(s) != "" && len(s) <= 128 }
	for i, p := range d.Pins {
		if !validName(p.Name) || !validPoint(p.Position) || len(p.Note) > 2048 {
			return nil, fmt.Errorf("pin %d: check its name, position and note length", i+1)
		}
		if p.Radius < 0 || p.Radius > 192 || p.Rise < -64 || p.Rise > 64 || p.Rise != 0 && p.Radius == 0 {
			return nil, fmt.Errorf("pin %d: relief needs a 1–192 m radius and a rise of -64 to 64 m", i+1)
		}
		if p.Rise != 0 && (p.Position[0] < -192 || p.Position[0] >= 416) {
			return nil, fmt.Errorf("pin %d: terrain relief is available only on the mainland", i+1)
		}
	}
	var out bytes.Buffer
	for i, b := range d.Brushes {
		if !validName(b.Name) || !slices.Contains(materials, b.Material) {
			return nil, fmt.Errorf("brush %d: invalid name or unknown material %q", i+1, b.Material)
		}
		lo, hi := b.Min, b.Max
		if !validPoint(lo) || len(hi) != 3 {
			return nil, fmt.Errorf("brush %d %q: expected two points in the atlas", i+1, b.Name)
		}
		for axis := range 3 {
			if hi[axis] <= lo[axis] || hi[axis] > a.Atlas.Max[axis] {
				return nil, fmt.Errorf("brush %d %q: check %c extent", i+1, b.Name, "XYZ"[axis])
			}
		}
		if lo[1] == world.FloorY && b.Material == "air" {
			return nil, fmt.Errorf("brush %d %q: cannot carve the walkable floor", i+1, b.Name)
		}
		// The loader orders brush keys lexicographically. Preserve painter order
		// even after 9, 99 or 999 strokes. Labels and pins stay in the draft.
		fmt.Fprintf(&out, "[brush.b%04d]\nmaterial = %q\nboxes = [[%d, %d, %d, %d, %d, %d]]\n\n",
			i, b.Material, lo[0], lo[1], lo[2], hi[0], hi[1], hi[2])
	}
	return out.Bytes(), nil
}

// Append a final layer to a scratch copy. Never add anything to seed/world:
// that directory is versioned and its exact bytes are pinned by the test client.
func stage(dir, tmp string, src []byte, a atlas, layer []byte) error {
	var table map[string]any
	if err := toml.Unmarshal(src, &table); err != nil {
		return err
	}
	const extra = "editor_draft"
	if slices.Contains(a.Atlas.Layers, extra) {
		return errors.New("the atlas already contains an editor_draft layer")
	}
	table["atlas"].(map[string]any)["layers"] = append(slices.Clone(a.Atlas.Layers), extra)
	updated, err := toml.Marshal(table)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(tmp, "atlas.toml"), updated, 0600); err != nil {
		return err
	}
	for _, name := range append(slices.Clone(a.Atlas.Layers), "growth") {
		data, err := os.ReadFile(filepath.Join(dir, name+".toml"))
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(tmp, name+".toml"), data, 0600); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(tmp, extra+".toml"), layer, 0600)
}

func run(root, path, mode string, out io.Writer) error {
	d, err := readDraft(path)
	if err != nil {
		return err
	}
	manifest, seed := filepath.Join(root, "world.toml"), filepath.Join(root, "seed")
	dir := filepath.Join(seed, "world")
	w, err := world.LoadClassic(manifest, dir)
	if err != nil {
		return err
	}
	src, err := os.ReadFile(filepath.Join(dir, "atlas.toml"))
	if err != nil {
		return err
	}
	var a atlas
	if err := toml.Unmarshal(src, &a); err != nil {
		return err
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		return err
	}
	var spec struct{ Material map[string]int }
	if err := toml.Unmarshal(data, &spec); err != nil {
		return err
	}
	materials := make([]string, len(spec.Material))
	for name, id := range spec.Material {
		materials[id] = name
	}
	layer, err := d.layer(a, materials)
	if err != nil {
		return err
	}
	if len(layer) > 0 {
		tmp, err := os.MkdirTemp("", "voxilian-atlas-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		if err = stage(dir, tmp, src, a, layer); err != nil {
			return err
		}
		dir = tmp
		if w, err = world.LoadClassic(manifest, dir); err != nil {
			return err
		}
	}
	// Walking around an unfinished draft is useful even if a route is
	// temporarily blocked. Only export requires all the release checks.
	if mode == "play" {
		return writePlaytest(out, w, a, d)
	}
	catalog, err := content.Load(seed)
	if err != nil {
		return err
	}
	if mode == "preview" {
		return json.NewEncoder(out).Encode(preview(w, a, catalog, materials, d))
	}
	if err = checkRoutes(w, a, catalog); err != nil {
		return fmt.Errorf("classic: %w", err)
	}
	for _, s := range []uint64{0, 257, ^uint64(0)} {
		p, err := world.Load(manifest, dir, world.Info{Mode: world.ModeProcedural, Version: world.Version, Seed: s})
		if err == nil {
			err = checkRoutes(p, a, catalog)
		}
		if err != nil {
			return fmt.Errorf("procedural seed %d: %w", s, err)
		}
	}
	if mode == "runtime" {
		if path == "" {
			return errors.New("runtime export requires a draft")
		}
		return writeRuntime(out, w, a, dir, data, src, runtimeSnapshot{
			Format: 1, WorldVersion: world.Version, Mode: "classic",
			Draft: filepath.Base(path), DraftHash: d.sourceHash, Materials: materials,
		})
	}
	if mode == "layer" {
		if len(layer) == 0 {
			return errors.New("there are no terrain brushes to export")
		}
		_, err = out.Write(layer)
		return err
	}
	_, err = fmt.Fprintf(out, "Routes OK in classic and 3 procedural seeds. %d brushes, %d pins.\n", len(d.Brushes), len(d.Pins))
	return err
}

func main() {
	root := flag.String("backend", ".", "path to backend/voxilian")
	path := flag.String("draft", "", "optional worldbuilding JSON file")
	mode := flag.String("mode", "check", "route check, editor preview, Godot walk, Unreal runtime or checked TOML (check|preview|play|runtime|layer)")
	reply := flag.Bool("reply", false, "return UTF-8 output in a new <draft>.reply file for the editor")
	flag.Parse()
	if flag.NArg() != 0 || *reply && *path == "" || !slices.Contains([]string{"check", "preview", "play", "runtime", "layer"}, *mode) {
		flag.Usage()
		os.Exit(2)
	}
	var result bytes.Buffer
	err := run(*root, *path, *mode, &result)
	output := os.Stdout
	if err != nil {
		output = os.Stderr
		result.Reset()
		fmt.Fprintln(&result, err)
	}
	if *reply {
		f, openErr := os.OpenFile(*path+".reply", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if openErr != nil {
			fmt.Fprintln(os.Stderr, openErr)
			os.Exit(1)
		}
		output = f
	}
	_, writeErr := result.WriteTo(output)
	if *reply {
		writeErr = errors.Join(writeErr, output.Close())
	}
	if err != nil || writeErr != nil {
		os.Exit(1)
	}
}
