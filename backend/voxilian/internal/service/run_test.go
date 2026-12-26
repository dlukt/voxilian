package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

type runLog struct {
	mu        sync.Mutex
	text      strings.Builder
	listening chan string
}

func (l *runLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var event struct{ Msg, Address string }
	if json.Unmarshal(p, &event) == nil && event.Msg == "world listening" {
		select {
		case l.listening <- event.Address:
		default:
		}
	}
	return l.text.Write(p)
}

func (l *runLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

type testProcess struct {
	address string
	log     *runLog
	cancel  context.CancelFunc
	done    chan struct{}
	err     error
}

func launchService(t *testing.T, f *fixture) *testProcess {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	s := &testProcess{cancel: cancel, done: make(chan struct{}), log: &runLog{listening: make(chan string, 1)}}
	go func() { defer close(s.done); s.err = Run(ctx, f.cfg, s.log) }()
	t.Cleanup(func() { s.cancel(); _ = s.wait(t) })
	select {
	case s.address = <-s.log.listening:
	case <-s.done:
		t.Fatal("startup failed", s.err)
	case <-time.After(15 * time.Second):
		t.Fatal("server did not start")
	}
	if !strings.HasPrefix(s.address, "127.0.0.1:") {
		t.Fatal("unexpected listener", s.address)
	}
	return s
}

func (s *testProcess) wait(t *testing.T) error {
	t.Helper()
	select {
	case <-s.done:
		return s.err
	case <-time.After(12 * time.Second):
		t.Fatal("server did not stop")
	}
	return nil
}

func (s *testProcess) http(t *testing.T, method, path string, want int) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://"+s.address+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if resp.StatusCode != want || err != nil {
		t.Fatal(method, path, resp.StatusCode, err)
	}
	return string(b)
}

func readyForRun(t *testing.T) *fixture {
	t.Helper()
	f := serviceFixture(t)
	f.cfg.World.Mode = "procedural"
	f.cfg.World.Seed = 257
	f.cfg.ShutdownTimeoutSeconds = 5
	f.migrate(t)
	f.seed(t)
	return f
}

func TestRunServicePG(t *testing.T) {
	f := readyForRun(t)
	s := launchService(t, f)
	if s.http(t, "GET", "/healthz", 200) != "ok\n" || s.http(t, "GET", "/readyz", 200) != "ready\n" {
		t.Fatal("probe")
	}
	s.http(t, "HEAD", "/readyz", 200)
	for _, p := range []string{"/", "/ws/", "//ws", "/%77s", "/metrics/", "/debug/pprof/", "/healthz/../metrics"} {
		s.http(t, "GET", p, 404)
	}
	for _, p := range []string{"/ws", "/healthz", "/metrics", "/readyz"} {
		s.http(t, "POST", p, 405)
	}
	if err := Run(t.Context(), f.cfg, io.Discard); !errors.Is(err, store.ErrWorldInUse) {
		t.Fatal("overlap", err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 12*time.Second)
	defer stop()
	token := f.token(t, "finch", false)
	c := connectClient(t, ctx, "ws://"+s.address+"/ws")
	c.hello(token)
	c.create("Finch")
	c.enter()
	c.move(1, sim.MoveDirRight)
	end := c.move(2, 0)
	metrics := s.http(t, "GET", "/metrics", 200)
	for _, want := range []string{"voxilian_ws_sessions 1\n", "voxilian_tick_work_seconds_count ", "voxilian_sim_ingress_total", "voxilian_ws_frame_bytes_total"} {
		if !strings.Contains(metrics, want) {
			t.Fatal("missing", want)
		}
	}
	s.cancel()
	if err := s.wait(t); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.log.String(), token) || strings.Contains(s.log.String(), f.cfg.PGDSN) || !strings.Contains(s.log.String(), "world stopped") {
		t.Fatal("unsafe or incomplete logs")
	}
	// Clean restart against migrated data must recover the exact position.
	next := launchService(t, f)
	d := connectClient(t, ctx, "ws://"+next.address+"/ws")
	d.hello(token)
	d.list("Finch")
	if pos := d.enter(); pos != end || pos.X <= 0 {
		t.Fatal(pos, end)
	}
	next.cancel()
	if err := next.wait(t); err != nil {
		t.Fatal(err)
	}
}

func TestRunStartupFailuresPG(t *testing.T) {
	f := readyForRun(t)
	if err := Run(t.Context(), f.cfg, nil); err == nil {
		t.Fatal("missing diagnostics")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Run(ctx, f.cfg, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ls, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ls.Close()
	bad := f.cfg
	bad.WSBind = ls.Addr().String()
	if err = Run(t.Context(), bad, io.Discard); err == nil || !strings.Contains(err.Error(), "listen") {
		t.Fatal(err)
	}
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer slow.Close()
	bad = f.cfg
	bad.StartupTimeoutSeconds = 1
	bad.OIDC.JWKSURL = slow.URL + "/keys"
	if err = Run(t.Context(), bad, io.Discard); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	s := launchService(t, f)
	s.cancel()
	if err = s.wait(t); err != nil {
		t.Fatal("startup failure leaked resources", err)
	}
}

func TestRunUnexpectedListenerFailure(t *testing.T) {
	g, _ := testGame(t)
	ls, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err = ls.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	if err = g.serve(ctx, ls); err == nil || ctx.Err() != nil || g.availability.Ready() {
		t.Fatal("ignored listener exit", err)
	}
	select {
	case <-g.closed:
	default:
		t.Fatal("missing shutdown")
	}
}

func TestRunReplacedPG(t *testing.T) {
	f := readyForRun(t)
	s := launchService(t, f)
	control, err := pgx.Connect(t.Context(), f.cfg.PGDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close(context.Background())
	// Simulate recovery of the isolated database by a different owner.
	// Terminate only sessions holding this test world's ownership lock.
	if _, err = control.Exec(t.Context(), `BEGIN;
 UPDATE world_owner SET epoch=gen_random_uuid();
 SELECT pg_terminate_backend(pid,5000) FROM pg_locks WHERE locktype='advisory'
 AND database=(SELECT oid FROM pg_database WHERE datname=current_database())
 AND classid=1448627278 AND objid=1 AND objsubid=2 AND granted;
 COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err = s.wait(t); err == nil || !strings.Contains(err.Error(), "ownership") {
		t.Fatal("silent replacement", err)
	}
	if strings.Contains(s.log.String(), "world stopped") {
		t.Fatal("logged clean shutdown after fatal loss")
	}
}
