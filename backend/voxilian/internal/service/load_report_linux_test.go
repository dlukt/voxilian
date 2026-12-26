//go:build linux

package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/world"
)

type capacityOptions struct {
	Mode                                             string
	Players, Seconds, WarmupSeconds, SnapshotSeconds int
}

func capacityPlan(get func(string) string) (capacityOptions, error) {
	p := capacityOptions{Mode: get("VOXILIAN_LOAD_MODE"), Players: 16, Seconds: 120, WarmupSeconds: 10, SnapshotSeconds: 60}
	if p.Mode == "" {
		p.Mode = "classic"
	}
	if p.Mode != "classic" && p.Mode != "procedural" {
		return p, fmt.Errorf("unknown load mode")
	}
	for _, opt := range []struct {
		name   string
		v      *int
		lo, hi int
	}{
		{"PLAYERS", &p.Players, 8, 512}, {"SECONDS", &p.Seconds, 10, 86400}, {"WARMUP", &p.WarmupSeconds, 6, 300}, {"SNAPSHOT_SECONDS", &p.SnapshotSeconds, 1, 3600},
	} {
		if raw := get("VOXILIAN_LOAD_" + opt.name); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || strconv.Itoa(v) != raw || v < opt.lo || v > opt.hi {
				return p, fmt.Errorf("expected %s between %d and %d", opt.name, opt.lo, opt.hi)
			}
			*opt.v = v
		}
	}
	if p.SnapshotSeconds > p.Seconds {
		return p, fmt.Errorf("snapshot period exceeds measured play")
	}
	return p, nil
}

type loadAdmission struct {
	outsideGame
	StartedUTC                      time.Time
	ScrapeStart, ScrapeEnd, Elapsed time.Duration
	Latency                         []time.Duration // One per login, excludes credential pacing.
	Server                          loadtest.Window
	Usage                           loadtest.Usage
}

type capacityReport struct {
	Version                 int
	Scenario, Phase         string
	StartedUTC, FinishedUTC time.Time
	Plan                    capacityOptions
	WorldSeed               uint64
	WorldVersion            uint32
	Build                   loadBuild
	Host                    loadMachine
	Limits                  loadtest.Limits
	Database                loadDatabase
	Admission               loadAdmission
	Warmup, Measured        measuredLoad
	Drain                   time.Duration
	Audit                   auditTotals
	Problems                []string
}

func (r capacityReport) success() bool { return r.Phase == "complete" && len(r.Problems) == 0 }

func (r capacityReport) record() (string, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x %s", sha256.Sum256(body), body), nil
}

func entryFailures(w loadtest.Window, n int, mode string) []string {
	bad := w.CounterFailures()
	if w.Start.Sessions != 0 || w.End.Sessions != uint64(n) {
		bad = append(bad, "incorrect session count during entry")
	}
	chunks := 0
	if mode == "classic" {
		chunks = 49 * world.ChunksPerCell
	}
	for _, check := range []struct {
		key  string
		each int
	}{
		{"in/100", 1}, {"out/200", 1}, {"out/217", 1}, {"out/203", 49}, {"out/218", chunks}, {"out/219", 1},
	} {
		if v, ok := w.Counters["voxilian_ws_frames_total/"+check.key]; !ok || v != uint64(n*check.each) {
			bad = append(bad, fmt.Sprintf("entry %s got %d expected %d", check.key, v, n*check.each))
		}
	}
	return bad
}

