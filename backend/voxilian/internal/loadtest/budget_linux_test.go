//go:build linux

package loadtest

import (
	"testing"
	"testing/fstest"
	"time"
)

func TestBudgetControls(t *testing.T) {
	for _, s := range []string{"", "1", "1,1", "2,1", "0-1", "1,2,3", "-1,2", "1,4a", "1, 2", "0x2,3"} {
		if _, err := CPUSet(s); err == nil {
			t.Error("allowed CPU pair", s)
		}
	}
	pair, err := CPUSet("2,4")
	if err != nil {
		t.Fatal(err)
	}
	fake := func() fstest.MapFS {
		root := fstest.MapFS{}
		for path, value := range map[string]string{
			"proc/42/cgroup": "0::/game.scope\n", "proc/42/status": "Cpus_allowed_list:\t2,4\n",
			"sys/devices/system/cpu/cpu2/topology/core_id": "1", "sys/devices/system/cpu/cpu4/topology/core_id": "2",
			"sys/devices/system/cpu/cpu2/topology/physical_package_id": "0", "sys/devices/system/cpu/cpu4/topology/physical_package_id": "0",
			"sys/fs/cgroup/game.scope/cgroup.procs":    "42\n",
			"sys/fs/cgroup/game.scope/cpu.max":         "200000 100000",
			"sys/fs/cgroup/game.scope/cpu.stat":        "usage_usec 2400000\nnr_periods 40\nnr_throttled 3\nthrottled_usec 142\n",
			"sys/fs/cgroup/game.scope/memory.max":      "1073741824",
			"sys/fs/cgroup/game.scope/memory.swap.max": "0",
			"sys/fs/cgroup/game.scope/memory.current":  "50000000",
			"sys/fs/cgroup/game.scope/memory.peak":     "66000000",
			"sys/fs/cgroup/game.scope/memory.events":   "low 0\nhigh 0\nmax 0\noom 0\noom_kill 0\n",
		} {
			root[path] = &fstest.MapFile{Data: []byte(value)}
		}
		return root
	}
	sample, err := readScope(fake(), 42, pair)
	if err != nil || sample.UsageUS != 2400000 || sample.ThrottledUS != 142 || sample.MemoryPeak != 66000000 {
		t.Fatal(sample, err)
	}
	for path, value := range map[string]string{
		"proc/42/cgroup": "0::/", "proc/42/status": "Cpus_allowed_list:\t0-7",
		"sys/devices/system/cpu/cpu4/topology/core_id": "1",
		"sys/fs/cgroup/game.scope/cgroup.procs":        "42\n99",
		"sys/fs/cgroup/game.scope/cpu.max":             "max 100000",
		"sys/fs/cgroup/game.scope/cpu.stat":            "usage_usec 42",
		"sys/fs/cgroup/game.scope/memory.max":          "2147483648",
		"sys/fs/cgroup/game.scope/memory.swap.max":     "max",
		"sys/fs/cgroup/game.scope/memory.current":      "NaN",
		"sys/fs/cgroup/game.scope/memory.peak":         "",
		"sys/fs/cgroup/game.scope/memory.events":       "oom 0\nmax 0",
	} {
		fs := fake()
		fs[path].Data = []byte(value)
		if _, err := readScope(fs, 42, pair); err == nil {
			t.Error("unverified resource", path)
		}
	}
	end := sample
	end.at = sample.at.Add(2 * time.Second)
	end.UsageUS += 3000000
	end.ThrottledUS += 304
	end.MaxEvents++
	end.MemoryCurrent = 61000000
	delta, err := BudgetUsed(sample, end)
	if err != nil || delta.CPUSeconds != 3 || delta.Cores != 1.5 || delta.QuotaPercent != 75 || delta.MaxEvents != 1 || delta.ThrottledUS != 304 || delta.MemoryEnd != 61000000 {
		t.Fatal(delta, err)
	}
	end.UsageUS = 0
	if _, err = BudgetUsed(sample, end); err == nil {
		t.Error("usage reset")
	}
}
