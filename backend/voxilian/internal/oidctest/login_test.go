package oidctest

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwt"
)

// Keycloak 26.8.3 samples time separately for iat, exp and expires_in.
// All three samples must fall in order within this local exchange.
// Check the actual configured lifetime independently in the realm test.
func validLifetime(requested, iat, exp, received time.Time, remaining int) bool {
	if requested.IsZero() || remaining <= 0 || remaining > 300 || !received.Before(exp) {
		return false
	}
	base := exp.Unix() - 300
	reply := exp.Unix() - int64(remaining)
	return requested.Unix() <= iat.Unix() && iat.Unix() <= base && base <= reply && reply <= received.Unix()
}

func TestRemainingLifetime(t *testing.T) {
	for _, tc := range []struct {
		expires, received int64
		remaining         int
		valid             bool
	}{
		{400, 100, 300, true}, {400, 101, 299, true}, {400, 102, 300, true},
		{400, 100, 299, false}, {400, 103, 296, false}, {400, 101, 301, false},
		{400, 400, 0, false}, {399, 101, 299, false}, {401, 101, 300, true},
		{401, 100, 300, false}, {402, 102, 300, true}, {402, 103, 299, true},
		{402, 102, 299, false}, {400, 400, 300, false},
	} {
		if valid := validLifetime(time.Unix(100, 999999000), time.Unix(100, 0), time.Unix(tc.expires, 0), time.Unix(tc.received, 999999999), tc.remaining); valid != tc.valid {
			t.Errorf("wrong lifetime check %+v", tc)
		}
	}
}

func TestLifetimeMustBelongToExchange(t *testing.T) {
	iat, exp, received := time.Unix(100, 0), time.Unix(400, 0), time.Unix(103, 0)
	for _, start := range []time.Time{{}, time.Unix(101, 0)} {
		if validLifetime(start, iat, exp, received, 299) {
			t.Error("accepted a missing or late request")
		}
	}
	if validLifetime(iat, iat, exp, received, -1) {
		t.Error("negative remaining time")
	}
}

func verifyLogins(t *testing.T, r *Realm) {
	verify := func(t *testing.T, tokens Tokens, operator bool) string {
		t.Helper()
		for _, s := range []string{"openid", "offline_access", "profile", "email"} {
			if !slices.Contains(strings.Fields(tokens.Scope), s) {
				t.Fatalf("missing scope %s", s)
			}
		}
		if tokens.AccessToken == "" || tokens.RefreshToken == "" || tokens.TokenType != "Bearer" {
			t.Fatal("missing token or incorrect type")
		}
		access, err := jwt.Parse([]byte(tokens.AccessToken), jwt.WithKeySet(r.keys(t)), jwt.WithIssuer(r.Issuer), jwt.WithAudience(Audience), jwt.WithRequiredClaim("sub"), jwt.WithRequiredClaim("iat"), jwt.WithRequiredClaim("exp"), jwt.WithClaimValue("azp", ClientID))
		if err != nil {
			t.Fatal("invalid access token")
		}
		sub, _ := access.Subject()
		iat, _ := access.IssuedAt()
		exp, _ := access.Expiration()
		if sub == "" {
			t.Fatal("missing subject")
		}
		if !validLifetime(tokens.requested, iat, exp, tokens.received, tokens.ExpiresIn) {
			t.Fatalf("access timing: issue offset %ds, signed interval %ds, remaining %ds, exchange spans %ds", iat.Unix()-tokens.requested.Unix(), exp.Unix()-iat.Unix(), tokens.ExpiresIn, tokens.received.Unix()-tokens.requested.Unix())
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
