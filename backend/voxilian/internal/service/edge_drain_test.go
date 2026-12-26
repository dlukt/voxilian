package service

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

func TestDrainingWorldDuringTerrainPG(t *testing.T) {
	f := serviceFixture(t)
	r, err := assemble(t.Context(), f.boot(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.live.Close)
	runTestOwner(t, r)
	_, id := r.newCharacterForTest(t, "finch", "Finch")
	_, other := r.newCharacterForTest(t, "raven", "Raven")
	edge, err := r.newEdge()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := edge.CloseConnections(ctx); err != nil {
			t.Error(err)
		}
		if err := edge.WaitIdle(ctx); err != nil {
			t.Error(err)
		}
	})
	ts := httptest.NewServer(edge)
	t.Cleanup(ts.Close)
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	client, done := context.WithTimeout(t.Context(), 15*time.Second)
	defer done()
	c := connectClient(t, client, url)
	c.hello(f.token(t, "finch", false))
	c.enter()
	c.move(41, sim.MoveDirRight)
	end := c.move(42, 0)
	if end.X <= 0 {
		t.Fatal(end)
	}
	live := r.saver.TrackedCount()
	loading := connectClient(t, client, url)
	loading.hello(f.token(t, "raven", false))
	loading.send(proto.OpcodeEnterWorld, proto.EnterWorld{}.Encode)
	loading.until(proto.OpcodeChunkFragment)
	if live == 0 || r.saver.TrackedCount() <= live || r.presence.Len() != 1 {
		t.Fatal("not staged")
	}
	idle := connectClient(t, client, url)
	ctx, cancel := context.WithTimeout(client, 3*time.Second)
	defer cancel()
	r.availability.Drain()
	edge.StopAdmission()
	if err = edge.WaitIdle(ctx); err != nil {
		t.Fatal("terrain transfer awaited a frozen tick", err)
	}
	m, err := proto.DecodeErrorMessage(loading.until(proto.OpcodeError))
	if err != nil || m.Code != proto.ErrorCodeRetry || loading.counts[proto.OpcodeWorldReady] != 0 {
		t.Fatal("published partial world", m, err)
	}
	if r.saver.TrackedCount() != live || r.presence.Len() != 1 || r.sessions.Len() != 3 || r.sessions.GuardCount() != 0 {
		t.Fatal("failed rollback or premature disconnect", r.saver.TrackedCount(), live, r.sessions.Len())
	}
	if _, ok := r.sessions.GetByCharacter(other); ok {
		t.Fatal("stale entry binding")
	}
	if err = r.players.Quiesce(ctx); err != nil {
		t.Fatal(err)
	}
	if err = edge.reaper.ReapAll(ctx); err != nil {
		t.Fatal(err)
	}
	if err = r.saver.FlushAll(ctx); err != nil {
		t.Fatal(err)
	}
	if r.sessions.Len() != 0 || r.presence.Len() != 0 || r.saver.TrackedCount() != 0 || r.sessions.GuardCount() != 0 {
		t.Fatal("incomplete retirement")
	}
	saved, err := r.store.LoadPlayerBootstrapRecovery(ctx, id)
	if err != nil || saved.PosX != int64(end.X) || saved.ExpectedRevision == 0 {
		t.Fatal("lost dirty player", saved.PosX, end, err)
	}
	assertMetrics(t, r, "voxilian_ws_sessions 3")
	if err = edge.CloseConnections(ctx); err != nil {
		t.Fatal(err)
	}
	assertMetrics(t, r, "voxilian_ws_sessions 0")
	if _, _, err = idle.conn.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatal("idle socket not closed", err)
	}
}
