package gateway_test

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/gateway"
	"github.com/dlukt/voxilian/internal/proto"
)

func sendAdmin(t *testing.T, c *websocket.Conn, seq uint32, args ...string) {
	t.Helper()
	sendFrame(t, c, proto.Header{Opcode: proto.OpcodeAdminCommand, MsgVersion: proto.MessageVersion1, Seq: seq}, func(e *proto.Encoder) error {
		if args == nil {
			e.U16(6)
		} else {
			proto.AdminCommand{Args: args}.Encode(e)
		}
		return e.Err()
	})
}

func expectAdmin(t *testing.T, c *websocket.Conn, seq uint32, want admin.Status) {
	t.Helper()
	h, d := readFrame(t, c)
	if h.Opcode != proto.OpcodeAdminResult || h.MsgVersion != proto.MessageVersion1 {
		t.Fatalf("admin reply %+v", h)
	}
	m, err := proto.DecodeAdminResult(d)
	if err != nil || m.RequestSeq != seq || m.Status != uint8(want) {
		t.Fatalf("reply %+v %v, want %d/%s", m, err, seq, want)
	}
}

func TestPrivateOperatorDispatch(t *testing.T) {
	f := newFixture(t)
	f.validator.ids["operator"] = auth.Identity{Sub: "test-sub", ExpiresAt: f.exp1, Admin: true}
	var runs atomic.Int32
	svc := admin.Service{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Ready:  func() bool { return true },
		Execute: func(ctx context.Context, a admin.Actor, c admin.Command) admin.Result {
			if a.AccountID != 42 || a.Subject != "test-sub" || c.Action != admin.SaveNow {
				t.Error("unexpected dispatch")
			}
			runs.Add(1)
			return admin.Result{Status: admin.Success}
		},
	}
	srv := gateway.NewServer(gateway.ServerDeps{Registry: f.reg, Now: f.clock.Now, Schedule: f.sched.schedule, Accounts: f.accounts, Validator: f.validator, Admin: svc, Handler: f.handler})
	t.Cleanup(srv.Close)
	f.ts = httptest.NewServer(srv)
	t.Cleanup(f.ts.Close)
	c := f.dial(t)
	sendAdmin(t, c, 1, "save-now")
	if _, m := readError(t, c); m.Code != proto.ErrorCodeBadState {
		t.Error(m)
	}
	sendHello(t, c, "tok", 2, 0)
	readFrame(t, c)
	// No structural or semantic oracle for unprivileged sessions.
	sendAdmin(t, c, 3)
	expectAdmin(t, c, 3, admin.Denied)
	sendAdmin(t, c, 4, "save-now")
	expectAdmin(t, c, 4, admin.Denied)
	sendReauth(t, c, "operator", 5)
	readFrame(t, c)
	sendAdmin(t, c, 6)
	if _, m := readError(t, c); m.Code != proto.ErrorCodeProtocol {
		t.Error(m)
	}
	sendAdmin(t, c, 7, "unknown")
	expectAdmin(t, c, 7, admin.Invalid)
	sendAdmin(t, c, 8, "save-now")
	if _, m := readError(t, c); m.Code != proto.ErrorCodeRateLimited {
		t.Error(m)
	}
	if runs.Load() != 0 {
		t.Fatal("bypassed authorization or rate limit")
	}
	f.clock.Advance(250 * time.Millisecond)
	other := f.dial(t)
	sendHello(t, other, "tok", 1, 0)
	readFrame(t, other)
	sendAdmin(t, c, 9, "save-now")
	expectAdmin(t, c, 9, admin.Success)
	sendAdmin(t, other, 2, "save-now")
	expectAdmin(t, other, 2, admin.Denied)
	f.clock.Advance(f.exp1.Sub(f.clock.Now()))
	sendAdmin(t, c, 10, "save-now")
	expectAdmin(t, c, 10, admin.Denied)
	sendReauth(t, c, "tok2", 11)
	readFrame(t, c)
	sendAdmin(t, c, 12, "save-now")
	expectAdmin(t, c, 12, admin.Denied)
	if runs.Load() != 1 {
		t.Fatal(runs.Load())
	}
}
