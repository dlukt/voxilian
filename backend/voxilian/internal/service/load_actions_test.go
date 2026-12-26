//go:build unix

package service

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/world"
)

func TestLoadActionsPG(t *testing.T) {
	if os.Getenv("VOXILIAN_LOAD_DRILL") != "1" {
		t.Skip("set VOXILIAN_LOAD_DRILL=1 for fixed-rate play")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	g := prepareLoad(t, ctx, world.ModeProcedural, 12, 2)
	p := g.game.start(t)
	defer g.close()
	g.join(t, ctx, p, 0, len(g.actors), 12)
	g.checkEntry(t, p)
	if err := g.arm(ctx); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	activity, err := g.drive(ctx, start, 6*time.Second, 42)
	if err != nil {
		t.Fatal(err)
	}
	if err = g.confirm(ctx, &activity); err != nil {
		t.Fatal(err)
	}
	a := activity.Activity
	t.Logf("activity %+v", a)
	if time.Since(start) < 6*time.Second || a.Movement.Planned != 168 || a.Movement.Attempted != 168 || a.InputEchoes < 7 || a.Walkers != 7 || a.Moving != 7 || a.ChatSent == 0 || a.ChatSent != a.ChatEchoes || a.ChatReceived <= a.ChatSent {
		t.Fatal("motion or speech", a)
	}
	if a.Gifts.Attempted != 3 || a.Transfers != 3 || g.gifts != 3 || a.Banking.Attempted != 2 || a.Balances != 2 || g.actors[4].bankOps != 2 {
		t.Fatal("durable play", a)
	}
	if a.Sparring.Attempted != 2 || a.Swings != 2 || a.Hits+a.Misses != 2 {
		t.Fatal("combat", a)
	}
	cancelDrive, stop := context.WithCancel(ctx)
	stop()
	if _, err = g.drive(cancelDrive, time.Now(), 6*time.Second, 42); err == nil {
		t.Fatal("accepted canceled stage")
	}
	p.signal(t, syscall.SIGTERM, true)
	if result, err := g.reconcile(ctx); err != nil || result.Gifts != 3 || result.Deposits != 1 || result.Withdrawals != 1 {
		t.Fatal(result, err)
	}
}
