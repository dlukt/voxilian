package gateway_test

import (
	"net/http/httptest"
	"testing"

	"github.com/dlukt/voxilian/internal/gateway"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/store"
)

func TestAccountBanAtLogin(t *testing.T) {
	f := newFixture(t)
	st, pool := openProvisionedStore(t)
	ctx := t.Context()
	id, err := st.EnsureAccount(ctx, "test-sub", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.SetSanction(ctx, id, store.SanctionBan, &store.Sanction{Reason: "private", Until: f.exp1}); err != nil {
		t.Fatal(err)
	}
	srv := gateway.NewServer(gateway.ServerDeps{Registry: f.reg, Validator: f.validator, Accounts: st, Now: f.clock.Now, Schedule: f.sched.schedule})
	t.Cleanup(srv.Close)
	f.ts = httptest.NewServer(srv)
	t.Cleanup(f.ts.Close)
	c := f.dial(t)
	sendHello(t, c, "tok", 1, 0)
	if _, m := readError(t, c); m.Code != proto.ErrorCodeKicked {
		t.Fatal(m)
	}
	if len(f.reg.SessionsBySub("test-sub")) != 0 || len(f.sched.pending()) != 0 || f.reg.GuardCount() != 0 {
		t.Fatal("banned login acquired a session")
	}
	if _, err = pool.Exec(ctx, "ALTER TABLE bans RENAME TO bans_unavailable"); err != nil {
		t.Fatal(err)
	}
	sendHello(t, c, "tok", 2, 0)
	if _, m := readError(t, c); m.Code != proto.ErrorCodeRetry {
		t.Fatal(m)
	}
	if _, err = pool.Exec(ctx, "ALTER TABLE bans_unavailable RENAME TO bans"); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(f.exp1.Sub(f.t0))
	sendHello(t, c, "tok2", 3, 0)
	if h, _ := readFrame(t, c); h.Opcode != proto.OpcodeWelcome || sessionOf(t, f, "test-sub").AccountID != id {
		t.Fatal(h)
	}
}
