package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func signed(t *testing.T, k *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: k}, (&jose.SignerOptions{}).WithHeader("kid", "local"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(s).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestVerifiedIdentityAndRotatingRefresh(t *testing.T) {
	keyring.MockInit()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mx := "/realms/voxilian/protocol/openid-connect"
	mux.HandleFunc(mx+"/certs", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "local", Algorithm: "RS256", Use: "sig"}}})
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	issuer := server.URL + "/realms/voxilian"
	b, err := newBroker(issuer)
	if err != nil {
		t.Fatal(err)
	}
	c := map[string]any{"iss": issuer, "aud": clientID, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(), "nonce": "session", "sub": "player"}
	token := func(k *rsa.PrivateKey) *oauth2.Token {
		return (&oauth2.Token{AccessToken: "access", RefreshToken: "before", TokenType: "Bearer", Expiry: time.Now().Add(time.Minute)}).WithExtra(map[string]any{"id_token": signed(t, k, c)})
	}
	for field, invalid := range map[string]any{"iss": issuer + "/other", "aud": "foreign", "nonce": "wrong", "exp": 1, "sub": "", "azp": "elsewhere"} {
		saved := c[field]
		c[field] = invalid
		if b.accept(t.Context(), token(key), credential{Nonce: "session"}, false) == nil {
			t.Fatal("accepted invalid", field)
		}
		if saved == nil {
			delete(c, field)
		} else {
			c[field] = saved
		}
	}
	if b.accept(t.Context(), token(other), credential{Nonce: "session"}, false) == nil {
		t.Fatal("accepted untrusted signature")
	}
	if err = b.accept(t.Context(), token(key), credential{Nonce: "session"}, true); err != nil {
		t.Fatal(err)
	}
	raw := signed(t, key, c)
	mux.HandleFunc(mx+"/token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != "before" || r.FormValue("client_id") != clientID {
			http.Error(w, "invalid", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"token_type": "Bearer", "access_token": "new", "expires_in": 300, "refresh_token": "after", "id_token": raw})
	})
	restored, _ := newBroker(issuer)
	if err = restored.restore(t.Context()); err != nil || restored.account.Refresh != "after" || !restored.saved {
		t.Fatal("refresh failed", err)
	}
	data, err := keyring.Get(service, issuer)
	var entry credential
	if err != nil || json.Unmarshal([]byte(data), &entry) != nil || entry.Refresh != "after" {
		t.Fatal("replacement not saved")
	}
	restored.signOut(t.Context())
	if _, err := keyring.Get(service, issuer); err == nil || restored.account.Refresh != "" {
		t.Fatal("refresh left after sign-out")
	}
}

func TestIssuerAllowlist(t *testing.T) {
	for _, s := range []string{"http://example.invalid", "http://127.0.0.1.evil.invalid", "http://127.0.0.1:99@elsewhere", "https://host#fragment", "https://host?query", "https://host/../other", "file:///tmp"} {
		if _, err := newBroker(s); err == nil {
			u, _ := url.Parse(s)
			t.Error("allowed issuer", u.Host)
		}
	}
}
