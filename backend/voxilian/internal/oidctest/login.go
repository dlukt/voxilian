package oidctest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jwt"
)

// Tokens never leave this test process except for the access token
// sent to a test game server and refresh credential sent to its issuer.
type Tokens struct {
	requested, received time.Time
	AccessToken         string `json:"access_token"`
	RefreshToken        string `json:"refresh_token"`
	IDToken             string `json:"id_token"`
	Scope               string `json:"scope"`
	TokenType           string `json:"token_type"`
	ExpiresIn           int    `json:"expires_in"`
	Subject             string `json:"-"`
}

func authorizationCode(q url.Values, state, issuer string) (string, bool) {
	if q.Has("error") || len(q["state"]) != 1 || state == "" || q.Get("state") != state || len(q["code"]) != 1 || q.Get("code") == "" {
		return "", false
	}
	if q.Has("iss") && (len(q["iss"]) != 1 || q.Get("iss") != issuer) {
		return "", false
	}
	return q.Get("code"), true
}

// Only the pinned container's default login form is automated. Reject
// changes to its origin, realm or path before posting test credentials.
var loginAction = regexp.MustCompile(`<form\b[^>]*\bid="kc-form-login"[^>]*\baction="([^"]+)"`)

func (r *Realm) Login(t *testing.T, name string) Tokens {
	t.Helper()
	secret, ok := r.credentials[name]
	if !ok {
		t.Fatal("unknown fixture user")
	}
	state, nonce := rand.Text(), rand.Text()
	verifier := rand.Text() + rand.Text()
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	code := make(chan string, 1)
	callback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		q, err := url.ParseQuery(req.URL.RawQuery)
		c, ok := authorizationCode(q, state, r.Issuer)
		if err != nil || !ok || req.Method != http.MethodGet || req.URL.Path != "/" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case code <- c:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusConflict)
		}
	}))
	defer callback.Close()
	browser := r.browser(t)
	query := url.Values{"client_id": {ClientID}, "response_type": {"code"}, "scope": {"openid profile email offline_access"}, "redirect_uri": {callback.URL}, "state": {state}, "nonce": {nonce}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	page, err := browser.Get(r.AuthURL + "?" + query.Encode())
	if err != nil {
		t.Fatal("login page unavailable")
	}
	body, err := io.ReadAll(io.LimitReader(page.Body, 1<<20))
	page.Body.Close()
	if err != nil || page.StatusCode != http.StatusOK {
		t.Fatal("login page", page.StatusCode)
	}
	action := loginAction.FindSubmatch(body)
	if len(action) != 2 {
		t.Fatal("expected Keycloak login form")
	}
	target, err := url.Parse(html.UnescapeString(string(action[1])))
	if err != nil || target.User != nil || target.Fragment != "" || target.Scheme+"://"+target.Host+target.EscapedPath() != r.Issuer+"/login-actions/authenticate" {
		t.Fatal("unexpected login form target")
	}
	response, err := browser.PostForm(target.String(), url.Values{"username": {name}, "password": {secret}})
	if err != nil {
		t.Fatal("fixture login unavailable")
	}
	response.Body.Close()
	location, err := response.Location()
	if err != nil || response.StatusCode != http.StatusFound || location.User != nil || location.Fragment != "" || location.Scheme+"://"+location.Host != callback.URL || location.EscapedPath() != "" && location.EscapedPath() != "/" {
		t.Fatal("unexpected authentication response", response.StatusCode)
	}
	result, err := browser.Get(location.String())
	if err != nil {
		t.Fatal("loopback unavailable")
	}
	result.Body.Close()
	if result.StatusCode != http.StatusNoContent {
		t.Fatal("invalid authorization callback")
	}
	var authCode string
	select {
	case authCode = <-code:
	default:
		t.Fatal("missing callback")
	}
	tokens := r.token(t, url.Values{"client_id": {ClientID}, "grant_type": {"authorization_code"}, "code": {authCode}, "code_verifier": {verifier}, "redirect_uri": {callback.URL}})
	tokens.Subject, err = r.verifyID(r.keys(t), tokens.IDToken, nonce)
	if err != nil {
		t.Fatal("invalid ID token")
	}
	return tokens
}

func (r *Realm) Refresh(t *testing.T, credential string) Tokens {
	t.Helper()
	return r.token(t, url.Values{"grant_type": {"refresh_token"}, "client_id": {ClientID}, "refresh_token": {credential}})
}

func (r *Realm) token(t *testing.T, form url.Values) Tokens {
	t.Helper()
	browser := r.browser(t)
	requested := time.Now()
	res, err := browser.PostForm(r.TokenURL, form)
	if err != nil {
		t.Fatal("token endpoint unavailable")
	}
	defer res.Body.Close()
	var tokens Tokens
	decoder := json.NewDecoder(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		var failure struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		_ = decoder.Decode(&failure)
		// Report only a classification. A provider response could include
		// token material, codes, client state or a URL.
		detail := "other"
		for _, label := range []string{"offline", "redirect", "verifier", "code", "scope", "session", "client", "expired", "pkce"} {
			if strings.Contains(strings.ToLower(failure.Description), label) {
				detail = label
				break
			}
		}
		t.Fatal("token exchange failed", res.StatusCode, failure.Error, detail)
	}
	if decoder.Decode(&tokens) != nil {
		t.Fatal("invalid token response")
	}
	tokens.requested, tokens.received = requested, time.Now()
	return tokens
}
func (r *Realm) keys(t *testing.T) jwk.Set {
	t.Helper()
	res, err := r.browser(t).Get(r.JWKSURL)
	if err != nil {
		t.Fatal("JWKS unavailable")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatal("JWKS response", res.StatusCode)
	}
	keys, err := jwk.Parse(b)
	if err != nil {
		t.Fatal("invalid JWKS")
	}
	return keys
}

func (r *Realm) verifyID(keys jwk.Set, raw, nonce string) (string, error) {
	token, err := jwt.Parse([]byte(raw), jwt.WithKeySet(keys), jwt.WithIssuer(r.Issuer), jwt.WithAudience(ClientID), jwt.WithRequiredClaim("sub"), jwt.WithRequiredClaim("iat"), jwt.WithRequiredClaim("exp"), jwt.WithClaimValue("nonce", nonce))
	if err != nil {
		return "", err
	}
	sub, _ := token.Subject()
	audiences, _ := token.Audience()
	azp, present := token.Field("azp")
	if nonce == "" || strings.TrimSpace(sub) == "" || len(audiences) != 1 || present && azp != ClientID {
		return "", errors.New("invalid ID token claims")
	}
	return sub, nil
}
