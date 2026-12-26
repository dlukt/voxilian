package oidctest

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwt"
)

func verifyLogins(t *testing.T, r *Realm) {
	verify := func(t *testing.T, tokens Tokens, operator bool) string {
		t.Helper()
		for _, s := range []string{"openid", "offline_access", "profile", "email"} {
			if !slices.Contains(strings.Fields(tokens.Scope), s) {
				t.Fatalf("missing scope %s", s)
			}
		}
		if tokens.AccessToken == "" || tokens.RefreshToken == "" || tokens.ExpiresIn != 300 || tokens.TokenType != "Bearer" {
			t.Fatal("missing token or incorrect lifetime", tokens.ExpiresIn)
		}
		access, err := jwt.Parse([]byte(tokens.AccessToken), jwt.WithKeySet(r.keys(t)), jwt.WithIssuer(r.Issuer), jwt.WithAudience(Audience), jwt.WithRequiredClaim("sub"), jwt.WithRequiredClaim("exp"), jwt.WithClaimValue("azp", ClientID))
		if err != nil {
			t.Fatal("invalid access token")
		}
		sub, _ := access.Subject()
		iat, _ := access.IssuedAt()
		exp, _ := access.Expiration()
		if sub == "" || exp.Sub(iat) != 300*time.Second {
			t.Fatal("access claims")
		}
		raw, _ := access.Field("resource_access")
		resources, _ := raw.(map[string]any)
		api, _ := resources[Audience].(map[string]any)
		roles, _ := api["roles"].([]any)
		if slices.Contains(roles, any("vox-admin")) != operator {
			t.Fatal("operator assignment mismatch", operator)
		}
		return sub
	}
	for _, name := range []string{Player, Operator} {
		t.Run(name, func(t *testing.T) {
			tokens := r.Login(t, name)
			sub := verify(t, tokens, name == Operator)
			if sub != tokens.Subject {
				t.Fatal("ID and access subjects differ")
			}
			if _, err := r.verifyID(r.keys(t), tokens.IDToken, "wrong nonce"); err == nil {
				t.Fatal("accepted wrong nonce")
			}
			if _, err := jwt.Parse([]byte(tokens.IDToken), jwt.WithKeySet(r.keys(t)), jwt.WithIssuer(r.Issuer), jwt.WithAudience(Audience)); err == nil {
				t.Fatal("ID token accepted for API audience")
			}
			fresh := r.Refresh(t, tokens.RefreshToken)
			if next := verify(t, fresh, name == Operator); next != sub || tokens.RefreshToken == fresh.RefreshToken {
				t.Fatal("failed to rotate offline credential")
			}
		})
	}
}

func TestCallbackBindsState(t *testing.T) {
	for _, query := range []string{"code=a", "state=b&code=a", "state=right&state=wrong&code=a", "state=right&code=a&code=b", "state=right&error=access_denied&code=a", "state=right&code=a&iss=other"} {
		q, _ := url.ParseQuery(query)
		if _, ok := authorizationCode(q, "right", "issuer"); ok {
			t.Fatal("accepted", query)
		}
	}
}
