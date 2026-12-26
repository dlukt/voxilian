package config

import (
	"math"
	"testing"
)

func TestWorldOptions(t *testing.T) {
	clearEnv(t)
	if cfg := Defaults().World; cfg.Mode != "classic" || cfg.Seed != 0 {
		t.Fatal(cfg)
	}
	file := writeFile(t, "world:\n  mode: procedural\n  seed: 18446744073709551615\n")
	cfg, err := Load(file)
	if err != nil || cfg.World.Mode != "procedural" || cfg.World.Seed != math.MaxUint64 {
		t.Fatal(cfg.World, err)
	}
	t.Setenv("VOX_WORLD_SEED", "0")
	cfg, err = Load(file)
	if err != nil || cfg.World.Mode != "procedural" || cfg.World.Seed != 0 {
		t.Fatal(cfg.World, err)
	}
	t.Setenv("VOX_WORLD_MODE", "classic")
	cfg, err = Load(file)
	if err != nil || cfg.World.Mode != "classic" {
		t.Fatal(cfg.World, err)
	}
	clearEnv(t)
	t.Setenv("VOX_WORLD_MODE", "procedural")
	cfg, err = Load(writeFile(t, "world: {seed: 0042}\n"))
	if err != nil || cfg.World.Mode != "procedural" || cfg.World.Seed != 42 {
		t.Fatal(cfg.World, err)
	}
	t.Setenv("VOX_WORLD_SEED", "18446744073709551615")
	cfg, err = Load(file)
	if err != nil || cfg.World.Seed != math.MaxUint64 {
		t.Fatal(cfg.World, err)
	}
}

func TestWorldInvalid(t *testing.T) {
	for _, bad := range []string{"mode: 0", "seed: 1", "seed: -1", "seed: 1.0", "seed: 1e2", "seed: 0x20", "seed: 18446744073709551616", "seed: true", "seed: null", "mode: null", "version: 1", "mode: mixed", "mode: ''", "mode: Classic", "mode: [classic]"} {
		clearEnv(t)
		if _, err := Load(writeFile(t, "world: {"+bad+"}\n")); err == nil {
			t.Error(bad)
		}
	}
	for _, bad := range []string{"", "18446744073709551616", "1e3", "0x20", " 12", "12 ", "-8", "+8", "1_000"} {
		clearEnv(t)
		t.Setenv("VOX_WORLD_SEED", bad)
		if _, err := Load(writeFile(t, "world: {mode: procedural}\n")); err == nil {
			t.Errorf("accepted seed %q", bad)
		}
	}
	for _, bad := range []string{"", "unknown", "Procedural", "procedural ", "1"} {
		clearEnv(t)
		t.Setenv("VOX_WORLD_MODE", bad)
		if _, err := Load(writeFile(t, "world: {mode: procedural}\n")); err == nil {
			t.Errorf("accepted mode %q", bad)
		}
	}
}
