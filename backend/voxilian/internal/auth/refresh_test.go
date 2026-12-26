package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/auth"
	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jwt"
)

type nextRefresh struct {
	wait time.Duration
	fire chan time.Time
}

func (r nextRefresh) advance(at time.Time) { r.fire <- at }

type refreshClock chan nextRefresh

func (c refreshClock) after(d time.Duration) <-chan time.Time {
	r := nextRefresh{d, make(chan time.Time, 1)}
	c <- r
	return r.fire
}
func (c refreshClock) expect(t *testing.T, d time.Duration) nextRefresh {
	t.Helper()
	select {
	case r := <-c:
		if r.wait != d {
			t.Fatalf("next refresh in %s, expected %s", r.wait, d)
		}
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("missing refresh")
	}
	return nextRefresh{}
}

func TestRefreshSigningKeys(t *testing.T) {
	w := newKeyWorld(t)
	pub, err := jwk.PublicKeyOf(w.evil)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := w.set.Key(0)
	alg, _ := key.Algorithm()
	if err = pub.Set(jwk.AlgorithmKey, alg); err != nil {
		t.Fatal(err)
	}
	if err = pub.Set(jwk.KeyIDKey, "next"); err != nil {
		t.Fatal(err)
	}
	newToken := w.sign(t, w.evil, "next", func(t jwt.Token) { _ = t.Set("typ", "Bearer"); _ = t.Set("azp", "game") })
	oldToken := w.access(t, nil)
	var response atomic.Int32
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		switch response.Load() {
		case 0:
			_ = json.NewEncoder(rw).Encode(w.set)
		case 1:
			_ = json.NewEncoder(rw).Encode(map[string]any{"keys": []any{key, pub}})
		case 2:
			_ = json.NewEncoder(rw).Encode(map[string]any{"keys": []any{pub}})
		case 3:
			_, _ = rw.Write([]byte(`{"keys":[]}`))
		default:
			rw.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	clk := w.clock()
	clock := make(refreshClock, 1)
	cfg := w.accessConfig()
	cfg.Clock, cfg.After, cfg.JWKSURL = clk, clock.after, srv.URL
	v, err := auth.NewAccessValidator(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- v.Run(ctx) }()
	ready := clock.expect(t, time.Minute)
	if err = v.Run(ctx); err == nil {
		t.Fatal("multiple refresh owners")
	}
	check := func(raw string, want error) {
		t.Helper()
		if _, err := v.Validate(ctx, raw); !errors.Is(err, want) {
			t.Fatalf("validation error = %v, want %v", err, want)
		}
	}
	check(oldToken, nil)
	for range 40 {
		check(newToken, auth.ErrInvalidToken)
	}
	if requests.Load() != 1 {
		t.Fatal("token-triggered fetch")
	}
	response.Store(1)
	ready.advance(clk.Advance(time.Minute))
	ready = clock.expect(t, time.Minute)
	check(oldToken, nil)
	check(newToken, nil)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 100 {
				if _, err := v.Validate(ctx, newToken); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	response.Store(2)
	ready.advance(clk.Advance(time.Minute))
	ready = clock.expect(t, time.Minute)
	wg.Wait()
	check(oldToken, auth.ErrInvalidToken)
	check(newToken, nil)
	if !v.Ready() || requests.Load() != 3 {
		t.Fatal("rotation", v.Ready(), requests.Load())
	}
	response.Store(3)
	for _, seconds := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
		ready.advance(clk.Advance(ready.wait))
		ready = clock.expect(t, seconds*time.Second)
		response.Store(4)
		check(newToken, nil)
	}
	clk.Advance(w.now.Add(7*time.Minute - time.Nanosecond).Sub(clk.Now()))
	check(newToken, nil)
	clk.Advance(time.Nanosecond)
	check(newToken, auth.ErrKeysUnavailable)
	if v.Ready() {
		t.Fatal("trust outlived stale cutoff")
	}
	response.Store(2)
	ready.advance(clk.Now())
	clock.expect(t, time.Minute)
	if !v.Ready() {
		t.Fatal("did not recover")
	}
	check(newToken, nil)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("did not stop")
	}
}

func TestRefreshCancellationAndBodyLimit(t *testing.T) {
	w := newKeyWorld(t)
	var n atomic.Int32
	fetching, disconnected := make(chan struct{}), make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		switch n.Add(1) {
		case 1:
			_ = json.NewEncoder(rw).Encode(w.set)
		case 2:
			close(fetching)
			select {
			case <-req.Context().Done():
				close(disconnected)
			case <-release:
			}
		default:
			// A valid object followed by excessive JSON whitespace must
			// not turn a truncated response into an accepted snapshot.
			_ = json.NewEncoder(rw).Encode(w.set)
			_, _ = rw.Write(bytes.Repeat([]byte(" "), 1<<20))
		}
	}))
	defer srv.Close()
	defer close(release)
	cfg := w.accessConfig()
	cfg.JWKSURL = srv.URL
	clk := w.clock()
	clock := make(refreshClock, 1)
	cfg.Clock, cfg.After = clk, clock.after
	v, err := auth.NewAccessValidator(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- v.Run(ctx) }()
	clock.expect(t, time.Minute).advance(clk.Advance(time.Minute))
	select {
	case <-fetching:
	case <-time.After(5 * time.Second):
		t.Fatal("no refresh")
	}
	if _, err := v.Validate(t.Context(), w.access(t, nil)); err != nil {
		t.Fatal("read blocked", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("worker leaked")
	}
	select {
	case <-disconnected:
	case <-time.After(time.Second):
		t.Fatal("request leaked")
	}
	if _, err := auth.NewAccessValidator(t.Context(), cfg); err == nil {
		t.Fatal("accepted oversized key set")
	}
}
