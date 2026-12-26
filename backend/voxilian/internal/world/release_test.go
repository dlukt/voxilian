package world_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestUnderworldReleaseGuards(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"no_magic", `"no_pk", "no_magic"`, `"no_pk"`},
		{"return_home", "destination = [0, 0, 0]", "destination = [1, 0, 0]"},
		{"ingress", "[portal.leave_hold]", `[portal.bypass]
min = [5, 0, 0]
max = [6, 2, 1]
destination = [512, 0, 1]

[portal.leave_hold]`},
		{"no_gate", `[portal.leave_hold]
min = [510, 0, -18]
max = [515, 5, -15]
destination = [0, 0, 0]`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS("../../seed/world")); err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(dir, "atlas.toml")
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			doc := strings.Replace(string(b), tc.from, tc.to, 1)
			if err = os.WriteFile(name, []byte(doc), 0600); err != nil {
				t.Fatal(err)
			}
			w, err := world.LoadClassic("../../world.toml", dir)
			if err != nil {
				t.Fatal(err)
			}
			if err = w.ValidateRelease(); !errors.Is(err, world.ErrInvalidWorld) {
				t.Fatal("accepted dangerous release", err)
			}
		})
	}
}
