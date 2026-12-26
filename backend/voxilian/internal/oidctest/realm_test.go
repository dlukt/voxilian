package oidctest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestImportedRealm(t *testing.T) {
	r := Start(t, "../../deploy/keycloak/voxilian-realm.json")
	if !strings.HasPrefix(r.Issuer, "http://127.0.0.1:") || r.JWKSURL != r.Issuer+"/protocol/openid-connect/certs" {
		t.Fatal("untrusted issuer or key location")
	}
	client := newBrowser(t)
	for _, tc := range []struct {
		name, redirect, method string
		valid                  bool
	}{
		{"loopback", "http://127.0.0.1:49601", "S256", true},
		{"different_port", "http://127.0.0.1:39602", "S256", true},
		{"no_challenge", "http://127.0.0.1:49601", "", false},
		{"plaintext_challenge", "http://127.0.0.1:49601", "plain", false},
		{"unregistered_host", "https://example.invalid", "S256", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := url.Values{"client_id": {ClientID}, "response_type": {"code"}, "scope": {"openid profile email offline_access"}, "redirect_uri": {tc.redirect}, "state": {rand.Text()}, "nonce": {rand.Text()}}
			if tc.method != "" {
				digest := sha256.Sum256([]byte(rand.Text() + rand.Text()))
				q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(digest[:]))
				q.Set("code_challenge_method", tc.method)
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.AuthURL+"?"+q.Encode(), nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal("authorization request failed")
			}
			defer resp.Body.Close()
			if tc.valid {
				if resp.StatusCode != http.StatusOK {
					t.Fatal("valid redirect rejected", resp.StatusCode)
				}
			} else if resp.StatusCode == http.StatusFound {
				u, err := resp.Location()
				if err != nil || u.Query().Get("error") != "invalid_request" || !strings.HasPrefix(u.String(), tc.redirect+"?") || tc.name == "unregistered_host" {
					t.Fatal("invalid grant accepted or redirected")
				}
			} else if resp.StatusCode != http.StatusBadRequest {
				t.Fatal("invalid authorization status", resp.StatusCode)
			}
		})
	}
	t.Run("verified_login", func(t *testing.T) { verifyLogins(t, r) })
	t.Run("direct_grant_disabled", func(t *testing.T) {
		resp, err := client.PostForm(r.TokenURL, url.Values{"client_id": {ClientID}, "grant_type": {"password"}})
		if err != nil {
			t.Fatal("direct grant probe failed")
		}
		defer resp.Body.Close()
		var failure struct {
			Error string `json:"error"`
		}
		if err = json.NewDecoder(resp.Body).Decode(&failure); err != nil || resp.StatusCode != http.StatusBadRequest || failure.Error != "unauthorized_client" {
			t.Fatal("expected unauthorized_client", resp.StatusCode, failure.Error)
		}
	})
}
