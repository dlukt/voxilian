package auth_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/lestrrat-go/jwx/v4/jwt"
)

func (w *keyWorld) accessConfig() auth.AccessConfig {
	return auth.AccessConfig{ValidatorConfig: auth.ValidatorConfig{Issuer: testIssuer, Audience: testAudience, JWKSURL: w.srv.URL, Clock: w.clock()}, ClientID: "game"}
}
func (w *keyWorld) access(t *testing.T, claims map[string]any) string {
	t.Helper()
	return w.valid(t, func(tok jwt.Token) {
		_ = tok.Set("typ", "Bearer")
		_ = tok.Set("azp", "game")
		for k, v := range claims {
			if err := tok.Set(k, v); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestAccessProfile(t *testing.T) {
	w := newKeyWorld(t)
	v, err := auth.NewAccessValidator(t.Context(), w.accessConfig())
	if err != nil {
		t.Fatal(err)
	}
	roles := func(id string, list ...any) map[string]any { return map[string]any{id: map[string]any{"roles": list}} }
	for _, tc := range []struct {
		name   string
		claims map[string]any
		admin  bool
	}{
		{"player", nil, false},
		{"operator", map[string]any{"resource_access": roles(testAudience, "read", "vox-admin")}, true},
		{"wrong client", map[string]any{"resource_access": roles("game", "vox-admin")}, false},
		{"realm", map[string]any{"realm_access": map[string]any{"roles": []string{"vox-admin"}}}, false},
		{"malformed", map[string]any{"resource_access": roles(testAudience, "vox-admin", 4)}, false},
		{"wrong case", map[string]any{"resource_access": roles(testAudience, "VOX-ADMIN")}, false},
	} {
		got, err := v.Validate(t.Context(), w.access(t, tc.claims))
		if err != nil || got.Admin != tc.admin || got.Sub != "hero-sub" {
			t.Fatal(tc.name, got, err)
		}
	}
	for name, token := range map[string]string{
		"missing profile": w.valid(t, nil), "id": w.access(t, map[string]any{"typ": "ID"}), "different client": w.access(t, map[string]any{"azp": "other"}),
		"bad issuer": w.access(t, map[string]any{"iss": "https://other.invalid"}), "wrong audience": w.access(t, map[string]any{"aud": []string{"other"}}),
		"garbage": "not-a-token", "none": "eyJhbGciOiJub25lIn0.e30.",
		"over wire cap":        w.access(t, map[string]any{"pad": strings.Repeat("x", proto.MaxAccessTokenBytes)}),
		"outside compact form": " " + w.access(t, nil),
		"expired":              w.access(t, map[string]any{"exp": w.now}),
		"unsigned":             `{"typ":"Bearer","azp":"game"}`,
	} {
		if _, err := v.Validate(t.Context(), token); !errors.Is(err, auth.ErrInvalidToken) {
			t.Fatal(name, err)
		}
	}
	if n := w.hits.Load(); n != 1 {
		t.Fatal("token-triggered network", n)
	}
}

func TestAccessKeyPolicy(t *testing.T) {
	w := newKeyWorld(t)
	raw, err := json.Marshal(w.set)
	if err != nil {
		t.Fatal(err)
	}
	var keys struct {
		Keys []map[string]any `json:"keys"`
	}
	if err = json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	pub := keys.Keys[0]
	key := func(changes map[string]any) map[string]any {
		x := map[string]any{}
		for k, v := range pub {
			x[k] = v
		}
		for k, v := range changes {
			x[k] = v
		}
		return x
	}
	encryption := key(map[string]any{"use": "enc", "alg": "RSA-OAEP", "kid": "encryption"})
	for _, tc := range []struct {
		name string
		set  []any
		ok   bool
	}{
		{"ordinary with encryption", []any{pub, encryption}, true},
		{"encryption only", []any{encryption}, false},
		{"ambiguous key", []any{pub, key(map[string]any{"use": "sig"})}, false},
		{"empty", []any{}, false}, {"missing id", []any{key(map[string]any{"kid": ""})}, false},
		{"wrong algorithm", []any{key(map[string]any{"alg": "RS512"})}, false},
		{"wrong use", []any{key(map[string]any{"use": "enc"})}, false},
		{"no verify", []any{key(map[string]any{"key_ops": []string{"sign"}})}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(rw).Encode(map[string]any{"keys": tc.set})
			}))
			defer srv.Close()
			c := w.accessConfig()
			c.JWKSURL = srv.URL
			v, err := auth.NewAccessValidator(t.Context(), c)
			if (err == nil) != tc.ok {
				t.Fatal(tc.name, err)
			}
			if tc.ok {
				if _, err = v.Validate(t.Context(), w.access(t, nil)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestAccessEndpointPolicy(t *testing.T) {
	w := newKeyWorld(t)
	for _, url := range []string{"http://login.invalid", "http://localhost:9000", "https://user@issuer.invalid/x", "https://issuer.invalid/#fragment", "relative", "ftp://127.0.0.1"} {
		c := w.accessConfig()
		c.Issuer = url
		if _, err := auth.NewAccessValidator(t.Context(), c); err == nil {
			t.Fatal("accepted untrusted issuer", url)
		}
	}
	c := w.accessConfig()
	c.ClientID = ""
	if _, err := auth.NewAccessValidator(t.Context(), c); err == nil {
		t.Fatal("missing authorized party")
	}
	if n := w.hits.Load(); n != 0 {
		t.Fatal("network before configuration checks")
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { http.Redirect(rw, r, w.srv.URL, http.StatusFound) }))
	defer redirect.Close()
	c = w.accessConfig()
	c.JWKSURL = redirect.URL
	if _, err := auth.NewAccessValidator(t.Context(), c); err == nil || w.hits.Load() != 0 {
		t.Fatal("unexpected redirect", err)
	}
}
