package service

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/observe"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

func (c *binaryClient) expectError(want uint16) {
	c.t.Helper()
	var payload *proto.Decoder
	for payload == nil {
		op, d := c.read()
		switch op {
		case proto.OpcodeError:
			payload = d
		case proto.OpcodeWelcome, proto.OpcodeCharacterListResult, proto.OpcodeCharacterOp, proto.OpcodeWorldReady, proto.OpcodeInventoryDelta, proto.OpcodeSaid:
			c.t.Fatalf("unexpected opcode %d instead of error %d", op, want)
		}
	}
	m, err := proto.DecodeErrorMessage(payload)
	if err != nil || m.Code != want {
		c.t.Fatalf("error %d, want %d, %v", m.Code, want, err)
	}
}

// Leave PG writable throughout. An unguarded query would succeed, so
// the assertions test admission itself, including loss and recovery on
// the same socket. Only the probe and its grace clock are controlled.
func TestWorldOutageAdmissionPG(t *testing.T) {
	f := serviceFixture(t)
	f.cfg.World.Mode = "procedural"
	f.cfg.RateLimits.IntentPerSec = 30
	b := f.boot(t)
	var down atomic.Bool
	now := simtest.NewClock(time.Unix(5000, 0))
	status := observe.NewReadiness()
	b.metrics = observe.New(status)
	b.availability = observe.NewAvailability(status, func(ctx context.Context) error {
		if down.Load() {
			return errors.New("offline")
		}
		return b.store.Ping(ctx)
	}, now.Now)
	r, err := assemble(t.Context(), b)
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
	endpoint := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c := connectClient(t, ctx, endpoint)
	defer c.conn.CloseNow()
	token := f.token(t, "finch", false)
	c.hello(token)
	c.create("Finch")
	c.enter()
	ids := r.sessions.SessionsBySub("finch")
	if len(ids) != 1 {
		t.Fatal(ids)
	}
	live, err := r.presence.Snapshot(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	menu := connectClient(t, ctx, endpoint)
	defer menu.conn.CloseNow()
	menu.hello(token)
	op := connectClient(t, ctx, endpoint)
	defer op.conn.CloseNow()
	op.hello(f.token(t, "operator", true))
	down.Store(true)
	if r.availability.Check(ctx) == nil || r.availability.Ready() {
		t.Fatal("failed probe left service ready")
	}
	// Model a stale positive gateway decision by submitting directly
	// to the same owner used by the live connection.
	if _, err := r.engine.EnqueuePersonalAction(ctx, live.EntityID, sim.PersonalAction{Kind: sim.ToggleSafety}); !errors.Is(err, sim.ErrPersistenceUnavailable) {
		t.Fatal("owner accepted action", err)
	}
	if err := r.engine.EnqueueOperatorTeleport(ctx, sim.CharacterID(live.CharacterID), world.Vec3{X: 1}); !errors.Is(err, sim.ErrPersistenceUnavailable) {
		t.Fatal("owner accepted teleport", err)
	}
	if _, err := r.engine.EnqueueCheckpointPlayer(ctx, sim.CharacterID(live.CharacterID), func(sim.CharacterCheckpoint) error { return nil }); !errors.Is(err, sim.ErrPersistenceUnavailable) {
		t.Fatal("owner accepted a checkpoint", err)
	}
	if err := r.players.SaveNow(ctx); !errors.Is(err, sim.ErrPersistenceUnavailable) {
		t.Fatal("save accepted", err)
	}
	fresh := connectClient(t, ctx, endpoint)
	defer fresh.conn.CloseNow()
	other := f.token(t, "other", false)
	fresh.send(proto.OpcodeHello, proto.Hello{AccessToken: other}.Encode)
	fresh.expectError(proto.ErrorCodeRetry)
	if _, err := r.store.AccountID(ctx, "other"); !errors.Is(err, store.ErrAccountMissing) {
		t.Fatal("new login provisioned", err)
	}
	menu.send(proto.OpcodeCharacterList, proto.CharacterListRequest{}.Encode)
	menu.expectError(proto.ErrorCodeRetry)
	menu.send(proto.OpcodeCharacterCreate, proto.CharacterCreate{Slot: 1, Name: "Falcon", Stats: [6]uint8{34, 34, 33, 33, 33, 33}}.Encode)
	menu.expectError(proto.ErrorCodeRetry)
	menu.send(proto.OpcodeCharacterDelete, proto.CharacterDelete{}.Encode)
	menu.expectError(proto.ErrorCodeRetry)
	menu.send(proto.OpcodeEnterWorld, proto.EnterWorld{}.Encode)
	menu.expectError(proto.ErrorCodeRetry)
	c.send(proto.OpcodeLeaveWorld, proto.LeaveWorld{}.Encode)
	c.expectError(proto.ErrorCodeRetry)
	c.send(proto.OpcodeAck, proto.Ack{AckSeq: c.in}.Encode)
	c.send(proto.OpcodeReauth, proto.Reauth{AccessToken: f.token(t, "finch", false)}.Encode)
	c.until(proto.OpcodeReauthOK)
	c.admin(admin.Denied, "save-now")
	op.admin(admin.Unavailable, "save-now")
	op.admin(admin.Unavailable, "kick", "finch")
	for intent := proto.OpcodeAttack; intent <= proto.OpcodeRespawnAck; intent++ {
		// Admission follows charging but precedes decoding in the owners
		// of 103–120. Empty payloads must not reach those decoders.
		c.send(intent, func(*proto.Encoder) {})
		c.expectError(proto.ErrorCodeRetry)
	}
	c.send(proto.OpcodeBuy, proto.Buy{Vendor: c.fletcher(), Listing: 2201, Qty: 1}.Encode)
	c.expectError(proto.ErrorCodeRetry)
	c.send(proto.OpcodeMove, func(*proto.Encoder) {})
	c.expectError(proto.ErrorCodeProtocol)
	if c.move(1, sim.MoveDirRight).X <= 0 {
		t.Fatal("grace did not allow movement")
	}
	end := c.move(2, 0)
	now.Advance(time.Minute)
	if r.availability.Check(ctx) == nil || r.availability.AllowMovement() {
		t.Fatal("extended grace")
	}
	if _, err := r.engine.EnqueueMove(ctx, live.EntityID, sim.MoveIntent{InputSeq: 3, HeldDirs: sim.MoveDirRight}); !errors.Is(err, sim.ErrPersistenceUnavailable) {
		t.Fatal("owner allowed movement after grace", err)
	}
	c.send(proto.OpcodeMove, proto.Move{InputSeq: 3, HeldDirs: sim.MoveDirRight}.Encode)
	c.expectError(proto.ErrorCodeRetry)
	down.Store(false)
	if err := r.availability.Check(ctx); err != nil {
		t.Fatal(err)
	}
	fresh.hello(other)
	menu.list("Finch")
	if pos := c.move(3, 0); pos != end {
		t.Fatal("deferred input or stale position", pos, end)
	}
	c.say("Still here")
	c.send(proto.OpcodeBuy, proto.Buy{Vendor: c.fletcher(), Listing: 2201, Qty: 1}.Encode)
	inv, err := proto.DecodeInventoryDelta(c.until(proto.OpcodeInventoryDelta))
	if err != nil {
		t.Fatal(err)
	}
	checkPurchase(t, inv.Items, 1)
	op.admin(admin.Success, "save-now")
	c.send(proto.OpcodeLeaveWorld, proto.LeaveWorld{}.Encode)
	c.list("Finch")
	if r.presence.Len() != 0 {
		t.Fatal("failed retirement")
	}
}
