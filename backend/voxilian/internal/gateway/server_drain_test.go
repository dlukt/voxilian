package gateway_test

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/gateway"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
)

type socketCount struct{ active atomic.Int32 }

func (s *socketCount) Socket(up bool) {
	if up {
		s.active.Add(1)
	} else {
		s.active.Add(-1)
	}
}
func (s *socketCount) Frame(bool, uint16, int, uint16) {}

func TestDrainAdmittedFrame(t *testing.T) {
	for _, name := range []string{"graceful", "forced", "forced-late-success"} {
		force := name != "graceful"
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			reg := session.NewRegistry()
			traffic := &socketCount{}
			entered, release, aborted := make(chan struct{}), make(chan struct{}), make(chan struct{})
			resume := sync.OnceFunc(func() { close(release) })
			defer resume()
			var calls, provisions atomic.Int32
			srv := gateway.NewServer(gateway.ServerDeps{
				Registry: reg, Traffic: traffic,
				Validator: auth.ValidatorFunc(func(call context.Context, token string) (auth.Identity, error) {
					if calls.Add(1) == 1 {
						close(entered)
					}
					select {
					case <-call.Done():
						close(aborted)
						if name == "forced-late-success" {
							// A concurrent key lookup can succeed as the request ends.
							return auth.Identity{Sub: "test", ExpiresAt: time.Now().Add(5 * time.Minute)}, nil
						}
						return auth.Identity{}, call.Err()
					case <-release:
						return auth.Identity{Sub: "test", ExpiresAt: time.Now().Add(5 * time.Minute)}, nil
					}
				}),
				Accounts: gateway.AccountProvisionerFunc(func(context.Context, string, *string) (int64, error) { provisions.Add(1); return 1, nil }),
			})
			ts := httptest.NewServer(srv)
			defer ts.Close()
			defer srv.CloseConnections(ctx)
			url := "ws" + strings.TrimPrefix(ts.URL, "http")
			c, _, err := websocket.Dial(ctx, url, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseNow()
			sendHello(t, c, "token", 1, 0)
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			srv.StopAdmission()
			srv.StopAdmission()
			_, resp, err := websocket.Dial(ctx, url, nil)
			if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
				t.Fatal("late upgrade", err, resp)
			}
			short, stop := context.WithTimeout(ctx, time.Millisecond)
			defer stop()
			if err := srv.WaitIdle(short); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("did not join admitted frame", err)
			}
			if !force {
				resume()
				h, _ := readFrame(t, c)
				if h.Opcode != proto.OpcodeWelcome {
					t.Fatal(h)
				}
				if err := srv.WaitIdle(ctx); err != nil || reg.Len() != 1 || traffic.active.Load() != 1 {
					t.Fatal("closed before retirement", err)
				}
				sendReauth(t, c, "late", 2)
			}
			if err := srv.CloseConnections(ctx); err != nil {
				t.Fatal(err)
			}
			if err := srv.WaitIdle(ctx); err != nil {
				t.Fatal(err)
			}
			readClosed(t, c)
			if force {
				select {
				case <-aborted:
				default:
					t.Fatal("handler did not observe cancellation")
				}
			}
			if (force && provisions.Load() != 0) || (!force && provisions.Load() != 1) {
				t.Fatalf("unexpected provisioning calls: %d", provisions.Load())
			}
			if traffic.active.Load() != 0 || reg.Len() != 0 || calls.Load() != 1 {
				t.Fatal("join", traffic.active.Load(), reg.Len(), calls.Load())
			}
		})
	}
}

type blockedUpgrade struct {
	http.ResponseWriter
	entered, release chan struct{}
}

func (w blockedUpgrade) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	close(w.entered)
	<-w.release
	return w.ResponseWriter.(http.Hijacker).Hijack()
}

func TestDrainUpgradeInFlight(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	reg := session.NewRegistry()
	srv := gateway.NewServer(gateway.ServerDeps{Registry: reg})
	entered, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { srv.ServeHTTP(blockedUpgrade{w, entered, release}, r) }))
	defer ts.Close()
	defer srv.CloseConnections(ctx)
	defer resume()
	result := make(chan *websocket.Conn, 1)
	go func() {
		c, _, _ := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), nil)
		result <- c
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	srv.StopAdmission()
	short, stop := context.WithTimeout(ctx, time.Millisecond)
	defer stop()
	if err := srv.WaitIdle(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	resume()
	if err := srv.WaitIdle(ctx); err != nil || reg.Len() != 1 {
		t.Fatal("lost in-flight upgrade", err, reg.Len())
	}
	c := <-result
	if c == nil {
		t.Fatal("dial failed")
	}
	defer c.CloseNow()
	// Registry removal must not make a hijacked socket unreachable.
	reg.Remove(reg.IDs()[0])
	if err := srv.CloseConnections(ctx); err != nil {
		t.Fatal(err)
	}
	readClosed(t, c)
}

func TestDrainRetainsDisconnectedSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	reg := session.NewRegistry()
	p, _ := gateway.NewPresenceRegistry(gateway.RateLimitPolicy{MovePerSec: 10, IntentPerSec: 10})
	re, _ := gateway.NewSessionReaper(reg, p, gateway.WorldExitFunc(func(context.Context, session.ID, int64, int64) error { return nil }))
	live, err := gateway.NewTransportLiveness(p, reg, re, time.Now, gateway.ProdTickerFactory)
	if err != nil {
		t.Fatal(err)
	}
	traffic := &socketCount{}
	srv := gateway.NewServer(gateway.ServerDeps{Registry: reg, Liveness: live, Traffic: traffic})
	ts := httptest.NewServer(srv)
	defer ts.Close()
	defer srv.CloseConnections(ctx)
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if err := srv.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
	c.CloseNow()
	for traffic.active.Load() != 0 {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	if reg.Len() != 1 {
		t.Fatal("late disconnect bypassed shutdown reaper")
	}
	if err := re.ReapAll(ctx); err != nil || reg.Len() != 0 {
		t.Fatal(err)
	}
}
