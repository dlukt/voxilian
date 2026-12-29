package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

const service = "org.voxilian.desktop"

var errIdentity = errors.New("invalid identity")
var errStorage = errors.New("no saved login")

type credential struct{ Refresh, Subject, Nonce string }

type broker struct {
	issuer, endpoint, keyID string
	http                    *http.Client
	config                  oauth2.Config
	verifier                *oidc.IDTokenVerifier
	account                 credential
	access                  string
	expiry                  time.Time
	saved                   bool
}

func newBroker(issuer string) (*broker, error) {
	u, err := url.Parse(issuer)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" ||
		u.Path != "/realms/voxilian" || (u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "127.0.0.1" && u.Port() != "")) {
		return nil, errIdentity
	}
	// All endpoints belong to the configured realm. Neither token headers
	// nor server messages choose the issuer, keys or exchange URL.
	prefix := issuer + "/protocol/openid-connect"
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), client), prefix+"/certs")
	return &broker{issuer: issuer, keyID: issuer, endpoint: prefix, http: client,
		config: oauth2.Config{ClientID: clientID, Endpoint: oauth2.Endpoint{AuthURL: prefix + "/auth", TokenURL: prefix + "/token", AuthStyle: oauth2.AuthStyleInParams},
			Scopes: []string{"openid", "profile", "email", "offline_access"}},
		verifier: oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: clientID, SupportedSigningAlgs: []string{oidc.RS256}})}, nil
}

func (b *broker) login(ctx context.Context, remember bool, open func(string) error) error {
	g, err := browserCode(ctx, b.config, b.issuer, open)
	if err != nil {
		return err
	}
	config := b.config
	config.RedirectURL = g.redirect
	tok, err := config.Exchange(oidc.ClientContext(ctx, b.http), g.code, oauth2.VerifierOption(g.verifier))
	if err != nil {
		return err
	}
	return b.accept(ctx, tok, credential{Nonce: g.nonce}, remember)
}

func (b *broker) accept(ctx context.Context, t *oauth2.Token, old credential, remember bool) error {
	raw, _ := t.Extra("id_token").(string)
	id, err := b.verifier.Verify(ctx, raw)
	if err != nil || id.Subject == "" || len(id.Audience) != 1 || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) {
		return errIdentity
	}
	var claims struct {
		Party string `json:"azp"`
	}
	if id.Claims(&claims) != nil || (claims.Party != "" && claims.Party != clientID) {
		return errIdentity
	}
	if old.Subject == "" {
		if old.Nonce == "" || id.Nonce != old.Nonce {
			return errIdentity
		}
	} else if id.Subject != old.Subject || (id.Nonce != "" && id.Nonce != old.Nonce) {
		return errIdentity
	}
	if t.AccessToken == "" || len(t.AccessToken) > 8192 || !strings.EqualFold(t.TokenType, "Bearer") ||
		t.RefreshToken == "" || !t.Expiry.After(time.Now()) || (id.AccessTokenHash != "" && id.VerifyAccessToken(t.AccessToken) != nil) {
		return errIdentity
	}
	b.account = credential{Refresh: t.RefreshToken, Subject: id.Subject, Nonce: old.Nonce}
	b.access = t.AccessToken
	b.expiry = t.Expiry
	b.saved = false
	if remember {
		data, _ := json.Marshal(b.account)
		b.saved = keyring.Set(service, b.keyID, string(data)) == nil
		if !b.saved {
			_ = keyring.Delete(service, b.keyID)
		}
	}
	return nil
}

func (b *broker) restore(ctx context.Context) error {
	data, err := keyring.Get(service, b.keyID)
	var c credential
	if err != nil || json.Unmarshal([]byte(data), &c) != nil || c.Subject == "" || c.Refresh == "" || c.Nonce == "" {
		return errStorage
	}
	b.account = c
	b.saved = true
	return b.refresh(ctx)
}

func (b *broker) refresh(ctx context.Context) error {
	if b.account.Refresh == "" {
		return errStorage
	}
	source := b.config.TokenSource(oidc.ClientContext(ctx, b.http), &oauth2.Token{RefreshToken: b.account.Refresh})
	tok, err := source.Token()
	if err != nil {
		var response *oauth2.RetrieveError
		if errors.As(err, &response) && response.ErrorCode == "invalid_grant" {
			if b.saved {
				_ = keyring.Delete(service, b.keyID)
			}
			b.saved = false
			b.account = credential{}
			return errIdentity
		}
		return err
	}
	return b.accept(ctx, tok, b.account, b.saved)
}

func (b *broker) signOut(ctx context.Context) error {
	token := b.account.Refresh
	b.account = credential{}
	b.access = ""
	var storeErr error
	if b.saved {
		storeErr = keyring.Delete(service, b.keyID)
	}
	b.saved = false
	if token != "" {
		form := url.Values{"client_id": {clientID}, "token_type_hint": {"refresh_token"}, "token": {token}}
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint+"/revoke", strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := b.http.Do(r)
		if err != nil {
			return err
		}
		resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return errors.New("revocation unavailable")
		}
	}
	return storeErr
}
