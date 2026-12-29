package main

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLANProfileAndLocalOrigin(t *testing.T) {
	// A LAN profile cannot change the local issuer or select a public host.
	for _, address := range []string{"example.org:27590", "127.0.0.1:8080", "192.168.10.9:0", "[::1]:443", "192.168.10.9:8080/path"} {
		profile, _ := json.Marshal(map[string]string{"address": address, "certificate": ""})
		if _, _, err := lanProxy(profile); err == nil {
			t.Fatalf("accepted %q", address)
		}
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" {
			t.Error("unexpected route")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	// The test certificate includes 127.0.0.1 as a SAN.
	proxy := newLANHandler(server.Listener.Addr().String(), server.Client().Transport)
	request := func(host, route string) int {
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+route, nil))
		return w.Code
	}
	if request("other.invalid", "/ws") != 403 || request("127.0.0.1:8180", "/admin/") != 403 ||
		request("127.0.0.1:8180", "/ws") != 204 {
		t.Fatal("incorrect LAN forwarding")
	}
	profile, _ := json.Marshal(map[string]string{"address": "192.168.10.9:27590", "certificate": string(cert)})
	if _, _, err := lanProxy(profile); err == nil {
		t.Fatal("address does not match server certificate")
	}
}
