package simtest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/network"
)

const ContainerCA = "/run/trust/rehearsal.pem"

// ReleaseLab creates its own trust root and Docker network. No input
// URL, signing key, password or database is accepted from a developer.
type ReleaseLab struct {
	Network    *testcontainers.DockerNetwork
	CAFile     string
	root       *x509.Certificate
	signingKey *ecdsa.PrivateKey
}

type ServerCertificate struct{ Dir, Cert, Key string }

func testKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func testPEM(t *testing.T, path, kind string, der []byte) {
	t.Helper()
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	// The host parent is private. The container runs with a different
	// UID and sees only this file or the dedicated server directory.
	if err := os.Chmod(path, 0444); err != nil {
		t.Fatal(err)
	}
}

func NewReleaseLab(t *testing.T) *ReleaseLab {
	t.Helper()
	nw, err := network.New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	testcontainers.CleanupNetwork(t, nw)
	now := time.Now()
	root := &x509.Certificate{Subject: pkix.Name{CommonName: "Disposable Voxilian rehearsal CA"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	key := testKey(t)
	der, err := x509.CreateCertificate(rand.Reader, root, root, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	root, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rehearsal.pem")
	testPEM(t, path, "CERTIFICATE", der)
	return &ReleaseLab{Network: nw, CAFile: path, root: root, signingKey: key}
}

func (l *ReleaseLab) ClientTLS() *tls.Config {
	pool := x509.NewCertPool()
	pool.AddCert(l.root)
	return &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
}

// Issue separates each server's key material. The CA private key never
// leaves memory. Place files under a private test directory, mounting
// only its child where a non-root container can read the pair.
func (l *ReleaseLab) Issue(t *testing.T, name string) ServerCertificate {
	t.Helper()
	private, err := os.MkdirTemp(t.TempDir(), "private-")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(private, "server")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	paths := ServerCertificate{Dir: dir, Cert: filepath.Join(dir, "fullchain.pem"), Key: filepath.Join(dir, "privkey.pem")}
	key := testKey(t)
	leaf := &x509.Certificate{Subject: pkix.Name{CommonName: name}, NotBefore: l.root.NotBefore, NotAfter: l.root.NotAfter,
		DNSNames: []string{name}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, l.root, &key.PublicKey, l.signingKey)
	if err != nil {
		t.Fatal(err)
	}
	testPEM(t, paths.Cert, "CERTIFICATE", der)
	data, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	testPEM(t, paths.Key, "PRIVATE KEY", data)
	return paths
}