func (r *capacityReport) admit(t *testing.T, ctx context.Context, g *loadGroup, p *binaryProcess, cpus loadtest.CPUs) {
	t.Helper()
	read := func() loadtest.ScopeSample {
		s, err := cpus.Read(p.cmd.Process.Pid)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	finish := g.startMeter(t, ctx)
	a := &r.Admission
	start := read()
	r.Limits = start.Limits
	b := boundary(t, p)
	a.StartedUTC, a.ScrapeStart = b.at.UTC(), b.latency
	began := time.Now()
	g.join(t, ctx, p, 0, len(g.actors), 16)
	a.Elapsed = time.Since(began)
	for _, slot := range g.actors {
		a.Latency = append(a.Latency, slot.entry)
	}
	g.checkEntry(t, p)
	if err := g.arm(ctx); err != nil {
		t.Fatal(err)
	}
	end := boundary(t, p)
	a.ScrapeEnd = end.latency
	var err error
	a.Usage, err = loadtest.BudgetUsed(start, read())
	a.outsideGame = finish()
	if err != nil {
		t.Fatal(err)
	}
	a.Server, err = loadtest.Between(b.snapshot, end.snapshot, end.at.Sub(b.at))
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range entryFailures(a.Server, len(g.actors), r.Plan.Mode) {
		r.Problems = append(r.Problems, "admission "+problem)
	}
	if a.Usage.MaxEvents+a.Usage.OOM+a.Usage.Killed != 0 {
		r.Problems = append(r.Problems, "admission memory pressure")
	}
}

// TestCapacityPG reports the furthest phase reached even on t.Fatal.
// The only exported diagnostics are bounded counters and known checks.
// The caller treats an incomplete report or missing footer as a failed run.
func TestCapacityPG(t *testing.T) {
	if os.Getenv("VOXILIAN_CAPACITY") != "1" {
		t.Skip("set VOXILIAN_CAPACITY=1 for the isolated Linux load drill")
	}
	plan, err := capacityPlan(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	r := capacityReport{Version: 2, Scenario: "mixed", Phase: "setup", Plan: plan, StartedUTC: time.Now().UTC(), Problems: []string{}}
	defer func() {
		r.FinishedUTC = time.Now().UTC()
		if t.Failed() {
			r.Problems = append(r.Problems, "interrupted during "+r.Phase)
		}
		out, err := r.record()
		if err != nil {
			t.Error(err)
			return
		}
		fmt.Println("VOXILIAN_RESULT", out)
		if !r.success() {
			t.Errorf("phase %s, problems %v", r.Phase, r.Problems)
		}
	}()
	cpus := loadCPUs(t)
	r.Host = loadHost(t)
	mode := uint8(world.ModeClassic)
	if plan.Mode == "procedural" {
		mode = world.ModeProcedural
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Duration(plan.Seconds+plan.WarmupSeconds+300)*time.Second)
	defer cancel()
	g := prepareLoad(t, ctx, mode, plan.Players, plan.SnapshotSeconds)
	r.Build = loadIdentity(t, g.game.path)
	r.WorldSeed, r.WorldVersion = g.actors[0].profile.World.Seed, world.Version
	r.Database = g.database
	p := limitedWorld(t, g, cpus)
	defer g.close()
	r.Phase = "admission"
	r.admit(t, ctx, g, p, cpus)
	outcome := "complete"
	for _, stage := range []struct {
		name    string
		dest    *measuredLoad
		seconds int
		seed    uint64
		saves   bool
	}{
		{"warmup", &r.Warmup, plan.WarmupSeconds, 42, false},
		{"measured", &r.Measured, plan.Seconds, 43, true},
	} {
		r.Phase = stage.name
		*stage.dest, err = g.measureLimited(t, ctx, p, cpus, time.Duration(stage.seconds)*time.Second, stage.seed)
		if stage.dest.Server.Seconds > 0 {
			for _, s := range stage.dest.failures(plan.Players, stage.saves) {
				r.Problems = append(r.Problems, r.Phase+" "+s)
			}
		} else {
			r.Problems = append(r.Problems, r.Phase+" window unavailable")
		}
		if err != nil {
			outcome = r.Phase
			r.Problems = append(r.Problems, r.Phase+" interrupted")
			t.Logf("stage %s failed: %v", r.Phase, err)
			break
		}
	}
	r.Phase = "drain"
	r.Drain = g.drain(t, p)
	r.Phase = "reconciliation"
	r.Audit, err = g.reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Audit.check(plan.Players, r.Warmup.Activity, r.Measured.Activity); err != nil {
		t.Fatal(err)
	}
	r.Phase = outcome
}
