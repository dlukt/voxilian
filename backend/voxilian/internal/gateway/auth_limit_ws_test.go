package gateway_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/gateway"
	"github.com/dlukt/voxilian/internal/proto"
)

func TestConnectionAuthenticationBudget(t *testing.T) {
	f := newFixture(t)
	conn := f.dial(t)
	for seq := range uint32(3) {
		sendHello(t, conn, "bad", seq+1, 0)
		if _, m := readError(t, conn); m.Code != proto.ErrorCodeSessionExpired {
			t.Fatal(m)
		}
	}
	sendHello(t, conn, "tok", 4, 0)
	if h, _ := readFrame(t, conn); h.Opcode != proto.OpcodeWelcome {
		t.Fatal(h)
	}
	sendReauth(t, conn, "tok2", 5)
	if h, _ := readFrame(t, conn); h.Opcode != proto.OpcodeError {
		t.Fatal("excess reauth reached validator", h)
	}
	if f.validator.callCount() != 4 || f.accounts.callCount() != 1 || !f.sched.pending()[0].at.Equal(f.exp1.Add(gateway.ReauthGrace)) {
		t.Fatal("limited reauth mutated identity or deadline")
	}
	f.clock.Advance(249 * time.Millisecond)
	sendReauth(t, conn, "tok2", 6)
	if _, m := readError(t, conn); m.Code != proto.ErrorCodeRateLimited {
		t.Fatal(m)
	}
	f.clock.Advance(time.Millisecond)
	sendReauth(t, conn, "tok2", 7)
	if h, _ := readFrame(t, conn); h.Opcode != proto.OpcodeReauthOK || f.validator.callCount() != 5 {
		t.Fatal("refill", h)
	}
}

func TestSharedAuthenticationBudget(t *testing.T) {
	f := newFixture(t)
	for range 6 {
		conn := f.dial(t)
		for n := range uint32(4) {
			sendHello(t, conn, "bad", n+1, 0)
			if _, m := readError(t, conn); m.Code != proto.ErrorCodeSessionExpired {
				t.Fatal(m)
			}
		}
		_ = conn.CloseNow()
	}
	conn := f.dial(t)
	sendHello(t, conn, "tok", 1, 0)
	if _, m := readError(t, conn); m.Code != proto.ErrorCodeRateLimited {
		t.Fatal(m)
	}
	if f.validator.callCount() != 24 || f.accounts.callCount() != 0 || len(f.sched.pending()) != 0 {
		t.Fatal("extra validation work")
	}
	f.clock.Advance(42 * time.Millisecond)
	sendHello(t, conn, "tok", 2, 0)
	if h, _ := readFrame(t, conn); h.Opcode != proto.OpcodeWelcome || f.accounts.callCount() != 1 {
		t.Fatal("peer refill", h)
	}
}

func TestUnavailableVerificationKeysRetry(t *testing.T) {
	f := newFixture(t)
	srv := gateway.NewServer(gateway.ServerDeps{Registry: f.reg, Now: f.clock.Now, Schedule: f.sched.schedule, Accounts: f.accounts, Validator: auth.ValidatorFunc(func(ctx context.Context, s string) (auth.Identity, error) {
		if s == "unavailable" {
			return auth.Identity{}, auth.ErrKeysUnavailable
		}
		return f.validator.Validate(ctx, s)
	})})
	t.Cleanup(srv.Close)
	f.ts = httptest.NewServer(srv)
	t.Cleanup(f.ts.Close)
	c := f.dial(t)
	sendHello(t, c, "unavailable", 1, 0)
	if _, m := readError(t, c); m.Code != proto.ErrorCodeRetry || f.accounts.callCount() != 0 {
		t.Fatal(m)
	}
	sendHello(t, c, "tok", 2, 0)
	if h, _ := readFrame(t, c); h.Opcode != proto.OpcodeWelcome {
		t.Fatal(h)
	}
	sendReauth(t, c, "unavailable", 3)
	if _, m := readError(t, c); m.Code != proto.ErrorCodeRetry || f.accounts.callCount() != 1 || !f.sched.pending()[0].at.Equal(f.exp1.Add(gateway.ReauthGrace)) {
		t.Fatal(m)
	}
}
