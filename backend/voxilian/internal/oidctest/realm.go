// Package oidctest runs an isolated Keycloak fixture with loopback host ports.
// It is used by tests only. No external tenant, password or endpoint
// is accepted as input.
package oidctest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/testcontainers/testcontainers-go"
	tcnet "github.com/testcontainers/testcontainers-go/network"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/dlukt/voxilian/internal/simtest"
)

const (
	image    = "quay.io/keycloak/keycloak:26.8.3"
	ClientID = "voxilian-game"
	Audience = "voxilian-server"
	Player   = "walker"
	Operator = "warden"
)

type Realm struct {
	Issuer      string `json:"issuer"`
	AuthURL     string `json:"authorization_endpoint"`
	TokenURL    string `json:"token_endpoint"`
	JWKSURL     string `json:"jwks_uri"`
	credentials map[string]string
	trust       *tls.Config
}

func newBrowser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	// Never follow a redirect with credentials. The caller validates
	// each location explicitly before proceeding with the test.
	return &http.Client{Timeout: 10 * time.Second, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (r *Realm) browser(t *testing.T) *http.Client {
	t.Helper()
	client := newBrowser(t)
	if r.trust != nil {
		tr := &http.Transport{TLSClientConfig: r.trust.Clone()}
		t.Cleanup(tr.CloseIdleConnections)
		client.Transport = tr
	}
	return client
}

// Start makes two test principals in an in-memory copy of the
// checked-in realm. The container is destroyed by test cleanup.
func Start(t *testing.T, realmFile string) *Realm {
	t.Helper()
	return start(t, realmFile, nil)
}

// StartTLS only exposes discovery and login to the test process and
// the private rehearsal network. Both use the same ephemeral CA.
func StartTLS(t *testing.T, realmFile string, lab *simtest.ReleaseLab) *Realm {
	t.Helper()
	if lab == nil {
		t.Fatal("missing rehearsal lab")
	}
	return start(t, realmFile, lab)
}

func start(t *testing.T, realmFile string, lab *simtest.ReleaseLab) *Realm {
	t.Helper()
	data, err := os.ReadFile(realmFile)
	if err != nil {
		t.Fatal(err)
	}
	var realm map[string]any
	if err = json.Unmarshal(data, &realm); err != nil {
		t.Fatal(err)
	}
	if _, ok := realm["users"]; ok || realm["realm"] != "voxilian" {
		t.Fatal("expected portable Voxilian realm")
	}
	r := &Realm{credentials: map[string]string{Player: rand.Text(), Operator: rand.Text()}}
	var users []map[string]any
	for _, name := range []string{Player, Operator} {
		user := map[string]any{"username": name, "enabled": true, "email": name + "@example.invalid", "emailVerified": true, "firstName": "Test", "lastName": name,
			"realmRoles":  []string{"offline_access"},
			"credentials": []any{map[string]any{"type": "password", "value": r.credentials[name], "temporary": false}}}
		if name == Operator {
			user["clientRoles"] = map[string]any{Audience: []string{"vox-admin"}}
		}
		users = append(users, user)
	}
	realm["users"] = users
	data, err = json.Marshal(realm)
	if err != nil {
		t.Fatal(err)
	}
	// The default strategy wrapper caps even a longer HTTP wait at 60s.
	// Allow cold image pull and realm import on shared CI runners.
	const startup = 3 * time.Minute
	ctx, cancel := context.WithTimeout(t.Context(), startup+time.Minute)
	defer cancel()
	const discovery = "/realms/voxilian/.well-known/openid-configuration"
	scheme, endpoint := "http", "8080/tcp"
	args := []string{"start-dev", "--import-realm"}
	files := []testcontainers.ContainerFile{{Reader: bytes.NewReader(data), ContainerFilePath: "/opt/keycloak/data/import/voxilian-realm.json", FileMode: 0444}}
	var opts []testcontainers.ContainerCustomizer
	ready := wait.ForHTTP(discovery).WithStartupTimeout(startup)
	if lab != nil {
		scheme, endpoint = "https", "8443/tcp"
		pair := lab.Issue(t, "login.test")
		files = append(files,
			testcontainers.ContainerFile{HostFilePath: pair.Cert, ContainerFilePath: "/opt/keycloak/conf/tls.crt", FileMode: 0444},
			testcontainers.ContainerFile{HostFilePath: pair.Key, ContainerFilePath: "/opt/keycloak/conf/tls.key", FileMode: 0444})
		args = append(args, "--https-certificate-file=/opt/keycloak/conf/tls.crt", "--https-certificate-key-file=/opt/keycloak/conf/tls.key", "--http-enabled=false")
		opts = append(opts, tcnet.WithNetwork([]string{"login.test"}, lab.Network))
		r.trust = lab.ClientTLS()
		ready.WithTLS(true, r.trust.Clone()).WithForcedIPv4LocalHost()
	}
	opts = append(opts,
		testcontainers.WithFiles(files...),
		testcontainers.WithExposedPorts(endpoint),
		testcontainers.WithHostConfigModifier(func(h *container.HostConfig) {
			h.PortBindings = network.PortMap{network.MustParsePort(endpoint): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
		}),
		testcontainers.WithCmd(args...),
		testcontainers.WithWaitStrategyAndDeadline(startup, ready.WithPort(endpoint)))
	ctr, err := testcontainers.Run(ctx, image, opts...)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatal(err)
	}
	port, err := ctr.MappedPort(ctx, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	host := scheme + "://127.0.0.1:" + port.Port()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+discovery, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := r.browser(t).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(r); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatal("invalid OIDC discovery", resp.StatusCode, err)
	}
	base := host + "/realms/voxilian"
	oidc := base + "/protocol/openid-connect/"
	if r.Issuer != base || r.AuthURL != oidc+"auth" || r.TokenURL != oidc+"token" || r.JWKSURL != oidc+"certs" {
		t.Fatal("discovery left the isolated realm")
	}
	return r
}
