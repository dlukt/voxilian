package loadtest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestLoadClientOnlyLoopback(t *testing.T) {
	for _, addr := range []string{"localhost:80", "127.0.0.1:0", "203.0.113.1:80", "0.0.0.0:80", "[::]:80", "127.0.0.1:80@other:80", "127.0.0.1:80/path"} {
		if _, err := endpoint(addr); err == nil {
			t.Error("allowed", addr)
		}
	}
	for _, addr := range []string{"127.0.0.1:4010", "[::1]:4509"} {
		if url, err := endpoint(addr); err != nil || url != "ws://"+addr+"/ws" {
			t.Error(addr, url, err)
		}
	}
	var redirects atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { redirects.Add(1); w.WriteHeader(403) }))
	defer target.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer origin.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err := Connect(ctx, origin.Listener.Addr().String(), Profile{Name: "Wren"}, "sentinel")
	if err == nil || redirects.Load() != 0 || strings.Contains(err.Error(), "sentinel") {
		t.Fatal("redirect or credential leak")
	}
}

func TestLoadClientAbortedHandshake(t *testing.T) {
	for _, cancelJoin := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		received := make(chan struct{})
		released := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			if _, _, err = c.Read(ctx); err != nil {
				return
			}
			close(received)
			if !cancelJoin {
				_ = c.Write(ctx, websocket.MessageBinary, []byte{1})
			}
			_, _, _ = c.Read(ctx)
			close(released)
		}))
		defer server.Close()
		defer cancel()
		result := make(chan error, 1)
		life, stop := context.WithCancel(ctx)
		defer stop()
		go func() {
			_, err := Connect(life, server.Listener.Addr().String(), Profile{Name: "Wren"}, "sentinel")
			result <- err
		}()
		select {
		case <-received:
		case <-ctx.Done():
			t.Fatal("no hello")
		}
		if cancelJoin {
			stop()
		}
		select {
		case err := <-result:
			if err == nil || cancelJoin && !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "sentinel") {
				t.Fatal("unobserved handshake failure")
			}
		case <-ctx.Done():
			t.Fatal("stuck connect")
		}
		select {
		case <-released:
		case <-ctx.Done():
			t.Fatal("socket still open")
		}
	}
}

func TestLoadClientDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err := Connect(ctx, server.Listener.Addr().String(), Profile{Name: "Wren"}, "sentinel")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
