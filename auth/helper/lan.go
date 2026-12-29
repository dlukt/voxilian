package main

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const lanHost = "127.0.0.1:8180"

// Keep the realm's loopback issuer and the browser callback unchanged. A
// playtest package trusts its own server certificate only, without modifying
// the computer's certificate store. The browser and socket share one port.
func startLAN(b *broker) (*http.Server, error) {
	if b.issuer != "http://"+lanHost+"/realms/voxilian" {
		return nil, errIdentity
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	profile, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "lan.json"))
	if err != nil {
		return nil, err
	}
	handler, id, err := lanProxy(profile)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp4", lanHost)
	if err != nil {
		return nil, err
	}
	// A login remembered for a different test realm must never be reused.
	b.keyID = id
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second,
		ErrorLog: log.New(io.Discard, "", 0)}
	go srv.Serve(ln)
	return srv, nil
}

func lanProxy(data []byte) (http.Handler, string, error) {
	var config struct{ Address, Certificate string }
	if json.Unmarshal(data, &config) != nil {
		return nil, "", errIdentity
	}
	addr, err := netip.ParseAddrPort(config.Address)
	if err != nil || !addr.Addr().Is4() || !addr.Addr().IsPrivate() || addr.Port() == 0 {
		return nil, "", errIdentity
	}
	block, rest := pem.Decode([]byte(config.Certificate))
	if block == nil || block.Type != "CERTIFICATE" || len(rest) > 0 {
		return nil, "", errIdentity
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || cert.IsCA || cert.VerifyHostname(addr.Addr().String()) != nil {
		return nil, "", errIdentity
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 12 * time.Second, IdleConnTimeout: 30 * time.Second}
	id := fmt.Sprintf("lan/%s/%x", addr, sha256.Sum256(cert.Raw))
	return newLANHandler(addr.String(), tr), id, nil
}

func newLANHandler(address string, transport http.RoundTripper) http.Handler {
	remote := &url.URL{Scheme: "https", Host: address}
	proxy := &httputil.ReverseProxy{
		Rewrite:   func(r *httputil.ProxyRequest) { r.SetURL(remote) },
		Transport: transport, ErrorLog: log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Can't reach the Voxilian LAN server. Check your connection and game build.", http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if r.Host != lanHost || (path != "/ws" && !strings.HasPrefix(path, "/realms/voxilian/") && !strings.HasPrefix(path, "/resources/")) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}
