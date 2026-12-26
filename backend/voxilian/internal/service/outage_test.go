//go:build unix

package service

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

// This helper can affect only the database allocated to this test.
// Disable logins from the same cluster's maintenance database. Retain
// one test-only session in the world for read-only assertions.
func disconnectWorld(t *testing.T, ctx context.Context, db *pgx.Conn) func() {
	t.Helper()
	name := db.Config().Database
	if !strings.HasPrefix(name, "voxtest_") {
		t.Fatal("expected an isolated test database")
	}
	cfg := db.Config().Copy()
	cfg.Database = "postgres"
	control, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("opening test cluster maintenance connection")
	}
	t.Cleanup(func() { _ = control.Close(context.Background()) })
	alter := "ALTER DATABASE " + pgx.Identifier{name}.Sanitize() + " ALLOW_CONNECTIONS "
	if _, err := control.Exec(ctx, alter+"false"); err != nil {
		t.Fatal(err)
	}
	restore := sync.OnceFunc(func() {
		t.Helper()
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := control.Exec(cleanup, alter+"true"); err != nil {
			t.Error("could not restore test connections", err)
		}
	})
	t.Cleanup(restore)
	var closed int
	err = db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE pg_terminate_backend(pid,5000))
 FROM pg_stat_activity WHERE datname=current_database() AND backend_type='client backend' AND pid<>pg_backend_pid()`).Scan(&closed)
	if err != nil || closed < 2 {
		t.Fatal("expected world and pool connections", closed, err)
	}
	return restore
}

func (p *binaryProcess) awaitReady(t *testing.T, ctx context.Context, want int) time.Time {
	t.Helper()
	budget, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(budget, http.MethodHead, "http://"+p.address+"/readyz", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal("probe", err)
		}
		res.Body.Close()
		if res.StatusCode == want {
			return time.Now()
		}
		if res.StatusCode != 200 && res.StatusCode != 503 {
			t.Fatal("unexpected readiness", res.StatusCode)
		}
		select {
		case <-budget.Done():
			t.Fatal("timed out waiting for readiness", want)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func readCount(t *testing.T, metrics, name string) int64 {
	t.Helper()
	for line := range strings.SplitSeq(metrics, "\n") {
		if v, ok := strings.CutPrefix(line, name+" "); ok {
			got, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				t.Fatal(name, err)
			}
			return got
		}
	}
	t.Fatal("missing count", name)
	return 0
}

func TestCompiledOutagePG(t *testing.T) {
	if os.Getenv("VOXILIAN_OUTAGE_DRILL") != "1" {
		t.Skip("set VOXILIAN_OUTAGE_DRILL=1 for the real 60-second PG18 outage drill")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 110*time.Second)
	defer cancel()
	f := readyForRun(t)
	e := compileGame(t, f.cfg)
	db, err := pgx.Connect(ctx, e.dsn)
	if err != nil {
		t.Fatal("control connection failed")
	}
	defer db.Close(context.Background())
	p := e.start(t)
	p.http(t, "GET", "/readyz", 200)
	endpoint := "ws://" + p.address + "/ws"
	c := connectClient(t, ctx, endpoint)
	c.hello(f.token(t, "finch", false))
	c.create("Finch")
	c.enter()
	checkPurchase(t, c.items, 0)
	op := connectClient(t, ctx, endpoint)
	op.hello(f.token(t, "warden", true))
	buy := proto.Buy{Vendor: c.fletcher(), Listing: 2201, Qty: 1}

	start := time.Now()
	restore := disconnectWorld(t, ctx, db)
	down := p.awaitReady(t, ctx, 503)
	p.http(t, "GET", "/healthz", 200)
	other := connectClient(t, ctx, endpoint)
	token := f.token(t, "raven", false)
	other.send(proto.OpcodeHello, proto.Hello{ClientVersion: 1, ProtoVersion: 1, AccessToken: token}.Encode)
	other.expectError(proto.ErrorCodeRetry)
	_ = other.conn.CloseNow()
	op.admin(admin.Unavailable, "save-now")
	_ = op.conn.CloseNow()
	c.send(proto.OpcodeBuy, buy.Encode)
	c.expectError(proto.ErrorCodeRetry)
	c.send(proto.OpcodeMove, proto.Move{InputSeq: 1, HeldDirs: sim.MoveDirRight, RunFlag: 1}.Encode)
	moving := c.motion(1, false)
	if moving.Speed != sim.WalkSpeedWire || moving.Pos.X <= 0 {
		t.Fatal("not walking", moving)
	}
	stop := c.move(2, 0)

	// Observe the whole window, including repeated probe failures, live
	// ping/pong and an attempted purchase on the same connection.
	for time.Since(down) < 59400*time.Millisecond {
		delay := min(5*time.Second, time.Until(down.Add(59400*time.Millisecond)))
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(delay):
		}
		p.http(t, "HEAD", "/readyz", 503)
		p.http(t, "HEAD", "/healthz", 200)
		c.send(proto.OpcodeBuy, buy.Encode)
		c.expectError(proto.ErrorCodeRetry)
	}
	c.send(proto.OpcodeMove, proto.Move{InputSeq: 3, HeldDirs: sim.MoveDirRight, RunFlag: 1}.Encode)
	last := c.motion(3, false)
	if last.Speed != sim.WalkSpeedWire || last.Pos.X <= stop.X {
		t.Fatal("grace ended early", last)
	}
	held := c.motion(3, true)
	grace := time.Since(down)
	if grace < 59500*time.Millisecond || grace > 61*time.Second || held.Pos.X < last.Pos.X {
		t.Fatal("cutoff", grace, held)
	}
	c.send(proto.OpcodeMove, proto.Move{InputSeq: 4, HeldDirs: sim.MoveDirRight}.Encode)
	c.expectError(proto.ErrorCodeRetry)
	const work = "voxilian_tick_work_seconds_count"
	const pulses = "voxilian_tick_held_total"
	m := p.http(t, "GET", "/metrics", 200)
	steps, holds := readCount(t, m, work), readCount(t, m, pulses)
	waitFor(t, "held pulses", func() bool {
		m = p.http(t, "GET", "/metrics", 200)
		return readCount(t, m, pulses) >= holds+5
	})
	if readCount(t, m, work) != steps {
		t.Fatal("simulation advanced during hold")
	}
	var touched bool
	err = db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ledger) OR EXISTS(SELECT 1 FROM accounts WHERE keycloak_sub='raven') OR EXISTS(SELECT 1 FROM characters WHERE revision<>0)`).Scan(&touched)
	if err != nil || touched {
		t.Fatal("denied work committed", err)
	}

	reconnect := time.Now()
	restore()
	up := p.awaitReady(t, ctx, 200)
	if pos := c.move(4, 0); pos != held.Pos {
		t.Fatal("replayed input", pos, held.Pos)
	}
	c.say("Returned")
	c.send(proto.OpcodeBuy, buy.Encode)
	inv, err := proto.DecodeInventoryDelta(c.until(proto.OpcodeInventoryDelta))
	if err != nil {
		t.Fatal(err)
	}
	checkPurchase(t, inv.Items, 1)
	fresh := connectClient(t, ctx, endpoint)
	fresh.hello(token)
	p.signal(t, syscall.SIGTERM, true)
	e.saved(t, "finch", held.Pos)
	recoveryRows(t, ctx, e.dsn, 1)
	t.Logf("readiness fell after %v, grace %v, hold %d pulses, readiness restored after %v, stopped at %+v", down.Sub(start), grace, readCount(t, m, pulses)-holds, up.Sub(reconnect), held.Pos)
}
