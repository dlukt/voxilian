//go:build linux

package service

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Only allow-listed metadata is exported. Never serialize process
// environments, hostnames, file paths, configuration or test credentials.
type loadBuild struct {
	Revision, Go, Arch                                      string
	Modified                                                bool
	BinarySHA256, WorldSHA256, SeedSHA256, MigrationsSHA256 string
}

type loadMachine struct {
	DriverCPUs, OnlineCPUs   string
	CPU, Kernel              string
	LogicalCPUs, DriverProcs int
	RAMKiB                   uint64
}

func loadHost(t *testing.T) loadMachine {
	t.Helper()
	read := func(name string) string {
		b, err := os.ReadFile("/proc/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	field := func(file, key string) string {
		for line := range strings.SplitSeq(read(file), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if ok && strings.TrimSpace(k) == key {
				return strings.TrimSpace(v)
			}
		}
		t.Fatalf("no %s in %s", key, file)
		return ""
	}
	ram, err := strconv.ParseUint(strings.TrimSuffix(field("meminfo", "MemTotal"), " kB"), 10, 64)
	if err != nil || ram == 0 {
		t.Fatal("missing host memory")
	}
	online, err := os.ReadFile("/sys/devices/system/cpu/online")
	if err != nil {
		t.Fatal(err)
	}
	return loadMachine{
		CPU: field("cpuinfo", "model name"), Kernel: read("sys/kernel/osrelease"), RAMKiB: ram,
		LogicalCPUs: runtime.NumCPU(), DriverProcs: runtime.GOMAXPROCS(0),
		DriverCPUs: field("self/status", "Cpus_allowed_list"), OnlineCPUs: strings.TrimSpace(string(online)),
	}
}

func loadIdentity(t *testing.T, path string) loadBuild {
	t.Helper()
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]string{}
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	revision := settings["vcs.revision"]
	hash, err := hex.DecodeString(revision)
	if err != nil || len(hash) != 20 || settings["vcs"] != "git" || settings["GOARCH"] != runtime.GOARCH {
		t.Fatal("missing game build identity")
	}
	dirty, err := strconv.ParseBool(settings["vcs.modified"])
	if err != nil {
		t.Fatal("missing game build status")
	}
	digest := func(path string) string {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		h := sha256.New()
		if _, err = io.Copy(h, f); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", h.Sum(nil))
	}
	// Hash the sorted sha256sum listing relative to the backend root.
	manifest := func(dir, ext string) string {
		h := sha256.New()
		var files []string
		root := os.DirFS("../..")
		err := fs.WalkDir(root, dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && (ext == "" || filepath.Ext(p) == ext) {
				if !d.Type().IsRegular() {
					return fmt.Errorf("unexpected entry type in %s", dir)
				}
				files = append(files, p)
			}
			return nil
		})
		if err != nil || len(files) == 0 {
			t.Fatal("invalid build input set", dir, err)
		}
		slices.Sort(files)
		for _, p := range files {
			fmt.Fprintf(h, "%s  %s\n", digest(filepath.Join("../..", p)), p)
		}
		return fmt.Sprintf("%x", h.Sum(nil))
	}
	return loadBuild{
		Revision: revision, Modified: dirty, Go: info.GoVersion, Arch: runtime.GOARCH, BinarySHA256: digest(path),
		WorldSHA256: digest("../../world.toml"), SeedSHA256: manifest("seed", ""), MigrationsSHA256: manifest("migrations", ".sql"),
	}
}
