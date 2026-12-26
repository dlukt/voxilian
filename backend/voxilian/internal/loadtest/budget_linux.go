//go:build linux

package loadtest

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
)

// CPUs is an ordered pair of logical CPUs. Verify their physical
// topology after launch as well as affinity and actual cgroup limits.
type CPUs [2]int

func CPUSet(s string) (CPUs, error) {
	var cpus CPUs
	a, b, ok := strings.Cut(s, ",")
	if !ok {
		return CPUs{}, errors.New("expected two numeric CPU IDs")
	}
	for i, v := range []string{a, b} {
		n, err := strconv.ParseUint(v, 10, 20)
		if err != nil || strconv.FormatUint(n, 10) != v {
			return CPUs{}, errors.New("invalid CPU ID")
		}
		cpus[i] = int(n)
	}
	if cpus[0] >= cpus[1] {
		return CPUs{}, errors.New("CPU IDs must be increasing")
	}
	return cpus, nil
}

func (c CPUs) list() string { return fmt.Sprintf("%d,%d", c[0], c[1]) }

// Limit wraps just the game command in a transient scope. The
// WebSocket drivers, identity fixture and database stay outside it.
func (c CPUs) Limit(cmd *exec.Cmd) error {
	if _, err := CPUSet(c.list()); err != nil {
		return err
	}
	scope, err := exec.LookPath("systemd-run")
	if err != nil {
		return err
	}
	affinity, err := exec.LookPath("taskset")
	if err != nil {
		return err
	}
	cmd.Path = scope
	cmd.Args = append([]string{scope, "--user", "--scope", "--quiet", "--collect",
		"-p", "MemoryMax=1G", "-p", "MemorySwapMax=0", "-p", "CPUQuota=200%",
		affinity, "--cpu-list", c.list()}, cmd.Args...)
	cmd.Env = append(cmd.Environ(), "GOMAXPROCS=2", "GOMEMLIMIT=off", "GOGC=100")
	return nil
}

type Limits struct {
	CPUs                                            CPUs
	Physical                                        [2]string
	CPUQuotaUS, CPUPeriodUS, MemoryBytes, SwapBytes uint64
}

type ScopeSample struct {
	Limits                                            Limits
	UsageUS, Periods, ThrottledPeriods, ThrottledUS   uint64
	MemoryCurrent, MemoryPeak, MaxEvents, OOM, Killed uint64
	at                                                time.Time
	name                                              string
	pid                                               int
}

type Usage struct {
	Seconds, CPUSeconds, Cores, QuotaPercent                   float64
	Periods, ThrottledPeriods, ThrottledUS                     uint64
	MemoryStart, MemoryEnd, MemoryPeak, MaxEvents, OOM, Killed uint64
}

// BudgetUsed reports interval counters and the scope's lifetime memory
// high-water mark. A lower peak would imply a reset or replacement.
func BudgetUsed(a, b ScopeSample) (Usage, error) {
	dt := b.at.Sub(a.at).Seconds()
	if dt <= 0 || a.pid != b.pid || a.name != b.name || a.Limits != b.Limits ||
		b.UsageUS < a.UsageUS || b.Periods < a.Periods || b.ThrottledPeriods < a.ThrottledPeriods ||
		b.ThrottledUS < a.ThrottledUS || b.MemoryPeak < a.MemoryPeak || b.MaxEvents < a.MaxEvents ||
		b.OOM < a.OOM || b.Killed < a.Killed {
		return Usage{}, errors.New("invalid game scope interval")
	}
	cpu := float64(b.UsageUS-a.UsageUS) / 1e6
	return Usage{
		Seconds: dt, CPUSeconds: cpu, Cores: cpu / dt, QuotaPercent: 100 * cpu / (2 * dt),
		Periods: b.Periods - a.Periods, ThrottledPeriods: b.ThrottledPeriods - a.ThrottledPeriods,
		ThrottledUS: b.ThrottledUS - a.ThrottledUS, MemoryStart: a.MemoryCurrent,
		MemoryEnd: b.MemoryCurrent, MemoryPeak: b.MemoryPeak, MaxEvents: b.MaxEvents - a.MaxEvents,
		OOM: b.OOM - a.OOM, Killed: b.Killed - a.Killed,
	}, nil
}

