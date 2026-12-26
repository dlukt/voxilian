package service

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/observe"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

func (c *binaryClient) motion(input uint32, stopped bool) proto.EntityMove {
	c.t.Helper()
	for {
		m, err := proto.DecodeEntityMove(c.until(proto.OpcodeEntityMove))
		if err != nil {
			c.t.Fatal(err)
		}
		if m.Entity == 1 && m.LastProcessedInputSeq == input && (m.Speed == 0) == stopped {
			return m
		}
	}
}

// Exercise the live workers and edge. A real PG row lock parks one
// admitted purchase across the probe failure. Only the probe result
// and grace clock are controlled, so even an illicit retry could commit.
func TestServingWorldOutageContentionPG(t *testing.T) {
	f := serviceFixture(t)
	f.cfg.World.Mode = "procedural"
	f.cfg.SnapshotIntervalSeconds = 60
	b := f.boot(t)
	var offline atomic.Bool
	clock := simtest.NewClock(time.Unix(5000, 0))
	status := observe.NewReadiness()
	b.metrics = observe.New(status)
	b.availability = observe.NewAvailability(status, func(ctx context.Context) error {
		if offline.Load() {
			return errors.New("offline")
		}
		return b.store.Ping(ctx)
	}, clock.Now)
	g := startTestGame(t, b)
	ts := httptest.NewServer(g.edge)
	defer ts.Close()
	_, id := g.newCharacterForTest(t, "finch", "Finch")
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	c := connectClient(t, ctx, url)
	defer c.conn.CloseNow()
	c.hello(f.token(t, "finch", false))
	c.enter()
	op := connectClient(t, ctx, url)
	defer op.conn.CloseNow()
	op.hello(f.token(t, "warden", true))
	lock, err := pgx.Connect(ctx, g.cfg.PGDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close(context.Background())
	tx, err := lock.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, "SELECT id FROM characters WHERE id=$1 FOR UPDATE", id); err != nil {
		t.Fatal(err)
	}
	query, err := pgx.Connect(ctx, g.cfg.PGDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer query.Close(context.Background())
	buy := proto.Buy{Vendor: c.fletcher(), Listing: 2201, Qty: 1}
	c.send(proto.OpcodeBuy, buy.Encode)
	waitFor(t, "in-flight purchase", func() bool {
		var blocked bool
		if err := query.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1::int=ANY(pg_blocking_pids(pid)))`, int32(lock.PgConn().PID())).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		return blocked
	})
	offline.Store(true)
	waitFor(t, "probe failure", func() bool { return !g.availability.Ready() })
	op.admin(admin.Unavailable, "save-now")
	op.send(proto.OpcodeReauth, proto.Reauth{AccessToken: f.token(t, "warden", false)}.Encode)
	op.until(proto.OpcodeReauthOK)
	op.admin(admin.Denied, "save-now")
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	inv, err := proto.DecodeInventoryDelta(c.until(proto.OpcodeInventoryDelta))
	if err != nil {
		t.Fatal(err)
	}
	checkPurchase(t, inv.Items, 1)
	c.send(proto.OpcodeBuy, buy.Encode)
	c.expectError(proto.ErrorCodeRetry)

	c.send(proto.OpcodeMove, proto.Move{InputSeq: 1, HeldDirs: sim.MoveDirRight, RunFlag: 1}.Encode)
	moving := c.motion(1, false)
	if moving.Speed != sim.WalkSpeedWire || moving.Pos.X <= 0 {
		t.Fatal(moving)
	}
	clock.Advance(time.Minute)
	stopped := c.motion(1, true)
	if stopped.Pos.X < moving.Pos.X || g.availability.AllowMovement() {
		t.Fatal(stopped)
	}
	tick := g.engine.CurrentTick()
	c.send(proto.OpcodeMove, proto.Move{InputSeq: 2, HeldDirs: sim.MoveDirRight}.Encode)
	c.expectError(proto.ErrorCodeRetry)
	if g.engine.CurrentTick() != tick {
		t.Fatal("clock advanced during hold")
	}
	offline.Store(false)
	waitFor(t, "probe recovery", g.availability.Ready)
	op.admin(admin.Denied, "save-now")
	if pos := c.move(2, 0); pos != stopped.Pos {
		t.Fatal("replayed motion", pos, stopped.Pos)
	}
	c.say("Returned")
	if err := g.shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if g.saver.TrackedCount() != 0 || g.sessions.Len() != 0 || g.presence.Len() != 0 {
		t.Fatal("incomplete retirement")
	}
	next, err := store.Open(ctx, f.cfg.PGDSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	saved, err := next.LoadPlayerBootstrapRecovery(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[int32]int32{}
	for _, it := range saved.Items {
		counts[it.ProtoID] += it.Qty
	}
	if saved.PosX != int64(stopped.Pos.X) || len(counts) != 3 || counts[1] != 1 || counts[2] != 300 || counts[2201] != 20 {
		t.Fatal("wrong durable position or purchase count", saved.PosX, stopped.Pos.X, counts)
	}
}
