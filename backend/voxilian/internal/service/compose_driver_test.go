//go:build unix

package service

import (
	"context"
	"crypto/rand"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/oidctest"
	"github.com/dlukt/voxilian/internal/simtest"
)

// The only external input is an immutable Voxilian image digest. Every
// endpoint, trust root, account and project belongs to this test.
type rehearsal struct {
	project, overlay string
	env              []string
	secrets          []string
}

func (r *rehearsal) command(ctx context.Context, args ...string) (string, error) {
	flags := []string{"compose", "--env-file", "/dev/null", "-p", r.project, "-f", "compose.prod.yaml", "-f", r.overlay, "--profile", "prod"}
	cmd := exec.CommandContext(ctx, "docker", append(flags, args...)...)
	cmd.Env = r.env
	cmd.Dir = "../.."
	data, err := cmd.CombinedOutput()
	raw := string(data)
	for _, secret := range r.secrets {
		if secret != "" && strings.Contains(raw, secret) {
			return "", errReleaseLeak
		}
	}
	return raw, err
}

var errReleaseLeak = errors.New("release contained a credential in command output")

func (r *rehearsal) run(t *testing.T, ok bool, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	output, err := r.command(ctx, args...)
	if errors.Is(err, errReleaseLeak) || ctx.Err() != nil || (err == nil) != ok {
		t.Fatalf("compose %s returned %v, %v", args[0], err, ctx.Err())
	}
	return output
}

func (r *rehearsal) address(t *testing.T) string {
	t.Helper()
	addr, err := netip.ParseAddrPort(strings.TrimSpace(r.run(t, true, "port", "proxy", "8443")))
	if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 {
		t.Fatal("untrusted proxy listener")
	}
	return addr.String()
}

func newRehearsal(t *testing.T, lab *simtest.ReleaseLab, db simtest.ReleaseDatabase, realm *oidctest.Realm, digest string) *rehearsal {
	t.Helper()
	if !regexp.MustCompile("^sha256:[0-9a-f]{64}$").MatchString(digest) {
		t.Fatal("expected a SHA-256 image digest")
	}
	r := &rehearsal{project: "voxilian-drill-" + strings.ToLower(rand.Text()), overlay: filepath.Join(t.TempDir(), "test.yaml")}
	// This overlay only supplies private fixture networking and its public
	// CA. The services, dependencies and security controls are unchanged.
	data := `networks:
  default:
    external: true
    name: "${LAB_NETWORK}"
x-trust: &trust
  volumes:
    - type: bind
      source: "${LAB_CA}"
      target: /run/trust/rehearsal.pem
      read_only: true
      bind:
        create_host_path: false
services:
  migrate: *trust
  grant: *trust
  seed: *trust
  app:
    <<: *trust
    environment:
      SSL_CERT_FILE: /run/trust/rehearsal.pem
`
	if err := os.WriteFile(r.overlay, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "VOX") && !strings.HasPrefix(v, "COMPOSE_") && !strings.HasPrefix(v, "LAB_") {
			r.env = append(r.env, v)
		}
	}
	cert := lab.Issue(t, "play.test")
	r.env = append(r.env, "LAB_NETWORK="+lab.Network.Name, "LAB_CA="+lab.CAFile, "VOX_IMAGE_DIGEST="+digest,
		"VOX_TLS_BIND=127.0.0.1", "VOX_TLS_PORT=0", "VOX_TLS_DIR="+cert.Dir, "VOX_PG_RUNTIME_ROLE="+simtest.GameRole,
		"VOX_PG_MIGRATE_DSN="+db.InternalOwner, "VOX_PG_DSN="+db.InternalGame,
		"VOX_OIDC_ISSUER="+realm.Issuer, "VOX_OIDC_JWKS_URL=https://login.test:8443/realms/voxilian/protocol/openid-connect/certs")
	for _, dsn := range []string{db.InternalOwner, db.InternalGame} {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal("invalid fixture database URL")
		}
		secret, _ := u.User.Password()
		r.secrets = append(r.secrets, secret)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if _, err := r.command(ctx, "down", "--timeout", "40"); err != nil {
			t.Error("could not tear down disposable release", r.project, err)
		}
	})
	return r
}

func imageRevision(t *testing.T, digest string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "image", "inspect", "--format", `{{index .Config.Labels "org.opencontainers.image.revision"}}`, "ghcr.io/dlukt/voxilian@"+digest)
	data, err := cmd.Output()
	if err != nil {
		t.Fatal("inspecting release image", err)
	}
	return strings.TrimSpace(string(data))
}
