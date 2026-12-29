// The desktop companion owns browser authorization and refresh credentials.
// Its parent process receives an access token through an anonymous pipe.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const clientID = "voxilian-game"

type grant struct {
	code, verifier, redirect, nonce string
}

// The redirect is bound before the browser opens. Invalid callbacks cannot
// consume the pending login, and every exit closes the listener.
func browserCode(ctx context.Context, config oauth2.Config, issuer string, open func(string) error) (grant, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return grant{}, err
	}
	host := ln.Addr().String()
	g := grant{verifier: oauth2.GenerateVerifier(), redirect: "http://" + host, nonce: rand.Text()}
	config.RedirectURL = g.redirect
	state := rand.Text()
	codes := make(chan string, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		q, e := url.ParseQuery(r.URL.RawQuery)
		if e != nil || r.Method != http.MethodGet || r.Host != host || r.URL.Path != "/" ||
			len(q["state"]) != 1 || q.Get("state") != state ||
			(q.Has("iss") && (len(q["iss"]) != 1 || q.Get("iss") != issuer)) ||
			(!q.Has("error") && (len(q["code"]) != 1 || q.Get("code") == "")) {
			http.Error(w, "Invalid login response.", http.StatusBadRequest)
			return
		}
		code := q.Get("code")
		if q.Has("error") {
			code = ""
		}
		select {
		case codes <- code:
			fmt.Fprintln(w, "Return to Voxilian to finish signing in. You may close this tab.")
		default:
			w.WriteHeader(http.StatusGone)
		}
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 4 * time.Second, WriteTimeout: 4 * time.Second, MaxHeaderBytes: 16384, ErrorLog: log.New(io.Discard, "", 0)}
	done := make(chan error, 1)
	go func() { done <- server.Serve(ln) }()
	defer server.Close()
	defer func() {
		end, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(end)
	}()
	auth := config.AuthCodeURL(state, oauth2.S256ChallengeOption(g.verifier), oidc.Nonce(g.nonce), oauth2.SetAuthURLParam("prompt", "login"))
	if err := open(auth); err != nil {
		return grant{}, err
	}
	select {
	case <-ctx.Done():
		return grant{}, ctx.Err()
	case err := <-done:
		return grant{}, err
	case g.code = <-codes:
		if g.code == "" {
			return grant{}, errors.New("sign-in cancelled")
		}
		return g, nil
	}
}
