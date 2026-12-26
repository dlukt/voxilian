//go:build unix

package service

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/gateway"
	"github.com/dlukt/voxilian/internal/world"
)

func TestLoadRenewalPG(t *testing.T) {
	if os.Getenv("VOXILIAN_LOAD_DRILL") != "1" {
		t.Skip("set VOXILIAN_LOAD_DRILL=1 for active group renewal")
	}
	runRenewal(t, 32, 8*time.Second, true)
}

func TestLoadBeyondExpiryPG(t *testing.T) {
	if os.Getenv("VOXILIAN_LONG_RENEWAL") != "1" {
		t.Skip("set VOXILIAN_LONG_RENEWAL=1 for play past the original authorization deadline")
	}
	runRenewal(t, 16, 5*time.Minute+gateway.ReauthGrace+12*time.Second, false)
}

func runRenewal(t *testing.T, n int, d time.Duration, early bool) {
	ctx, cancel := context.WithTimeout(t.Context(), d+time.Minute)
	defer cancel()
	g := prepareLoad(t, ctx, world.ModeProcedural, n, 5)
	p := g.game.start(t)
	defer g.close()
	start := time.Now()
	g.join(t, ctx, p, 0, n, n)
	g.checkEntry(t, p)
	if n > 24 && time.Since(start) < time.Second {
		t.Fatal("shared peer budget")
	}
	if err := g.arm(ctx); err != nil {
		t.Fatal(err)
	}
	var lastExpiry time.Time
	for i, exp := range g.expiry {
		if exp.After(lastExpiry) {
			lastExpiry = exp
		}
		if early {
			g.renewAt[i] = time.Now().Add(2 * time.Second)
		}
	}
	stage, err := g.measure(t, ctx, p, d, 257)
	if err != nil {
		t.Fatal(err)
	}
	if stage.Activity.Renewals != n || stage.Activity.Renewed != n || stage.Server.Counters["voxilian_ws_frames_total/out/201"] != uint64(n) {
		t.Fatal(stage.Activity)
	}
	if !early && time.Now().Before(lastExpiry.Add(gateway.ReauthGrace)) {
		t.Fatal("missed original deadline")
	}
	for i, a := range g.actors {
		if a.client.Stats().Reauths != 1 || a.client.Err() != nil || !g.expiry[i].After(time.Now()) {
			t.Fatal("renewal", i)
		}
	}
	g.drain(t, p)
	result, err := g.reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%.3fs at %.2f Hz, renewed %d active sessions, %d confirmed attacks, %d movements, audit %+v", stage.Server.Seconds, stage.Server.TickHz, stage.Activity.Renewed, stage.Activity.Swings, stage.Activity.InputEchoes, result)
}
