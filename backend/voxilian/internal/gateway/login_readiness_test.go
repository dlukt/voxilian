package gateway_test

import (
	"context"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/gateway"
	"github.com/dlukt/voxilian/internal/proto"
)

type loginProbe struct {
	*fakeAccounts
	ready       atomic.Bool
	checked     atomic.Int32
	provisioned chan struct{}
}

func (p *loginProbe) EnsureAccount(ctx context.Context, sub string, email *string) (int64, error) {
	id, err := p.fakeAccounts.EnsureAccount(ctx, sub, email)
	select {
	case p.provisioned <- struct{}{}:
	default:
	}
	return id, err
}

func (p *loginProbe) Banned(context.Context, int64, time.Time) (bool, error) {
	// Lose readiness on the first successful sanctions lookup, just
	// before the authenticated session would otherwise be published.
	if p.checked.Add(1) == 1 {
		p.ready.Store(false)
	}
	return false, nil
}

func TestLoginReadinessCutoffs(t *testing.T) {
	f := newFixture(t)
	p := &loginProbe{fakeAccounts: f.accounts, provisioned: make(chan struct{}, 1)}
	srv := gateway.NewServer(gateway.ServerDeps{Registry: f.reg, Validator: f.validator, Accounts: p, LoginReady: p.ready.Load, Now: f.clock.Now, Schedule: f.sched.schedule})
	t.Cleanup(srv.Close)
	f.ts = httptest.NewServer(srv)
	t.Cleanup(f.ts.Close)
	c := f.dial(t)
	refusal := func(want uint16, queries int, checks int32) {
		t.Helper()
		_, m := readError(t, c)
		if m.Code != want || p.callCount() != queries || p.checked.Load() != checks || len(f.reg.SessionsBySub("test-sub")) != 0 || len(f.sched.pending()) != 0 {
			t.Fatalf("refusal %v, provisions %d, sanctions %d", m, p.callCount(), p.checked.Load())
		}
	}
	sendFrame(t, c, proto.Header{Opcode: proto.OpcodeHello, MsgVersion: 1, Seq: 1}, func(*proto.Encoder) error { return nil })
	refusal(proto.ErrorCodeProtocol, 0, 0)
	sendHello(t, c, "bad", 2, 0)
	refusal(proto.ErrorCodeSessionExpired, 0, 0)
	sendHello(t, c, "tok", 3, 0)
	refusal(proto.ErrorCodeRetry, 0, 0)

	// Outage after provisioning, while a concurrent operator owns the guard.
	p.ready.Store(true)
	func() {
		unlock := f.reg.LockAccount(42)
		defer unlock()
		sendHello(t, c, "tok", 4, 0)
		select {
		case <-p.provisioned:
		case <-time.After(4 * time.Second):
			t.Fatal("no provisioning attempt")
		}
		p.ready.Store(false)
	}()
	refusal(proto.ErrorCodeRetry, 1, 0)
	p.ready.Store(true)
	sendHello(t, c, "tok", 5, 0)
	refusal(proto.ErrorCodeRetry, 2, 1)
	p.ready.Store(true)
	sendHello(t, c, "tok", 6, 0)
	refusal(proto.ErrorCodeRateLimited, 2, 1)
	f.clock.Advance(250 * time.Millisecond)
	sendHello(t, c, "tok", 7, 0)
	if h, _ := readFrame(t, c); h.Opcode != proto.OpcodeWelcome || sessionOf(t, f, "test-sub").AccountID != 42 {
		t.Fatal(h)
	}
	p.ready.Store(false)
	f.clock.Advance(250 * time.Millisecond)
	sendReauth(t, c, "tok2", 8)
	if h, _ := readFrame(t, c); h.Opcode != proto.OpcodeReauthOK || !sessionOf(t, f, "test-sub").TokenExp.Equal(f.exp2) || p.callCount() != 3 || p.checked.Load() != 2 {
		t.Fatal(h)
	}
}
