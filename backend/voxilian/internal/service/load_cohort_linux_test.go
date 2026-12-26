//go:build linux

package service

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/world"
)

func TestLoadCohortSample(t *testing.T) {
	m := cohortSample{}
	good := loadtest.Stats{Frames: 61, Bytes: 2500, Cells: 49, Inventory: 1, HP: 25}
	if err := m.add(world.ModeProcedural, time.Second, good); err != nil {
		t.Fatal(err)
	}
	good.Chunks, good.Frames, good.Bytes = 196, 257, 40000
	if err := m.add(world.ModeClassic, 2*time.Second, good); err != nil {
		t.Fatal(err)
	}
	if m.Joined != 2 || m.Longest != 2*time.Second || m.Bytes != 42500 || m.Frames != 318 || m.Cells != 98 || m.Chunks != 196 {
		t.Fatal(m)
	}
	other := m
	if err := m.add(world.ModeProcedural, time.Second, good); err == nil {
		t.Fatal("unexpected terrain")
	}
	for _, edit := range []func(*loadtest.Stats){
		func(s *loadtest.Stats) { s.Cells-- }, func(s *loadtest.Stats) { s.Chunks-- }, func(s *loadtest.Stats) { s.Frames = 1 }, func(s *loadtest.Stats) { s.Bytes = 1 }, func(s *loadtest.Stats) { s.Inventory = 0 }, func(s *loadtest.Stats) { s.HP = 0 },
	} {
		bad := good
		edit(&bad)
		if err := m.add(world.ModeClassic, time.Second, bad); err == nil {
			t.Fatal("invalid baseline", bad)
		}
	}
	if m != other {
		t.Fatal("partial sample included")
	}
}

// A fresh input on each returning connection must rotate exactly the
// right actor on every unaffected connection. Use a unique bearing
// per slot while holding the same location.
func (g *loadGroup) proveControl(t *testing.T, ctx context.Context, viewers []viewerTrace) {
	t.Helper()
	for i, a := range g.actors[g.active:] {
		if err := a.client.Move(ctx, proto.Move{InputSeq: 1, Yaw: uint16(100 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "all reconnects own the correct character", func() bool {
		for i, a := range g.actors {
			if err := a.client.Err(); err != nil {
				t.Fatal(i, err)
			}
			v := a.client.View()
			if i >= g.active {
				if v.LastInput != 1 || v.Entities[1].Angle != uint16(100+i-g.active) || v.Position != viewerStart(i-g.active) {
					return false
				}
				continue
			}
			for j, h := range viewers[i].handles {
				if e := v.Entities[h]; e.Entity != h || e.Angle != uint16(100+j) || e.Pos != viewerStart(j) {
					return false
				}
			}
		}
		return true
	})
}

func TestReconnectCohortPG(t *testing.T) {
	if os.Getenv("VOXILIAN_RECONNECT_DRILL") != "1" {
		t.Skip("requires isolated Linux cohort drill")
	}
	for _, mode := range []uint8{world.ModeClassic, world.ModeProcedural} {
		t.Run(modeLabel(mode), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			const active, viewers, waves = 32, 32, 3
			g := prepareWithViewers(t, ctx, mode, active, viewers, 4)
			p := limitedWorld(t, g, loadCPUs(t))
			defer g.close()
			g.join(t, ctx, p, 0, g.active, 16)
			g.checkEntry(t, p)
			if err := g.arm(ctx); err != nil {
				t.Fatal(err)
			}
			g.join(t, ctx, p, g.active, len(g.actors), 16)
			prior := g.checkViewers(t, p, nil)
			var samples [waves]cohortSample
			stage := g.playDuring(t, ctx, p, 24*time.Second, func() {
				for j := range samples {
					prior, samples[j] = g.rejoinCohort(t, ctx, p, mode, prior)
					g.progress(t)
				}
			})
			w := stage.Server
			if reasons := w.RecoveryFailures(len(g.actors), viewers*waves, ""); len(reasons) > 0 {
				t.Fatal(reasons)
			}
			if bad := stage.activityFailures(g.active); len(bad) > 0 {
				t.Fatal(bad)
			}
			var closed uint64
			for _, s := range samples {
				if s.Joined != viewers || s.Span < s.Longest || s.Span < time.Second || s.Retirement <= 0 || s.Cells != 49*viewers {
					t.Fatal(s)
				}
				closed += s.Cleared
			}
			if closed != w.Counters["vox_outbound_state_drops_total/closed"] {
				t.Fatal("state discarded outside known departures")
			}
			g.proveControl(t, ctx, prior)
			g.drain(t, p)
			audit, err := g.reconcile(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err = audit.check(len(g.actors), stage.Activity); err != nil {
				t.Fatal(err)
			}
			for i, s := range samples {
				t.Logf("wave %d %+v", i+1, s)
			}
			a := stage.Activity
			t.Logf("cohort %s ticks %.3f, inputs %d, chat %d, attacks %d, gifts %d, bank %d, ledger %d coins %d", modeLabel(mode), w.TickHz, a.Movement.Attempted, a.ChatSent, a.Swings, a.Transfers, a.Balances, audit.Ledger, audit.InitialCoins)
		})
	}
}
