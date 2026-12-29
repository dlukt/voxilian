package main

import (
	"context"
	"errors"
	"golang.org/x/oauth2"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBrowserCallback(t *testing.T) {
	config := oauth2.Config{ClientID: clientID, Endpoint: oauth2.Endpoint{AuthURL: "https://example.invalid/auth"}}
	var last url.Values
	for range 2 {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		var target string
		c, err := browserCode(ctx, config, "https://example.invalid", func(raw string) error {
			u, err := url.Parse(raw)
			if err != nil {
				return err
			}
			q := u.Query()
			target = q.Get("redirect_uri")
			if !strings.HasPrefix(target, "http://127.0.0.1:") || q.Get("code_challenge_method") != "S256" || q.Get("client_id") != clientID {
				return errors.New("bad request parameters")
			}
			for _, k := range []string{"state", "nonce", "code_challenge"} {
				if q.Get(k) == "" || q.Get(k) == last.Get(k) {
					return errors.New("missing or repeated randomness")
				}
			}
			last = q
			for _, bad := range []string{"wrong", q.Get("state") + "&state=second", q.Get("state") + "&iss=https%3A%2F%2Fexample.net"} {
				r, e := http.Get(target + "/?code=test&state=" + bad)
				if e != nil {
					return e
				}
				r.Body.Close()
				if r.StatusCode != 400 {
					return errors.New("bad state or issuer was accepted")
				}
			}
			r, e := http.Get(target + "/?code=approved&state=" + q.Get("state"))
			if e != nil {
				return e
			}
			r.Body.Close()
			if r.StatusCode != 200 {
				return errors.New("callback failed")
			}
			return nil
		})
		cancel()
		if err != nil || c.redirect != target || c.code != "approved" || c.nonce != last.Get("nonce") || oauth2.S256ChallengeFromVerifier(c.verifier) != last.Get("code_challenge") {
			t.Fatal("login or redirect failed", err)
		}
		if r, e := http.Get(target); e == nil {
			r.Body.Close()
			t.Fatal("listener still open")
		}
	}
}

func TestBrowserCancelAndTimeout(t *testing.T) {
	for _, duration := range []time.Duration{time.Second, 20 * time.Millisecond} {
		ctx, cancel := context.WithTimeout(t.Context(), duration)
		_, err := browserCode(ctx, oauth2.Config{}, "", func(raw string) error {
			if duration == time.Second {
				cancel()
			}
			return nil
		})
		cancel()
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected abort, got %v", err)
		}
	}
}