func (c CPUs) Read(pid int) (ScopeSample, error) {
	return readScope(os.DirFS("/"), pid, c)
}

func readScope(root fs.FS, pid int, c CPUs) (ScopeSample, error) {
	s := ScopeSample{pid: pid}
	proc := fmt.Sprintf("proc/%d/", pid)
	group, err := fs.ReadFile(root, proc+"cgroup")
	if err != nil {
		return s, err
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(string(group)), "0::/")
	if !ok || !fs.ValidPath(name) || !strings.HasSuffix(name, ".scope") {
		return s, errors.New("missing dedicated cgroup v2 scope")
	}
	s.name = name
	base := path.Join("sys/fs/cgroup", name) + "/"
	read := func(file string) string {
		if err != nil {
			return ""
		}
		var data []byte
		data, err = fs.ReadFile(root, file)
		return strings.TrimSpace(string(data))
	}
	if read(base+"cgroup.procs") != strconv.Itoa(pid) {
		return s, errors.New("game is not the sole process in its scope")
	}
	allowed := c.list()
	if c[1] == c[0]+1 {
		allowed = fmt.Sprintf("%d-%d", c[0], c[1])
	}
	if !hasLine(read(proc+"status"), "Cpus_allowed_list:", allowed) {
		return s, errors.New("game CPU affinity not applied")
	}
	s.Limits.CPUs = c
	for i, n := range c {
		prefix := fmt.Sprintf("sys/devices/system/cpu/cpu%d/topology/", n)
		pkg := read(prefix + "physical_package_id")
		core := read(prefix + "core_id")
		if pkg == "" || core == "" {
			return s, errors.New("missing CPU topology")
		}
		s.Limits.Physical[i] = pkg + "/" + core
	}
	if s.Limits.Physical[0] == s.Limits.Physical[1] {
		return s, errors.New("affinity selected two threads of the same core")
	}
	parts := strings.Fields(read(base + "cpu.max"))
	if len(parts) != 2 || parts[0] != "200000" || parts[1] != "100000" {
		return s, errors.New("expected two CPU equivalents with a 100ms quota period")
	}
	s.Limits.CPUQuotaUS, s.Limits.CPUPeriodUS = 200000, 100000
	number := func(file string) uint64 {
		text := read(base + file)
		if err != nil {
			return 0
		}
		var n uint64
		n, err = strconv.ParseUint(text, 10, 64)
		return n
	}
	s.Limits.MemoryBytes = number("memory.max")
	s.Limits.SwapBytes = number("memory.swap.max")
	s.MemoryCurrent = number("memory.current")
	s.MemoryPeak = number("memory.peak")
	if err != nil {
		return s, err
	}
	if s.Limits.MemoryBytes != 1<<30 || s.Limits.SwapBytes != 0 || s.MemoryCurrent == 0 || s.MemoryPeak < s.MemoryCurrent {
		return s, errors.New("invalid game memory budget or sample")
	}
	cpu, mem := read(base+"cpu.stat"), read(base+"memory.events")
	if err != nil {
		return s, err
	}
	if err = readCounts(cpu, map[string]*uint64{"usage_usec": &s.UsageUS, "nr_periods": &s.Periods, "nr_throttled": &s.ThrottledPeriods, "throttled_usec": &s.ThrottledUS}); err != nil {
		return s, err
	}
	if err = readCounts(mem, map[string]*uint64{"max": &s.MaxEvents, "oom": &s.OOM, "oom_kill": &s.Killed}); err != nil {
		return s, err
	}
	s.at = time.Now()
	return s, nil
}

func hasLine(text, key, value string) bool {
	for line := range strings.SplitSeq(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == key && fields[1] == value {
			return true
		}
	}
	return false
}

func readCounts(text string, fields map[string]*uint64) error {
	for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
		parts := strings.Fields(line)
		if len(parts) != 2 {
			return errors.New("malformed cgroup counter")
		}
		if ptr := fields[parts[0]]; ptr != nil {
			v, err := strconv.ParseUint(parts[1], 10, 64)
			if err != nil {
				return err
			}
			*ptr = v
			delete(fields, parts[0])
		}
	}
	if len(fields) != 0 {
		return errors.New("missing cgroup counters")
	}
	return nil
}
