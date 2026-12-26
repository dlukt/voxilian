package gateway

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/oidctest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/world"
)

func exerciseKeycloakOperators(t *testing.T, v auth.Validator, player, operator oidctest.Tokens) {
	ctx := t.Context()
	clk := simtest.NewClock(time.Now())
	started := make(chan struct{})
	release := make(chan struct{})
	var checkpoints atomic.Int32
	checkpoint := func(ctx context.Context) error {
		if checkpoints.Add(1) != 1 {
			return errors.New("checkpoint failure")
		}
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
			return context.DeadlineExceeded
		}
	}
	svc := admin.Service{Ready: func() bool { return true }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	g := newStreamJourneyWithCheckpoint(t, world.Info{Mode: world.ModeProcedural, Version: 1, Seed: 125}, player.Subject, ServerDeps{Now: clk.Now, Validator: v, Admin: svc}, checkpoint)
	g.gate.fired.Store(true)
	login := func(token string) (*websocket.Conn, *wsRecorder) {
		t.Helper()
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(g.ts.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.CloseNow() })
		rec := newWSRecorder(c)
		sendIntent(t, c, proto.OpcodeHello, 1, proto.Hello{AccessToken: token}.Encode)
		eventually(t, "welcome", func() bool { return rec.count(proto.OpcodeWelcome) == 1 })
		return c, rec
	}
	play, observed := login(player.AccessToken)
	sendIntent(t, play, proto.OpcodeEnterWorld, 2, proto.EnterWorld{Slot: 0}.Encode)
	g.drain(t, observed, func() bool { return observed.count(proto.OpcodeStatGroup) >= 2 })
	user, ok := g.reg.GetByCharacter(g.character)
	if !ok || user.Admin || user.State != session.StateInWorld {
		t.Fatal("unexpected player role")
	}
	op, replies := login(operator.AccessToken)
	expect := func(rec *wsRecorder, n int, seq uint32, status admin.Status) {
		t.Helper()
		eventually(t, "operator reply", func() bool { return rec.count(221) >= n })
		_, d, err := proto.DecodeFrame(rec.of(221)[n-1].raw)
		if err != nil {
			t.Fatal(err)
		}
		msg, err := proto.DecodeAdminResult(d)
		if err != nil || msg.RequestSeq != seq || msg.Status != uint8(status) {
			t.Fatal(seq, msg, status, err)
		}
	}
	sendIntent(t, play, 127, 3, proto.AdminCommand{Args: []string{"save-now"}}.Encode)
	expect(observed, 1, 3, admin.Denied)
	if checkpoints.Load() != 0 {
		t.Fatal("ordinary account reached checkpoint")
	}
	sendIntent(t, op, 127, 2, proto.AdminCommand{Args: []string{"save-now"}}.Encode)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no checkpoint")
	}
	if replies.count(221) != 0 {
		t.Fatal("success before flush")
	}
	close(release)
	expect(replies, 1, 2, admin.Success)
	seq := uint32(2)
	issue := func(want admin.Status, args ...string) {
		t.Helper()
		seq++
		clk.Advance(time.Second)
		sendIntent(t, op, 127, seq, proto.AdminCommand{Args: args}.Encode)
		expect(replies, int(seq-1), seq, want)
	}
	issue(admin.Unavailable, "save-now")
	issue(admin.Denied, "give", player.Subject, "0", "3", "10")
	issue(admin.Invalid, "teleport", player.Subject, "0", "512", "0")
	issue(admin.Success, "teleport", player.Subject, "0", "104", "28")
	eventually(t, "teleport to combat area", func() bool {
		for _, f := range observed.of(205) {
			m := f.decodeEntityMove(t)
			if m.Entity == 1 && m.Pos == (proto.Position{X: 104000, Z: 28000}) {
				return true
			}
		}
		return false
	})
	issue(admin.Invalid, "spawn", "1001", "0", "0")
	issue(admin.Success, "spawn", "1001", "105", "28")
	if pop, err := g.engine.EnqueuePopulation(ctx); err != nil || pop.Active != 149 {
		t.Fatal(pop, err)
	}
	eventually(t, "temporary creature visible", func() bool {
		for _, f := range observed.of(204) {
			_, d, err := proto.DecodeFrame(f.raw)
			if err != nil {
				t.Fatal(err)
			}
			m, err := proto.DecodeEntityCreate(d)
			if err == nil && m.Entity.Proto == 1001 && m.Entity.Pos == (proto.Position{X: 105000, Z: 28000}) {
				return true
			}
		}
		return false
	})
	issue(admin.Success, "ban", player.Subject, "0", "operator test")
	eventually(t, "player disconnected", observed.isClosed)
	g.checkRetired(t, user.ID)
	if observed.count(221) != 1 {
		t.Fatal("private reply leaked")
	}
	issue(admin.Success, "grant", "access", player.Subject)
	login(player.AccessToken)
}
