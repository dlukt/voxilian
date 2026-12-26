//go:build unix

package service

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/world"
)

func TestLoadPhasesPG(t *testing.T) {
	if os.Getenv("VOXILIAN_LOAD_DRILL") != "1" {
		t.Skip("set VOXILIAN_LOAD_DRILL=1 for fixed-rate play")
	}
	for _, mode := range []uint8{world.ModeClassic, world.ModeProcedural} {
		t.Run(modeLabel(mode), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			g := prepareLoad(t, ctx, mode, 12, 2)
			p := g.game.start(t)
			defer g.close()
			g.join(t, ctx, p, 0, len(g.actors), 12)
			g.checkEntry(t, p)
			if err := g.arm(ctx); err != nil {
				t.Fatal(err)
			}
			for i, n := range []int{6, 8} {
				stage, err := g.measure(t, ctx, p, time.Duration(n)*time.Second, uint64(42+i))
				if err != nil {
					t.Fatal(err)
				}
				a, m := stage.Activity, stage.Server
				saves := m.Counters["voxilian_persistence_total/checkpoint/ok"]
				jobs := m.Histograms["vox_saver_lag_seconds/character"]
				t.Logf("stage %d, %.3f s, %.2f Hz, %d entity bytes, %d checkpoints and %d character saves, activity %+v", i, m.Seconds, m.TickHz, m.Out.Entities, saves, jobs.Count, a)
				if m.Seconds < float64(n) || saves == 0 || jobs.Count == 0 || m.Out.Entities == 0 || m.Out.Ready != 0 || m.Start.Sessions != 12 || m.End.Sessions != 12 {
					t.Fatal("missing measurements")
				}
				if a.Moving != 7 || a.Movement.Attempted != 28*n || a.InputEchoes < 7 || a.Hits+a.Misses != 2+i || a.Balances != 2 || a.Transfers != 3+i {
					t.Fatal("incomplete driver progress")
				}
			}
			if g.gifts != 7 || g.actors[4].bankOps != 4 {
				t.Fatal("wrong cumulative operations")
			}
			// A previous receipt must not make an incomplete run look healthy.
			g.actors[11].client.Close()
			if _, err := g.measure(t, ctx, p, 6*time.Second, 43); err == nil || !strings.Contains(err.Error(), "slot 11") {
				t.Fatal("lost client was not reported", err)
			}
			if g.drain(t, p) <= 0 {
				t.Fatal("missing shutdown time")
			}
			if result, err := g.reconcile(ctx); err != nil || result.Gifts != 7 || result.Deposits != 2 || result.Withdrawals != 2 {
				t.Fatal(result, err)
			}
		})
	}
}
