//go:build linux

package loadtest

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Cost accounts for one participant outside the game scope. MemoryPeak
// is a lifetime high water mark in bytes. For the driver it is the RSS
// of the test process. For PostgreSQL it is the whole cgroup, including
// page cache. Never add the two to estimate application memory use.
type Cost struct {
	Seconds, CPUSeconds, Cores float64
	MemoryPeak                 uint64
}

// Reading keeps process and container identities out of exported results.
type Reading struct {
	at            time.Time
	identity      string
	usageUS, peak uint64
}

func CostBetween(a, b Reading) (Cost, error) {
	dt := b.at.Sub(a.at).Seconds()
	if dt <= 0 || a.at.IsZero() || a.identity == "" || a.identity != b.identity || b.usageUS < a.usageUS || a.peak == 0 || b.peak < a.peak {
		return Cost{}, errors.New("invalid load participant interval")
	}
	cpu := float64(b.usageUS-a.usageUS) / 1e6
	return Cost{Seconds: dt, CPUSeconds: cpu, Cores: cpu / dt, MemoryPeak: b.peak}, nil
}

// DriverReading excludes child processes such as the game and build tools.
func DriverReading() (Reading, error) {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		return Reading{}, err
	}
	if r.Maxrss <= 0 {
		return Reading{}, errors.New("driver peak unavailable")
	}
	micros := func(v syscall.Timeval) uint64 { return uint64(v.Sec)*1e6 + uint64(v.Usec) }
	return Reading{at: time.Now(), identity: fmt.Sprintf("driver:%d", os.Getpid()), usageUS: micros(r.Utime) + micros(r.Stime), peak: uint64(r.Maxrss) * 1024}, nil
}

func ContainerReading(pid int, id string) (Reading, error) {
	return readContainer(os.DirFS("/"), pid, id)
}

// Resolve the live container's scope by init PID. Match the complete
// ID so a remote Docker daemon or a recycled PID cannot silently
// attribute a different local process to the fixture.
func readContainer(root fs.FS, pid int, id string) (Reading, error) {
	if _, err := hex.DecodeString(id); err != nil || len(id) != 64 || pid <= 0 {
		return Reading{}, errors.New("invalid container identity")
	}
	raw, err := fs.ReadFile(root, fmt.Sprintf("proc/%d/cgroup", pid))
	if err != nil {
		return Reading{}, err
	}
	group, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "0::/")
	if !ok || !fs.ValidPath(group) || (path.Base(group) != id && path.Base(group) != "docker-"+id+".scope") {
		return Reading{}, errors.New("missing dedicated local Docker cgroup v2")
	}
	base := "sys/fs/cgroup/" + group + "/"
	cpu, err := fs.ReadFile(root, base+"cpu.stat")
	if err != nil {
		return Reading{}, err
	}
	var usage uint64
	if err = readCounts(string(cpu), map[string]*uint64{"usage_usec": &usage}); err != nil {
		return Reading{}, err
	}
	mem, err := fs.ReadFile(root, base+"memory.peak")
	if err != nil {
		return Reading{}, err
	}
	peak, err := strconv.ParseUint(strings.TrimSpace(string(mem)), 10, 64)
	if err != nil || peak == 0 {
		return Reading{}, errors.New("invalid container peak")
	}
	return Reading{at: time.Now(), identity: fmt.Sprintf("container:%d:%s", pid, group), usageUS: usage, peak: peak}, nil
}
