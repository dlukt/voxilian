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
	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/gateway"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

type pauseLogin struct {
	*store.PGStore
	pause           atomic.Int64
	checked, resume chan struct{}
}

func (p *pauseLogin) Banned(ctx context.Context, id int64, at time.Time) (bool, error) {
	denied, err := p.PGStore.Banned(ctx, id, at)
	if p.pause.CompareAndSwap(id, 0) {
		close(p.checked)
		select {
		case <-p.resume:
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(5 * time.Second):
			return false, context.DeadlineExceeded
		}
	}
	return denied, err
}

func operatorStore(t *testing.T) (*store.PGStore, *character.Service, *content.Catalog) {
	t.Helper()
	ctx := t.Context()
	db := simtest.StartPostgres18(t)
	m, err := store.OpenMigrator(ctx, db.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, db.DSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	chars, err := character.NewService(c, c.NamePolicy(), st)
	if err != nil {
		t.Fatal(err)
	}
	return st, chars, c
}

// Hold the target guard while authority changes on the issuing socket.
// A closed outbound connection can still have a session and identity
// until its currently executing command finishes.
func TestOperatorRechecksUnderTargetGuardPG(t *testing.T) {
	st, chars, _ := operatorStore(t)
	for _, tc := range []struct {
		reason string
		want   admin.Status
	}{{"outage", admin.Unavailable}, {"expired", admin.Denied}, {"demoted", admin.Denied}, {"closed", admin.Denied}, {"removed", admin.Denied}, {"permitted", admin.Success}} {
		t.Run(tc.reason, func(t *testing.T) {
			f := newFixture(t)
			f.validator.ids["operator"] = auth.Identity{Sub: "operator", Admin: true, ExpiresAt: f.exp1}
			target := "target-" + tc.reason
			id, err := st.EnsureAccount(t.Context(), target, nil)
			if err != nil {
				t.Fatal(err)
			}
			var down atomic.Bool
			dispatched := make(chan struct{}, 1)
			results := make(chan admin.Status, 1)
			ready := func() bool { return !down.Load() }
			// Signal only once the initial operations check has sampled
			// both active session authority and positive readiness.
			ops := admin.Operations{Store: st, Characters: chars, Registry: f.reg, Now: f.clock.Now, Ready: func() bool {
				ok := ready()
				select {
				case dispatched <- struct{}{}:
				default:
				}
				return ok
			}}
			svc := admin.Service{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Ready: ready, Execute: func(ctx context.Context, a admin.Actor, c admin.Command) admin.Result {
				result := ops.Execute(ctx, a, c)
				results <- result.Status
				return result
			}}
			srv := gateway.NewServer(gateway.ServerDeps{Registry: f.reg, Validator: f.validator, Accounts: st, Now: f.clock.Now, Schedule: f.sched.schedule, Admin: svc})
			t.Cleanup(srv.Close)
			f.ts = httptest.NewServer(srv)
			t.Cleanup(f.ts.Close)
			op := f.dial(t)
			sendHello(t, op, "operator", 1, 0)
			if h, _ := readFrame(t, op); h.Opcode != proto.OpcodeWelcome {
				t.Fatal(h)
			}
			actor := sessionOf(t, f, "operator")
			func() {
				unlock := f.reg.LockAccount(id)
				defer unlock()
				sendAdmin(t, op, 2, "ban", target, "0", "test")
				select {
				case <-dispatched:
				case <-time.After(5 * time.Second):
					t.Fatal("command not dispatched")
				}
				switch tc.reason {
				case "outage":
					down.Store(true)
				case "expired":
					f.clock.Advance(5 * time.Minute)
				case "demoted":
					if err := f.reg.ReauthenticateWithAccess(actor.ID, actor.Sub, actor.AccountID, session.Access{ExpiresAt: f.exp2}); err != nil {
						t.Fatal(err)
					}
				case "closed":
					if err := actor.Conn.CloseNow(); err != nil {
						t.Fatal(err)
					}
				case "removed":
					f.reg.Remove(actor.ID)
				}
			}()
			select {
			case result := <-results:
				if result != tc.want {
					t.Errorf("command result %s, want %s", result, tc.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("operator command blocked")
			}
			if tc.reason != "closed" && tc.reason != "removed" {
				expectAdmin(t, op, 2, tc.want)
			}
			if banned, err := st.Banned(t.Context(), id, f.clock.Now()); err != nil || banned != (tc.want == admin.Success) {
				t.Fatal("unexpected ban", banned, err)
			}
		})
	}
}

func TestOperatorAccountsAndBanRace(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	st, chars, _ := operatorStore(t)
	p := &pauseLogin{PGStore: st, checked: make(chan struct{}), resume: make(chan struct{})}
	f.validator.ids["operator"] = auth.Identity{Sub: "operator", Admin: true, ExpiresAt: f.exp1}
	ops := admin.Operations{Ready: func() bool { return true }, Store: st, Characters: chars, Registry: f.reg, Now: f.clock.Now}
	issuing := make(chan struct{})
	svc := admin.Service{Development: true, AllowGive: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Ready: ops.Ready,
		Execute: func(ctx context.Context, a admin.Actor, c admin.Command) admin.Result {
			if c.Action == admin.Revoke && c.Scope == admin.Access {
				close(issuing)
			}
			return ops.Execute(ctx, a, c)
		}}
	srv := gateway.NewServer(gateway.ServerDeps{Registry: f.reg, Validator: f.validator, Accounts: p, Now: f.clock.Now, Schedule: f.sched.schedule, Admin: svc})
	t.Cleanup(srv.Close)
	f.ts = httptest.NewServer(srv)
	t.Cleanup(f.ts.Close)
	login := func(token string) *websocket.Conn {
		t.Helper()
		c := f.dial(t)
		sendHello(t, c, token, 1, 0)
		if h, _ := readFrame(t, c); h.Opcode != proto.OpcodeWelcome {
			t.Fatal(h)
		}
		return c
	}
	op := login("operator")
	seq := uint32(1)
	request := func(want admin.Status, args ...string) {
		t.Helper()
		f.clock.Advance(time.Second)
		seq++
		sendAdmin(t, op, seq, args...)
		expectAdmin(t, op, seq, want)
	}
	request(admin.Missing, "create-character", "test-sub", "1", "Seagull")
	request(admin.Success, "create-account", "test-sub")
	id, err := st.AccountID(ctx, "test-sub")
	if err != nil {
		t.Fatal(err)
	}
	request(admin.Success, "create-account", "test-sub")
	request(admin.Invalid, "create-character", "test-sub", "1", "!!")
	request(admin.Success, "create-character", "test-sub", "1", "Seagull")
	request(admin.Conflict, "create-character", "test-sub", "1", "Sparrow")
	ch, err := chars.FindBySlot(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	player, err := st.LoadPlayerBootstrapRecovery(ctx, ch.ID)
	if err != nil || player.Name != "Seagull" || player.Might != 34 || player.Intellect != 34 || player.Mysticism != 33 || len(player.Items) == 0 || len(player.Spells) != 1 || len(player.Skills) != 0 {
		t.Fatal("unexpected starter profile", err)
	}
	request(admin.Success, "revoke", "chat", "test-sub", "0", "silence")
	if muted, err := st.Muted(ctx, ch.ID, f.clock.Now()); err != nil || !muted {
		t.Fatal(muted, err)
	}
	request(admin.Success, "grant", "chat", "test-sub")
	if muted, err := st.Muted(ctx, ch.ID, f.clock.Now()); err != nil || muted {
		t.Fatal(muted, err)
	}
	first, second := login("tok"), login("tok2")
	request(admin.Success, "kick", "test-sub")
	readClosed(t, first)
	readClosed(t, second)
	waitFor(t, "all sockets retired", func() bool { return len(f.reg.SessionsBySub("test-sub")) == 0 })

	// Hold login after a negative check. The ban must see this socket,
	// even though publication has not happened when the ban arrives.
	p.pause.Store(id)
	racing := f.dial(t)
	sendHello(t, racing, "tok", 1, 0)
	select {
	case <-p.checked:
	case <-time.After(3 * time.Second):
		t.Fatal("no access check")
	}
	seq++
	sendAdmin(t, op, seq, "ban", "test-sub", "0", "abuse")
	select {
	case <-issuing:
	case <-time.After(3 * time.Second):
		t.Fatal("ban never admitted")
	}
	close(p.resume)
	expectAdmin(t, op, seq, admin.Success)
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for {
		if _, _, err = racing.Read(readCtx); err != nil {
			break
		}
	}
	if readCtx.Err() != nil {
		t.Fatal("racing socket escaped the ban")
	}
	waitFor(t, "banned login gone", func() bool { return len(f.reg.SessionsBySub("test-sub")) == 0 })
	blocked := f.dial(t)
	sendHello(t, blocked, "tok", 1, 0)
	if _, msg := readError(t, blocked); msg.Code != proto.ErrorCodeKicked {
		t.Fatal(msg)
	}
	request(admin.Success, "grant", "access", "test-sub")
	sendHello(t, blocked, "tok", 2, 0)
	if h, _ := readFrame(t, blocked); h.Opcode != proto.OpcodeWelcome {
		t.Fatal(h)
	}
	request(admin.Missing, "kick", "unknown")
	request(admin.Missing, "teleport", "test-sub", "0", "10", "20")
	request(admin.Conflict, "teleport", "test-sub", "1", "10", "20")
	s := sessionOf(t, f, "test-sub")
	if err := f.reg.BeginEnterWorld(s.ID, ch.ID); err != nil {
		t.Fatal(err)
	}
	request(admin.Conflict, "give", "test-sub", "1", "3", "10")
	if err := f.reg.CompleteEnterWorld(s.ID, ch.ID); err != nil {
		t.Fatal(err)
	}
	request(admin.Conflict, "give", "test-sub", "1", "3", "10")
	if err := f.reg.CompleteLeaveWorld(s.ID, ch.ID); err != nil {
		t.Fatal(err)
	}
	request(admin.Invalid, "give", "test-sub", "1", "1", "2")
	request(admin.Success, "give", "test-sub", "1", "3", "10")
	reloaded, err := st.LoadPlayerBootstrapRecovery(ctx, ch.ID)
	if err != nil || len(reloaded.Items) != len(player.Items)+1 || reloaded.ExpectedRevision != player.ExpectedRevision+1 {
		t.Fatal("gift missing or duplicated", err)
	}
	item := reloaded.Items[len(reloaded.Items)-1]
	if item.Slot != "pack" || item.Qty != 10 || item.ProtoID != 3 {
		t.Fatal(item)
	}
}
