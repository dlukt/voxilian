//go:build unix

package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/oidctest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

func checkPurchase(t *testing.T, items []proto.InventoryEntry, lots int) {
	t.Helper()
	got := map[uint16]int{}
	for _, item := range items {
		if item.Item == 0 || item.Qty == 0 {
			t.Fatal("empty inventory entry")
		}
		got[item.Proto] += int(item.Qty)
	}
	if got[1] != 1 || got[2] != 500-200*lots || got[2201] != 20*lots || len(items) != 2+min(lots, 1) {
		t.Fatal("expected mace, coin balance and arrow lots", lots, got)
	}
}

func (c *binaryClient) fletcher() uint32 {
	c.t.Helper()
	for handle, entry := range c.entities {
		if entry.Proto == 2022 && slices.Contains(c.shops[handle], proto.ShopListingEntry{Listing: 2201, Qty: 20, Price: 200}) {
			return handle
		}
	}
	c.t.Fatal("no Saltwind fletcher with the expected arrow listing")
	return 0
}

func (e executable) saveNow(t *testing.T, endpoint, access string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := e.command(ctx, "admin", "--url", endpoint, "save-now")
	cmd.Stdin = strings.NewReader(access + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != "success\n" {
		t.Fatal("operator command failed or emitted unexpected output", err)
	}
}

func (e executable) saved(t *testing.T, subject string, want proto.Position) int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	db, err := pgx.Connect(ctx, e.dsn)
	if err != nil {
		t.Fatal("could not connect to test database")
	}
	defer db.Close(context.Background())
	var pos proto.Position
	var revision int64
	err = db.QueryRow(ctx, `SELECT c.pos_x,c.pos_y,c.pos_z,c.revision FROM characters c
        JOIN accounts a ON c.account_id=a.id WHERE a.keycloak_sub=$1 AND c.slot=0 AND c.deleted_at IS NULL`, subject).Scan(&pos.X, &pos.Y, &pos.Z, &revision)
	if err != nil || pos != want || revision <= 0 {
		t.Fatal("durable character mismatch", pos, want, revision, err)
	}
	return revision
}

func (e executable) install(t *testing.T) {
	t.Helper()
	if out := e.invoke(t, false, "serve"); !strings.Contains(out, store.ErrIncompatibleSchema.Error()) {
		t.Fatal("server did not diagnose missing schema")
	}
	if out := e.invoke(t, true, "seed", "--check"); !strings.HasPrefix(out, "validated spells=") {
		t.Fatal("offline catalog check")
	}
	var deployed string
	for i := range 2 {
		e.invoke(t, true, "migrate", "up")
		status := e.invoke(t, true, "migrate", "status")
		var current, target, pending int
		if n, err := fmt.Sscanf(status, "current=%d target=%d pending=%d", &current, &target, &pending); err != nil || n != 3 || current <= 0 || current != target || pending != 0 || i > 0 && status != deployed {
			t.Fatal("inconsistent migrations")
		}
		deployed = status
	}
	if out := e.invoke(t, false, "serve"); !strings.Contains(out, "content verification failed") {
		t.Fatal("server did not diagnose missing content")
	}
	loaded := e.invoke(t, true, "seed")
	if !strings.HasPrefix(loaded, "verified spells=") || loaded != e.invoke(t, true, "seed") {
		t.Fatal("inconsistent seed")
	}
}

// Exercise the shipped binary using only the public operator and game
// interfaces. The database is empty on entry. The read-only assertions
// distinguish an acknowledged save from a later successful retirement.
func TestCompiledWorldSmokePG(t *testing.T) {
	cfg := isolatedConfig(t)
	realm := oidctest.Start(t, "../../deploy/keycloak/voxilian-realm.json")
	cfg.OIDC.Issuer, cfg.OIDC.JWKSURL = realm.Issuer, realm.JWKSURL
	e := compileGame(t, cfg)
	e.install(t)
	p := e.start(t)
	p.http(t, "GET", "/readyz", 200)
	player := realm.Login(t, oidctest.Player)
	operator := realm.Login(t, oidctest.Operator)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	endpoint := "ws://" + p.address + "/ws"
	c := connectClient(t, ctx, endpoint)
	w := c.hello(player.AccessToken)
	if w.World != (proto.WorldInfo{Mode: world.ModeClassic, Version: world.Version}) {
		t.Fatal(w.World)
	}
	c.create("Linnet")
	c.list("Linnet")
	if pos := c.enter(); pos != (proto.Position{}) || c.counts[proto.OpcodeChunkFragment] == 0 || c.counts[proto.OpcodeCellSnapshot] != 49 {
		t.Fatal("classic baseline", pos, c.counts)
	}
	c.admin(admin.Denied, "save-now")
	c.say("Hello from Saltwind")
	checkPurchase(t, c.items, 0)
	c.send(proto.OpcodeBuy, proto.Buy{Vendor: c.fletcher(), Listing: 2201, Qty: 1}.Encode)
	inv, err := proto.DecodeInventoryDelta(c.until(proto.OpcodeInventoryDelta))
	if err != nil {
		t.Fatal(err)
	}
	checkPurchase(t, inv.Items, 1)
	renewed := realm.Refresh(t, player.RefreshToken)
	c.send(proto.OpcodeReauth, proto.Reauth{AccessToken: renewed.AccessToken}.Encode)
	if _, err := proto.DecodeReauthOK(c.until(proto.OpcodeReauthOK)); err != nil {
		t.Fatal(err)
	}
	c.move(1, sim.MoveDirRight)
	saved := c.move(2, 0)
	if saved.X <= 0 {
		t.Fatal(saved)
	}
	e.saveNow(t, endpoint, operator.AccessToken)
	revision := e.saved(t, player.Subject, saved)
	if !strings.Contains(p.http(t, "GET", "/metrics", 200), `voxilian_persistence_total{operation="save_now",outcome="ok"} 1`) {
		t.Fatal("save-now metric")
	}
	c.conn.CloseNow()

	reconnect := func(address string, want proto.Position) *binaryClient {
		t.Helper()
		next := connectClient(t, ctx, "ws://"+address+"/ws")
		next.hello(renewed.AccessToken)
		next.list("Linnet")
		if got := next.enter(); got != want {
			t.Fatal("recovered position", got, want)
		}
		checkPurchase(t, next.items, 1)
		return next
	}
	again := reconnect(p.address, saved)
	again.move(1, sim.MoveDirRight)
	end := again.move(2, 0)
	if end.X <= saved.X {
		t.Fatal("no second movement")
	}
	p.signal(t, syscall.SIGTERM, true)
	if e.saved(t, player.Subject, end) <= revision {
		t.Fatal("shutdown did not advance revision")
	}
	next := e.start(t)
	reconnect(next.address, end)
	next.signal(t, syscall.SIGTERM, true)
	for _, process := range []*binaryProcess{p, next} {
		log := process.log.String()
		if !strings.Contains(log, "world stopped") || strings.Contains(log, e.dsn) {
			t.Fatal("unsafe or incomplete diagnostics")
		}
		for _, id := range []oidctest.Tokens{player, operator, renewed} {
			for _, credential := range []string{id.AccessToken, id.IDToken, id.RefreshToken} {
				if credential != "" && strings.Contains(log, credential) {
					t.Fatal("credential in server log")
				}
			}
		}
	}
}
