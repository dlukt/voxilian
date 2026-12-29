package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/dlukt/voxilian/internal/world"
)

// The standalone client needs the checked voxels, not the editor's undo
// history, notes or spawn catalog. Material indices are the world v1 IDs.
type runtimeSnapshot struct {
	Format       int               `json:"format"`
	WorldVersion uint32            `json:"world_version"`
	Mode         string            `json:"mode"`
	Draft        string            `json:"draft"`
	DraftHash    string            `json:"draft_hash"`
	WorldFiles   map[string]string `json:"world_files"`
	Min          []int             `json:"min"`
	Max          []int             `json:"max"`
	Materials    []string          `json:"materials"`
	Boxes        [][7]int          `json:"boxes"`
}

func writeRuntime(out io.Writer, w world.WorldSource, a atlas, dir string, manifest, atlasFile []byte, result runtimeSnapshot) error {
	// A running editor can outlive a change to the base atlas. Record only
	// the published inputs, without machine-specific or scratch paths.
	result.WorldFiles = map[string]string{
		"world.toml":            fmt.Sprintf("%x", sha1.Sum(manifest)),
		"seed/world/atlas.toml": fmt.Sprintf("%x", sha1.Sum(atlasFile)),
	}
	for _, layer := range append([]string{"growth"}, a.Atlas.Layers...) {
		data, err := os.ReadFile(filepath.Join(dir, layer+".toml"))
		if err != nil {
			return err
		}
		result.WorldFiles["seed/world/"+layer+".toml"] = fmt.Sprintf("%x", sha1.Sum(data))
	}
	result.Min, result.Max = a.Atlas.Min, a.Atlas.Max
	result.Boxes = boxes(w, result.Min, result.Max)
	var payload bytes.Buffer
	if err := json.NewEncoder(&payload).Encode(result); err != nil {
		return err
	}
	if payload.Len() > 4<<20 {
		return fmt.Errorf("snapshot exceeds the 4 MiB runtime limit")
	}
	_, err := payload.WriteTo(out)
	return err
}
