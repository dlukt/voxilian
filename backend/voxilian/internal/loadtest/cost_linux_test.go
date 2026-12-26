//go:build linux

package loadtest

import (
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestLoadCost(t *testing.T) {
	a := Reading{at: time.Now(), identity: "first", usageUS: 700000, peak: 300}
	b := a
	b.at = a.at.Add(2 * time.Second)
	b.usageUS += 5000000
	b.peak += 100
	got, err := CostBetween(a, b)
	if err != nil || got != (Cost{Seconds: 2, CPUSeconds: 5, Cores: 2.5, MemoryPeak: 400}) {
		t.Fatal(got, err)
	}
	for _, change := range []func(*Reading){
		func(r *Reading) { r.identity = "second" },
		func(r *Reading) { r.usageUS = a.usageUS - 1 },
		func(r *Reading) { r.peak = a.peak - 1 },
		func(r *Reading) { r.at = a.at },
		func(r *Reading) { r.at = a.at.Add(-time.Millisecond) },
	} {
		bad := b
		change(&bad)
		if _, err := CostBetween(a, bad); err == nil {
			t.Error("accepted a reset or unrelated interval")
		}
	}
	if _, err := CostBetween(Reading{}, b); err == nil {
		t.Fatal("missing sample")
	}
	actual, err := DriverReading()
	if err != nil || actual.identity == "" || actual.usageUS == 0 || actual.peak == 0 {
		t.Fatal("invalid driver reading", err)
	}
}

func TestContainerReading(t *testing.T) {
	id := strings.Repeat("12", 32)
	scope := "system.slice/docker-" + id + ".scope"
	for _, path := range []string{scope, "docker/" + id} {
		makeFS := func() fstest.MapFS {
			return fstest.MapFS{
				"proc/30/cgroup":                         {Data: []byte("0::/" + path + "\n")},
				"sys/fs/cgroup/" + path + "/cpu.stat":    {Data: []byte("usage_usec 125334\nuser_usec 90100\nsystem_usec 35234\n")},
				"sys/fs/cgroup/" + path + "/memory.peak": {Data: []byte("32209995\n")},
			}
		}
		a, err := readContainer(makeFS(), 30, id)
		if err != nil || a.usageUS != 125334 || a.peak != 32209995 || a.at.IsZero() || a.identity == "" {
			t.Fatal(a, err)
		}
		for key, val := range map[string]string{
			"proc/30/cgroup":                         "0::/\n",
			"sys/fs/cgroup/" + path + "/cpu.stat":    "user_usec 1\nsystem_usec 3",
			"sys/fs/cgroup/" + path + "/memory.peak": "0",
		} {
			root := makeFS()
			root[key].Data = []byte(val)
			if _, err := readContainer(root, 30, id); err == nil {
				t.Error("accepted", key)
			}
		}
		for _, wrong := range []string{"", id[:12], strings.Repeat("34", 32), strings.Repeat("xy", 32)} {
			if _, err := readContainer(makeFS(), 30, wrong); err == nil {
				t.Error("ignored mismatched container")
			}
		}
	}
}
