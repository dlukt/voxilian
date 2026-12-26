//go:build unix

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/config"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

// A fresh working directory, explicit configuration and no inherited
// VOX_* variables prevent accidental use of the developer's credentials
// or database. Keep the ephemeral DSN out of both argv and the file.
type executable struct {
	dir, path, config, dsn, runtimeRole string
}

func compileGame(t *testing.T, c config.Config) executable {
	t.Helper()
	dir := t.TempDir()
	e := executable{dir: dir, path: filepath.Join(dir, "voxilian"), config: filepath.Join(dir, "server.yaml"), dsn: c.PGDSN, runtimeRole: c.PGRuntimeRole}
	build := exec.CommandContext(t.Context(), "go", "build", "-o", e.path, ".")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %v %s", err, out)
	}
	e.writeConfig(t, c)
	return e
}

func (e executable) writeConfig(t *testing.T, c config.Config) {
	t.Helper()
	seed, err := filepath.Abs(c.SeedDataDir)
	if err != nil {
		t.Fatal(err)
	}
	constants, err := filepath.Abs(c.WorldConstantsPath)
	if err != nil {
		t.Fatal(err)
	}
	file := fmt.Sprintf("ws_bind: %q\nseed_data_dir: %q\nworld_constants_path: %q\nworld:\n  mode: %q\n  seed: %d\noidc:\n  issuer: %q\n  jwks_url: %q\nshutdown_timeout_seconds: %d\nsnapshot_interval_seconds: %d\n", c.WSBind, seed, constants, c.World.Mode, c.World.Seed, c.OIDC.Issuer, c.OIDC.JWKSURL, c.ShutdownTimeoutSeconds, c.SnapshotIntervalSeconds)
	if err = os.WriteFile(e.config, []byte(file), 0600); err != nil {
		t.Fatal(err)
	}
}

func (e executable) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, e.path, append([]string{"--config", e.config}, args...)...)
	cmd.Dir = e.dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "VOX_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "VOX_PG_DSN="+e.dsn, "VOX_PG_RUNTIME_ROLE="+e.runtimeRole)
	return cmd
}

func (e executable) invoke(t *testing.T, ok bool, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := e.command(ctx, args...)
	out, err := cmd.CombinedOutput()
	result := string(out)
	if strings.Contains(result, e.dsn) || strings.Contains(result, "DO-NOT-PRINT") {
		t.Fatal("credential in command output")
	}
	if ctx.Err() != nil || (err == nil) != ok {
		t.Fatalf("command %s returned %v %s", args[0], err, result)
	}
	return result
}

type binaryProcess struct {
	*testProcess
	cmd *exec.Cmd
}

func (e executable) start(t *testing.T) *binaryProcess {
	t.Helper()
	return e.startWith(t, nil)
}

func (e executable) startWith(t *testing.T, prepare func(*exec.Cmd) error) *binaryProcess {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	s := &binaryProcess{testProcess: &testProcess{cancel: cancel, done: make(chan struct{}), log: &runLog{listening: make(chan string, 1)}}, cmd: e.command(ctx, "serve")}
	s.cmd.Stderr = s.log
	s.cmd.Stdout = s.log
	if prepare != nil {
		if err := prepare(s.cmd); err != nil {
			cancel()
			t.Fatal(err)
		}
	}
	if err := s.cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	go func() { s.err = s.cmd.Wait(); close(s.done) }()
	t.Cleanup(func() { s.cancel(); _ = s.wait(t) })
	select {
	case s.address = <-s.log.listening:
	case <-s.done:
		if strings.Contains(s.log.String(), e.dsn) {
			t.Fatal("DSN in output")
		}
		t.Fatalf("serve failed %v %s", s.err, s.log.String())
	case <-time.After(25 * time.Second):
		t.Fatal("server did not start")
	}
	if !strings.HasPrefix(s.address, "127.0.0.1:") {
		t.Fatal("unexpected listener", s.address)
	}
	return s
}

func (p *binaryProcess) signal(t *testing.T, sig os.Signal, success bool) {
	t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
	err := p.wait(t)
	var exit *exec.ExitError
	if (err == nil) != success || !success && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		t.Fatalf("signal %v result %v", sig, err)
	}
}

func TestCompiledServeSignalsPG(t *testing.T) {
	f := readyForRun(t)
	e := compileGame(t, f.cfg)
	bad := e
	bad.dsn = "postgres://DO-NOT-PRINT@%zz"
	bad.invoke(t, false, "serve")
	bad.invoke(t, false, "migrate", "status")
	e.invoke(t, false, "serve", "unexpected")
	for _, sig := range []os.Signal{syscall.SIGTERM, os.Interrupt} {
		p := e.start(t)
		p.http(t, "GET", "/healthz", 200)
		p.http(t, "GET", "/readyz", 200)
		p.signal(t, sig, true)
		log := p.log.String()
		if strings.Contains(log, e.dsn) || !strings.Contains(log, "world stopped") {
			t.Fatal("incomplete or unsafe diagnostics")
		}
	}
	// A signal is not a successful shutdown if the final write cannot
	// finish. Freeze this test database until the child has exited.
	f.cfg.ShutdownTimeoutSeconds = 1
	e.writeConfig(t, f.cfg)
	p := e.start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	c := connectClient(t, ctx, "ws://"+p.address+"/ws")
	token := f.token(t, "finch", false)
	c.hello(token)
	c.create("Finch")
	c.enter()
	c.move(1, sim.MoveDirRight)
	c.move(2, 0)
	lock, err := pgx.Connect(ctx, e.dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close(context.Background())
	if _, err = lock.Exec(ctx, "BEGIN; LOCK TABLE characters IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	p.signal(t, syscall.SIGTERM, false)
	log := p.log.String()
	if strings.Contains(log, token) || strings.Contains(log, e.dsn) || strings.Contains(log, "world stopped") || !strings.Contains(log, "deadline exceeded") {
		t.Fatal("unsafe or missing shutdown failure")
	}
}

func TestCompiledProductionTLS(t *testing.T) {
	cfg := config.Defaults()
	cfg.WorldConstantsPath = "../../world.toml"
	cfg.SeedDataDir = "../../seed"
	cfg.PGDSN = "postgres://game:DO-NOT-PRINT@127.0.0.1:1/world?sslmode=disable"
	cfg.PGRuntimeRole = "game"
	cfg.OIDC.Issuer = "https://login.invalid/realm"
	cfg.OIDC.JWKSURL = "https://login.invalid/keys"
	exe := compileGame(t, cfg)
	for _, args := range [][]string{{"migrate", "up"}, {"migrate", "down"}, {"migrate", "status"}, {"migrate", "grant-runtime", "game"}, {"seed"}, {"serve"}, {"seed", "--check"}} {
		cmd := exe.command(t.Context(), args...)
		cmd.Env = append(cmd.Env, "VOX_PRODUCTION=true", "VOX_WS_BIND=127.0.0.1:8080", "VOX_TRUSTED_PROXIES=127.0.0.1/32")
		raw, err := cmd.CombinedOutput()
		out := string(raw)
		if strings.Contains(out, "DO-NOT-PRINT") {
			t.Fatalf("%v leaked database credentials", args)
		}
		if args[len(args)-1] == "--check" {
			if err != nil || !strings.HasPrefix(out, "validated spells=") {
				t.Fatal("offline check failed", err)
			}
		} else if err == nil || !strings.Contains(out, store.ErrDatabaseTLS.Error()) {
			t.Fatalf("%v did not reject insecure PostgreSQL: %v, %s", args, err, out)
		}
	}
}
