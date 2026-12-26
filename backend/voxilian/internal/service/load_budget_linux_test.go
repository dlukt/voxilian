//go:build linux

package service

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/world"
)

func loadCPUs(t *testing.T) loadtest.CPUs {
	t.Helper()
	s := os.Getenv("VOXILIAN_LOAD_CPUS")
	if s == "" {
		s = "2,4"
	}
	pair, err := loadtest.CPUSet(s)
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

func limitedWorld(t *testing.T, g *loadGroup, cpus loadtest.CPUs) *binaryProcess {
	t.Helper()
	p := g.game.startWith(t, func(cmd *exec.Cmd) error { return cpus.Limit(cmd) })
	if _, err := cpus.Read(p.cmd.Process.Pid); err != nil {
		t.Fatal("unverified game resource controls", err)
	}
	return p
}

func TestLimitedWorldPG(t *testing.T) {
	if os.Getenv("VOXILIAN_LIMIT_DRILL") != "1" {
		t.Skip("requires a user systemd instance with delegated cgroup limits")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cpus := loadCPUs(t)
	if _, err := cpus.Read(os.Getpid()); err == nil {
		t.Fatal("unconstrained test driver recognized")
	}
	g := prepareLoad(t, ctx, world.ModeClassic, 16, 2)
	p := limitedWorld(t, g, cpus)
	defer g.close()
	g.join(t, ctx, p, 0, len(g.actors), 16)
	g.checkEntry(t, p)
	if err := g.arm(ctx); err != nil {
		t.Fatal(err)
	}
	a, err := cpus.Read(p.cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = g.measure(t, ctx, p, 6*time.Second, 42); err != nil {
		t.Fatal(err)
	}
	b, err := cpus.Read(p.cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	usage, err := loadtest.BudgetUsed(a, b)
	if err != nil || usage.Cores <= 0 || usage.Cores > 2.05 || usage.MemoryPeak <= 0 || usage.MemoryEnd <= 0 || usage.MemoryEnd > usage.MemoryPeak || usage.OOM != 0 || usage.Killed != 0 || usage.MaxEvents != 0 {
		t.Fatal(usage, err)
	}
	t.Logf("verified game budget %+v, measured %+v", b.Limits, usage)
	g.drain(t, p)
	if _, err := g.reconcile(ctx); err != nil {
		t.Fatal(err)
	}
}
