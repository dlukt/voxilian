package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/simtest"
)

func TestSeedBinary(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "voxilian")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, ".")
	build.Dir = ".."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	seed, err := filepath.Abs("../seed")
	if err != nil {
		t.Fatal(err)
	}
	run := func(dsn string, ok bool, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "VOX_PG_DSN="+dsn, "VOX_SEED_DATA_DIR="+seed)
		out, err := cmd.CombinedOutput()
		if bytes.Contains(out, []byte(dsn)) || bytes.Contains(out, []byte("leak-secret")) {
			t.Fatal("DSN leaked")
		}
		if ok != (err == nil) {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		return string(out)
	}
	const counts = "spells=150 skills=19 items=183 mobs=88 listings=97"
	const invalid = "postgres://leak-secret@%zz"
	if out := run(invalid, true, "seed", "--check"); !strings.Contains(out, "validated "+counts) {
		t.Fatal(out)
	}
	run(invalid, false, "seed")
	run(invalid, false, "seed", "--allow-downgrade", "--check")
	pg := simtest.StartPostgres18(t)
	run(pg.DSN, true, "migrate", "up")
	first := run(pg.DSN, true, "seed")
	if second := run(pg.DSN, true, "seed"); first != second || !strings.Contains(first, "verified "+counts) {
		t.Fatalf("first %s next %s", first, second)
	}
	if out := run(pg.DSN, true, "seed", "--allow-downgrade"); !strings.Contains(out, "actor=vox") {
		t.Fatalf("missing audit: %s", out)
	}
}
