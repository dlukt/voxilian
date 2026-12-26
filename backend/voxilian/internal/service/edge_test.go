package service

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	limit := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(limit) {
			t.Fatal("timed out waiting for", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestWorldEdgePG(t *testing.T) {
	t.Run("classic", func(t *testing.T) { exerciseEdge(t, world.ModeClassic) })
	t.Run("procedural", func(t *testing.T) { exerciseEdge(t, world.ModeProcedural) })
}

func exerciseEdge(t *testing.T, mode uint8) {
	t.Helper()
	f := serviceFixture(t)
	if mode == world.ModeProcedural {
		f.cfg.World.Mode = "procedural"
		f.cfg.World.Seed = 1<<63 + 325
	}
	r, err := assemble(t.Context(), f.boot(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.live.Close)
	runTestOwner(t, r)
	edge, err := r.newEdge()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(edge.Close)
	ts := httptest.NewServer(edge)
	t.Cleanup(ts.Close)
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	ctx, stop := context.WithTimeout(t.Context(), 25*time.Second)
	defer stop()
	token := f.token(t, "finch", false)
	c := connectClient(t, ctx, url)
	defer c.conn.CloseNow()
	c.send(proto.OpcodeHello, proto.Hello{AccessToken: "wrong"}.Encode)
	msg, err := proto.DecodeErrorMessage(c.until(proto.OpcodeError))
	if err != nil || msg.Code != proto.ErrorCodeSessionExpired {
		t.Fatal(msg, err)
	}
	w := c.hello(token)
	if w.Chunk != 16 || w.AOIRadius != 96 || w.ServerTimeMs == 0 || !slices.Equal(w.TickRates, []uint16{uint16(f.cfg.TickHz)}) ||
		w.World != (proto.WorldInfo{Mode: mode, Seed: f.cfg.World.Seed, Version: world.Version}) {
		t.Fatal(w)
	}
	c.admin(admin.Denied, "save-now")
	c.create("Finch")
	c.list("Finch")
	start := c.enter()
	if start != (proto.Position{}) || (c.counts[proto.OpcodeChunkFragment] != 0) != (mode == world.ModeClassic) || c.counts[proto.OpcodeShopList] == 0 || c.counts[proto.OpcodeCellSnapshot] != 49 {
		t.Fatal(start, c.counts)
	}
	c.say("Hello from Saltwind")
	c.send(proto.OpcodeSafetyToggle, proto.SafetyToggle{}.Encode)
	c.until(proto.OpcodeStatGroup)
	if moving := c.move(100, sim.MoveDirRight); moving.X <= 0 {
		t.Fatal(moving)
	}
	end := c.move(101, 0)
	if end.X <= 0 {
		t.Fatal("no movement")
	}
	op := connectClient(t, ctx, url)
	defer op.conn.CloseNow()
	op.hello(f.token(t, "operator", true))
	op.admin(admin.Success, "save-now")
	a, err := r.store.AccountID(ctx, "finch")
	if err != nil {
		t.Fatal(err)
	}
	char, err := r.characters.FindBySlot(ctx, a, 0)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := r.store.LoadPlayerBootstrapRecovery(ctx, char.ID)
	if err != nil || saved.PosX != int64(end.X) || saved.ExpectedRevision == 0 {
		t.Fatal(saved.PosX, end, err)
	}
	c.send(proto.OpcodeLeaveWorld, proto.LeaveWorld{}.Encode)
	c.list("Finch")
	if r.presence.Len() != 0 || r.saver.TrackedCount() != 0 {
		t.Fatal("leaked player")
	}
	if recovered := c.enter(); recovered != end {
		t.Fatal(recovered, end)
	}
	c.conn.CloseNow()
	op.conn.CloseNow()
	waitFor(t, "world release", func() bool { return r.sessions.Len() == 0 && r.presence.Len() == 0 && r.saver.TrackedCount() == 0 })
	assertMetrics(t, r, `voxilian_persistence_total{operation="save_now",outcome="ok"} 1`, `voxilian_persistence_total{operation="retirement",outcome="ok"} 2`, `voxilian_ws_frames_total{direction="out",opcode="219"} 2`)
}
