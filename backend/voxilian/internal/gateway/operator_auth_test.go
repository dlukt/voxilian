package gateway_test

import (
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/proto"
)

func TestVerifiedOperatorRoleFollowsAccess(t *testing.T) {
	f := newFixture(t)
	f.validator.ids["operator"] = auth.Identity{Sub: "test-sub", ExpiresAt: f.exp1, Admin: true}
	c := f.dial(t)
	sendHello(t, c, "operator", 1, 0)
	expect := func(op uint16, admin bool, exp time.Time) {
		t.Helper()
		if h, _ := readFrame(t, c); h.Opcode != op {
			t.Fatalf("reply %d, want %d", h.Opcode, op)
		}
		s := sessionOf(t, f, "test-sub")
		if !s.Authenticated || s.AccountID != 42 || s.Admin != admin || !s.TokenExp.Equal(exp) || f.accounts.callCount() != 1 {
			t.Fatalf("admin=%v expiry=%v account=%d calls=%d", s.Admin, s.TokenExp, s.AccountID, f.accounts.callCount())
		}
	}
	expect(proto.OpcodeWelcome, true, f.exp1)
	sendReauth(t, c, "evil", 2)
	expect(proto.OpcodeError, true, f.exp1)
	sendReauth(t, c, "tok2", 3)
	expect(proto.OpcodeReauthOK, false, f.exp2)
	sendReauth(t, c, "operator", 4)
	expect(proto.OpcodeReauthOK, true, f.exp1)
}

func TestOperatorRoleIsPerSocket(t *testing.T) {
	f := newFixture(t)
	f.validator.ids["operator"] = auth.Identity{Sub: "test-sub", ExpiresAt: f.exp1, Admin: true}
	first, second := f.dial(t), f.dial(t)
	sendHello(t, first, "operator", 1, 0)
	readFrame(t, first)
	op := sessionOf(t, f, "test-sub")
	sendHello(t, second, "tok", 1, 0)
	readFrame(t, second)
	ids := f.reg.SessionsBySub("test-sub")
	if len(ids) != 2 {
		t.Fatal(ids)
	}
	for _, id := range ids {
		s, ok := f.reg.Get(id)
		if !ok || s.Admin != (s.ID == op.ID) {
			t.Fatal(id, s.Admin)
		}
	}
}
