//go:build unix

package service

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/oidctest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
)

func TestProductionComposePG(t *testing.T) {
	digest := os.Getenv("VOXILIAN_RELEASE_DIGEST")
	if digest == "" {
		t.Skip("set VOXILIAN_RELEASE_DIGEST to an approved GHCR image digest")
	}
	lab := simtest.NewReleaseLab(t)
	db := lab.Postgres(t)
	realm := oidctest.StartTLS(t, "../../deploy/keycloak/voxilian-realm.json", lab)
	release := newRehearsal(t, lab, db, realm, digest)
	release.run(t, true, "config", "--quiet")
	release.run(t, true, "pull", "--quiet")
	owner, err := pgx.Connect(t.Context(), db.Owner)
	if err != nil {
		t.Fatal("owner connection failed")
	}
	defer owner.Close(context.Background())
	// A failed permission step must prevent seed and startup.
	broken := *release
	broken.env = append(append([]string{}, release.env...), "VOX_PG_RUNTIME_ROLE=missing")
	broken.run(t, false, "up", "--wait", "--wait-timeout", "120")
	if !strings.Contains(broken.run(t, true, "logs", "grant"), store.ErrRuntimeRole.Error()) {
		t.Fatal("failed before checking grants")
	}
	var seeded bool
	if err = owner.QueryRow(t.Context(), "SELECT EXISTS(SELECT 1 FROM item_protos)").Scan(&seeded); err != nil || seeded {
		t.Fatal("seed ran after failure", err)
	}
	if strings.TrimSpace(broken.run(t, true, "ps", "--services", "--status", "running")) != "proxy" {
		t.Fatal("unexpected services after a failed grant")
	}
	broken.run(t, true, "down")
	release.run(t, true, "up", "--wait", "--wait-timeout", "120")
	addr := release.address(t)
	metrics := release.run(t, true, "exec", "-T", "app", "wget", "-qO-", "http://127.0.0.1:8080/metrics")
	rev := regexp.MustCompile(`voxilian_build_info\{[^}]*revision="([0-9a-f]{40})"`).FindStringSubmatch(metrics)
	if rev == nil || rev[1] != imageRevision(t, digest) {
		t.Fatal("unexpected build revision")
	}
	verifyGameTLS(t, db)
	t.Logf("confirmed digest %s revision %s", digest, rev[1])
	tr := &http.Transport{TLSClientConfig: lab.ClientTLS()}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	release.secrets = append(release.secrets, "query-canary")
	for path, want := range map[string]int{"/healthz": 404, "/readyz": 404, "/metrics": 404, "/ws/": 404, "/%77s": 404, "/ws?token=query-canary": 404, "/ws": 426} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		req, err := http.NewRequestWithContext(ctx, "GET", "https://"+addr+path, nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err != nil {
			cancel()
			t.Fatal("TLS proxy probe failed", err)
		}
		res.Body.Close()
		cancel()
		if res.StatusCode != want {
			t.Fatal("proxy status", path, res.StatusCode, want)
		}
	}
	player := realm.Login(t, oidctest.Player)
	operator := realm.Login(t, oidctest.Operator)
	for _, grant := range []oidctest.Tokens{player, operator} {
		release.secrets = append(release.secrets, grant.IDToken, grant.AccessToken, grant.RefreshToken)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dial := func(host, token string) *binaryClient {
		opts := &websocket.DialOptions{HTTPClient: client, HTTPHeader: http.Header{"X-Real-Ip": {"invalid", "invalid"}}}
		c := dialClient(t, ctx, "wss://"+host+"/ws", opts)
		c.hello(token)
		return c
	}
	c := dial(addr, player.AccessToken)
	c.create("Linnet")
	c.list("Linnet")
	c.enter()
	checkPurchase(t, c.items, 0)
	c.send(proto.OpcodeBuy, proto.Buy{Vendor: c.fletcher(), Listing: 2201, Qty: 1}.Encode)
	inv, err := proto.DecodeInventoryDelta(c.until(proto.OpcodeInventoryDelta))
	if err != nil {
		t.Fatal(err)
	}
	checkPurchase(t, inv.Items, 1)
	op := dial(addr, operator.AccessToken)
	op.admin(admin.Success, "save-now")
	c.move(1, sim.MoveDirRight)
	end := c.move(2, 0)
	if end.X <= 0 {
		t.Fatal("no movement to save")
	}
	stop := func() {
		t.Helper()
		release.run(t, true, "stop", "app")
		code := strings.TrimSpace(release.run(t, true, "ps", "--all", "--format", "{{.ExitCode}}", "app"))
		logs := release.run(t, true, "logs", "--no-color")
		if code != "0" || !strings.Contains(logs, "world stopped") {
			t.Fatal("incomplete shutdown", code)
		}
	}
	stop()
	e := executable{dsn: db.Game}
	e.saved(t, player.Subject, end)
	release.run(t, true, "down")
	release.run(t, true, "up", "--wait", "--wait-timeout", "120")
	verifyGameTLS(t, db)
	again := dial(release.address(t), player.AccessToken)
	again.list("Linnet")
	if got := again.enter(); got != end {
		t.Fatalf("durable position %v want %v", got, end)
	}
	checkPurchase(t, again.items, 1)
	stop()
	var buys, debits, total int
	err = owner.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind=$1 AND listing=2201 AND qty=20 AND amount=-200),
 count(*) FILTER (WHERE kind=$2 AND qty=-200),count(*) FROM ledger`, store.LedgerPurchase, store.LedgerCoinDebit).Scan(&buys, &debits, &total)
	if err != nil || buys != 1 || debits != 1 || total != 2 {
		t.Fatal("purchase audit", buys, debits, total, err)
	}
	t.Log("verified HTTPS identity, WSS, private diagnostics, one purchase, graceful saves and restart")
}

func verifyGameTLS(t *testing.T, db simtest.ReleaseDatabase) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	inspect, err := pgx.Connect(ctx, db.Game)
	if err != nil {
		t.Fatal("restricted login failed")
	}
	defer inspect.Close(context.Background())
	var total, verified int
	err = inspect.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE s.ssl AND s.version IS NOT NULL)
 FROM pg_stat_activity a LEFT JOIN pg_stat_ssl s USING(pid)
 WHERE a.datname=current_database() AND a.usename=current_user AND a.pid<>pg_backend_pid()`).Scan(&total, &verified)
	if err != nil || total < 2 || verified != total {
		t.Fatal("restricted world connections using TLS", verified, total, err)
	}
}
