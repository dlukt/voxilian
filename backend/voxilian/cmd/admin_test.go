package cmd

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/gateway"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
)

func invokeAdmin(t *testing.T, server, token string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	c := newAdminCmd()
	c.SetArgs(append([]string{"--url", server}, args...))
	c.SetIn(strings.NewReader(token))
	c.SetOut(&out)
	c.SetErr(&out)
	err := c.ExecuteContext(t.Context())
	if strings.Contains(out.String(), "private-") || err != nil && strings.Contains(err.Error(), "private-") {
		t.Fatal("sensitive argument disclosed")
	}
	return out.String(), err
}

func TestAdminCLIOverGateway(t *testing.T) {
	var calls atomic.Int32
	srv := gateway.NewServer(gateway.ServerDeps{
		Registry: session.NewRegistry(),
		Validator: auth.ValidatorFunc(func(_ context.Context, tok string) (auth.Identity, error) {
			if tok != "private-access" && tok != "private-player" {
				return auth.Identity{}, auth.ErrInvalidToken
			}
			return auth.Identity{Sub: "operator", Admin: tok == "private-access", ExpiresAt: time.Now().Add(time.Hour)}, nil
		}),
		Accounts: gateway.AccountProvisionerFunc(func(context.Context, string, *string) (int64, error) { return 9, nil }),
		Admin: admin.Service{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Ready: func() bool { return true },
			Execute: func(ctx context.Context, a admin.Actor, c admin.Command) admin.Result {
				if a.AccountID != 9 || !a.Authorized {
					t.Error("wrong actor")
				}
				if c.Action == admin.Teleport && c.X != -12 {
					t.Error("coordinate lost")
				}
				if c.Action == admin.Revoke && c.Reason != "private-reason" {
					t.Error("reason lost")
				}
				calls.Add(1)
				return admin.Result{Status: admin.Success}
			}},
	})
	defer srv.Close()
	ts := httptest.NewServer(srv)
	defer ts.Close()
	url := "ws" + strings.TrimPrefix(ts.URL, "http")
	for _, args := range [][]string{{"kick", "victim"}, {"ban", "victim", "120", "private-reason"}, {"save-now"}, {"teleport", "victim", "1", "-12", "44"}} {
		if out, err := invokeAdmin(t, url, "private-access\r\n", args...); err != nil || !strings.Contains(out, "success") {
			t.Fatal(err, out)
		}
	}
	if out, err := invokeAdmin(t, url, "private-player", "save-now"); err == nil || !strings.Contains(out, "denied") {
		t.Fatal(err, out)
	}
	for _, token := range []string{"private-invalid", "", "x y", strings.Repeat("x", 8193)} {
		if _, err := invokeAdmin(t, url, token, "save-now"); err == nil {
			t.Fatal("accepted invalid token")
		}
	}
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
}

func TestAdminCLIRejectsUnsafeEndpoints(t *testing.T) {
	for _, raw := range []string{"", "localhost", "ws://localhost/ws", "ws://198.51.100.1/ws", "http://127.0.0.1", "ws://127.0.0.1?private-query", "ws://127.0.0.1#private-fragment", "wss://private-user@host/ws", "wss:///ws", "wss://host/ws?", "ws://127.0.0.1#"} {
		if validAdminURL(raw) {
			t.Errorf("accepted bad URL")
		}
	}
	for _, raw := range []string{"ws://127.0.0.1:8000/ws", "ws://[::1]:8000", "wss://game.example/ws"} {
		if !validAdminURL(raw) {
			t.Errorf("refused %s", raw)
		}
	}
	var calls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer target.Close()
	origin := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer origin.Close()
	if _, err := invokeAdmin(t, "ws"+strings.TrimPrefix(origin.URL, "http"), "private-access", "save-now"); err == nil || calls.Load() != 0 {
		t.Fatal("followed a redirect")
	}
}

func TestAdminCLIRejectsUncorrelatedReplies(t *testing.T) {
	for _, sendError := range []bool{false, true} {
		var connections atomic.Int32
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			connections.Add(1)
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer c.CloseNow()
			exchange := func(op uint16, encode func(*proto.Encoder)) {
				if _, _, err := c.Read(r.Context()); err != nil {
					t.Error(err)
					return
				}
				raw, err := proto.EncodeFrame(proto.Header{Opcode: op, MsgVersion: 1}, func(e *proto.Encoder) error { encode(e); return e.Err() })
				if err != nil {
					t.Error(err)
					return
				}
				if err = c.Write(r.Context(), websocket.MessageBinary, raw); err != nil {
					t.Error(err)
				}
			}
			exchange(proto.OpcodeWelcome, proto.Welcome{}.Encode)
			if sendError {
				exchange(proto.OpcodeError, proto.ErrorMessage{Code: proto.ErrorCodeRetry, Message: "private-lie"}.Encode)
			} else {
				exchange(proto.OpcodeAdminResult, proto.AdminResult{RequestSeq: 900, Status: 0}.Encode)
			}
		}))
		if _, err := invokeAdmin(t, "ws"+strings.TrimPrefix(ts.URL, "http"), "private-secret", "kick", "private-target"); err == nil {
			t.Error("accepted unexpected reply")
		}
		ts.Close()
		if connections.Load() != 1 {
			t.Error("automatic replay")
		}
	}
}
