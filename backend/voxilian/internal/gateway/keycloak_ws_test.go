package gateway

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/oidctest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/world"
)

type loginAlarm struct {
	at       time.Time
	canceled atomic.Bool
	fire     func()
}

func TestKeycloakWorldSession(t *testing.T) {
	realm := oidctest.Start(t, "../../deploy/keycloak/voxilian-realm.json")
	tokens := realm.Login(t, oidctest.Player)
	other := realm.Login(t, oidctest.Operator)
	// Start late in the real access token lifetime. Exercise the exact
	// expiry and grace boundaries without waiting five wall-clock minutes.
	clk := simtest.NewClock(time.Now().Add(4 * time.Minute))
	v, err := auth.NewAccessValidator(t.Context(), auth.AccessConfig{ValidatorConfig: auth.ValidatorConfig{Issuer: realm.Issuer, Audience: oidctest.Audience, JWKSURL: realm.JWKSURL, Clock: clk}, ClientID: oidctest.ClientID})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- v.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	player, err := v.Validate(ctx, tokens.AccessToken)
	if err != nil || player.Admin || !player.HasEmail || player.Sub != tokens.Subject {
		t.Fatal("player access validation", err)
	}
	if operator, err := v.Validate(ctx, other.AccessToken); err != nil || !operator.Admin || operator.Sub == player.Sub {
		t.Fatal("operator access validation", err)
	}
	t.Run("operators", func(t *testing.T) { exerciseKeycloakOperators(t, v, tokens, other) })
	alarms := make(chan *loginAlarm, 4)
	schedule := func(at time.Time, fn func()) CancelFunc {
		a := &loginAlarm{at: at, fire: fn}
		alarms <- a
		return func() { a.canceled.Store(true) }
	}
	g := newStreamJourney(t, world.Info{Mode: world.ModeProcedural, Version: 1, Seed: 125}, player.Sub, ServerDeps{Validator: v, Now: clk.Now, Schedule: schedule})
	g.gate.fired.Store(true)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(g.ts.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	rec := newWSRecorder(conn)
	const sid session.ID = 1
	expectExpired := func(n int) {
		t.Helper()
		eventually(t, "session_expired", func() bool { return rec.count(proto.OpcodeError) == n })
		_, d, err := proto.DecodeFrame(rec.of(proto.OpcodeError)[n-1].raw)
		if err != nil {
			t.Fatal(err)
		}
		msg, err := proto.DecodeErrorMessage(d)
		if err != nil || msg.Code != proto.ErrorCodeSessionExpired {
			t.Fatal(msg, err)
		}
	}
	sendIntent(t, conn, proto.OpcodeHello, 1, proto.Hello{AccessToken: tokens.IDToken}.Encode)
	expectExpired(1)
	if s, _ := g.reg.Get(sid); s.State != session.StateConnected || s.Authenticated || s.AccountID != 0 {
		t.Fatal("ID token authenticated")
	}
	sendIntent(t, conn, proto.OpcodeHello, 2, proto.Hello{AccessToken: tokens.AccessToken}.Encode)
	eventually(t, "welcome", func() bool { return rec.count(proto.OpcodeWelcome) == 1 })
	original := <-alarms
	if !original.at.Equal(player.ExpiresAt.Add(90 * time.Second)) {
		t.Fatal(original.at)
	}
	sendIntent(t, conn, proto.OpcodeEnterWorld, 3, proto.EnterWorld{Slot: 0}.Encode)
	g.drain(t, rec, func() bool { return rec.count(proto.OpcodeStatGroup) >= 2 })
	s, ok := g.reg.Get(sid)
	if !ok || s.State != session.StateInWorld || s.AccountID != g.account || s.Sub != player.Sub || s.CharacterID != g.character {
		t.Fatal("account or character mapping")
	}
	// The provider timestamps tokens in whole seconds. A new credential
	// must be issued in a later second to prove deadline replacement.
	if d := time.Until(player.ExpiresAt.Add(-299 * time.Second)); d > 0 {
		if d > 2*time.Second {
			t.Fatal("unexpected issuer clock skew")
		}
		time.Sleep(d)
	}
	fresh := realm.Refresh(t, tokens.RefreshToken)
	sendIntent(t, conn, proto.OpcodeReauth, 4, proto.Reauth{AccessToken: other.AccessToken}.Encode)
	expectExpired(2)
	clk.Advance(player.ExpiresAt.Sub(clk.Now()))
	sendIntent(t, conn, proto.OpcodeReauth, 5, proto.Reauth{AccessToken: tokens.AccessToken}.Encode)
	expectExpired(3)
	if original.canceled.Load() || len(alarms) != 0 {
		t.Fatal("invalid reauth extended grace")
	}
	sendIntent(t, conn, proto.OpcodeReauth, 6, proto.Reauth{AccessToken: fresh.AccessToken}.Encode)
	eventually(t, "re-authenticated", func() bool { return rec.count(proto.OpcodeReauthOK) == 1 })
	replacement := <-alarms
	updated, _ := g.reg.Get(sid)
	if !original.canceled.Load() || !replacement.at.After(original.at) || !replacement.at.Equal(updated.TokenExp.Add(ReauthGrace)) || updated.Sub != player.Sub || updated.CharacterID != g.character {
		t.Fatal("reauth lost identity or deadline")
	}
	clk.Advance(original.at.Sub(clk.Now()))
	original.fire()
	g.sendMove102(t, conn, 7, 100, sim.MoveDirRight, 0)
	eventually(t, "grace input", func() bool { return g.ingress.lastMove.Load() == 100 })
	g.pulse(t, 1)
	eventually(t, "grace movement", func() bool {
		for _, f := range rec.of(proto.OpcodeEntityMove) {
			m := f.decodeEntityMove(t)
			if m.Entity == 1 && m.LastProcessedInputSeq == 100 {
				return true
			}
		}
		return false
	})
	clk.Advance(replacement.at.Sub(clk.Now()))
	replacement.fire()
	expectExpired(4)
	eventually(t, "disconnect", rec.isClosed)
	g.checkRetired(t, sid)
	if rec.count(proto.OpcodeWorldReady) != 1 {
		t.Fatal("world restarted on reauth")
	}
}
