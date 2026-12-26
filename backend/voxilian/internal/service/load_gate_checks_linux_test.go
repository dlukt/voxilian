//go:build linux

package service

import (
	"context"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/world"
)

func TestLoadGatesPG(t *testing.T) {
	if os.Getenv("VOXILIAN_LIMIT_DRILL") != "1" {
		t.Skip("requires isolated CPU and memory controls")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	g := prepareLoad(t, ctx, world.ModeProcedural, 16, 2)
	cpus := loadCPUs(t)
	p := limitedWorld(t, g, cpus)
	defer g.close()
	g.join(t, ctx, p, 0, len(g.actors), 16)
	g.checkEntry(t, p)
	if err := g.arm(ctx); err != nil {
		t.Fatal(err)
	}
	measured, err := g.measureLimited(t, ctx, p, cpus, 8*time.Second, 42)
	if err != nil {
		t.Fatal(err)
	}
	g.drain(t, p)
	report, err := g.reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if problems := measured.failures(16, true); len(problems) != 0 {
		t.Fatal(problems)
	}
	if err := report.check(16, measured.Activity); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, match string
		alter       func(*measuredLoad)
	}{
		{"short interval", "duration", func(m *measuredLoad) { m.Server.Seconds-- }},
		{"bad tail", "p99", func(m *measuredLoad) { m.Server.TickP99OK = false }},
		{"missed ticks", "cadence", func(m *measuredLoad) { m.Server.CadenceOK = false }},
		{"unexpected logout", "session", func(m *measuredLoad) { m.Server.End.Sessions-- }},
		{"full queue", "fanout", func(m *measuredLoad) { m.Server.End.FanoutDepth = m.Server.End.FanoutCapacity }},
		{"input skipped", "driver", func(m *measuredLoad) { m.Activity.Movement.Skipped++ }},
		{"stationary", "movement", func(m *measuredLoad) { m.Activity.Moving-- }},
		{"incomplete bank response", "bank", func(m *measuredLoad) { m.Activity.Balances-- }},
		{"chat not delivered", "speech", func(m *measuredLoad) { m.Activity.ChatEchoes-- }},
		{"missing hit feedback", "combat", func(m *measuredLoad) { m.Activity.Swings++ }},
		{"pressure", "memory", func(m *measuredLoad) { m.Usage.MaxEvents++ }},
		{"missing budget", "resource", func(m *measuredLoad) { m.Usage.Seconds = 0 }},
		{"incomplete registry", "missing", func(m *measuredLoad) { delete(m.Server.Counters, "voxilian_fanout_movement_drops_total") }},
		{"missing lag", "saver", func(m *measuredLoad) { delete(m.Server.Histograms, "vox_saver_lag_seconds/character") }},
		{"no checkpoint", "checkpoint", func(m *measuredLoad) { m.Server.Counters["voxilian_persistence_total/checkpoint/ok"] = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := measured.copy()
			tc.alter(&changed)
			if bad := strings.Join(changed.failures(16, true), "; "); !strings.Contains(bad, tc.match) {
				t.Fatal(bad)
			}
		})
	}
	for _, key := range []string{"voxilian_sim_ingress_total/full", "voxilian_tick_held_total", "vox_session_drops_total/write_timeout", "vox_outbound_state_drops_total/closed", "voxilian_persistence_total/checkpoint/failed", "voxilian_fanout_movement_drops_total", "voxilian_ws_errors_total/5", "voxilian_store_stale_revision_total/item", "voxilian_movement_anomalies_total/invalid_candidate"} {
		changed := measured.copy()
		changed.Server.Counters[key] = 1
		if bad := strings.Join(changed.failures(16, true), "; "); !strings.Contains(bad, key) {
			t.Error(key, bad)
		}
	}
	report.Packed++
	if err := report.check(16, measured.Activity); err == nil {
		t.Fatal("unbalanced coins")
	}
}
func (m measuredLoad) copy() measuredLoad {
	m.Server.Counters = maps.Clone(m.Server.Counters)
	m.Server.Histograms = maps.Clone(m.Server.Histograms)
	return m
}
