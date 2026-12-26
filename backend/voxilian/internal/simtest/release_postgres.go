package simtest

import (
	"context"
	"crypto/rand"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	tcnet "github.com/testcontainers/testcontainers-go/network"
)

const GameRole = "game"

type ReleaseDatabase struct {
	// Host credentials for the test process and the equivalent URLs
	// inside the disposable network. Never print these fields.
	Owner, Game                 string
	InternalOwner, InternalGame string
}

func (l *ReleaseLab) Postgres(t *testing.T) ReleaseDatabase {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	pair := l.Issue(t, "db.test")
	ownerPass, gamePass := rand.Text(), rand.Text()
	init := filepath.Join(t.TempDir(), "roles.sql")
	sql := "CREATE ROLE installer LOGIN PASSWORD '" + ownerPass + "';\nCREATE ROLE game LOGIN PASSWORD '" + gamePass + "';\nALTER DATABASE world OWNER TO installer;\n"
	if err := os.WriteFile(init, []byte(sql), 0600); err != nil {
		t.Fatal(err)
	}
	const certDir = "/tmp/testcontainers-go/postgres/"
	pg, err := postgres.Run(ctx, "postgres:18-alpine",
		postgres.WithDatabase("world"), postgres.WithUsername("fixture"), postgres.WithPassword(rand.Text()),
		postgres.WithInitScripts(init), postgres.WithSSLCert(l.CAFile, pair.Cert, pair.Key),
		testcontainers.WithCmd("postgres", "-c", "fsync=on", "-c", "ssl=on", "-c", "ssl_cert_file="+certDir+"server.cert", "-c", "ssl_key_file="+certDir+"server.key"),
		tcnet.WithNetwork([]string{"db.test"}, l.Network),
		testcontainers.WithHostConfigModifier(func(h *container.HostConfig) {
			h.PortBindings = network.PortMap{network.MustParsePort("5432/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "0"}}}
		}),
		postgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, pg)
	if err != nil {
		t.Fatal("starting temporary TLS database", err)
	}
	port, err := pg.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatal(err)
	}
	urlFor := func(host, name, pass, ca string) string {
		u := url.URL{Scheme: "postgres", Host: host, Path: "/world", User: url.UserPassword(name, pass)}
		u.RawQuery = url.Values{"sslmode": {"verify-full"}, "sslrootcert": {ca}}.Encode()
		return u.String()
	}
	host := "127.0.0.1:" + port.Port()
	return ReleaseDatabase{
		Owner:         urlFor(host, "installer", ownerPass, l.CAFile),
		Game:          urlFor(host, GameRole, gamePass, l.CAFile),
		InternalOwner: urlFor("db.test:5432", "installer", ownerPass, ContainerCA),
		InternalGame:  urlFor("db.test:5432", GameRole, gamePass, ContainerCA),
	}
}
