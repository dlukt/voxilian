package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/auth"
)

func TestAuthenticationCanceledDuringVerification(t *testing.T) {
	for _, result := range []error{context.Canceled, auth.ErrKeysUnavailable, nil} {
		ctx, cancel := context.WithCancel(t.Context())
		s := NewServer(ServerDeps{Validator: auth.ValidatorFunc(func(context.Context, string) (auth.Identity, error) {
			cancel()
			return auth.Identity{Sub: "late"}, result
		})})
		ca := &connAuth{allowVerification: func(time.Time) bool { return true }}
		id, err := s.verifyAccess(ctx, ca, "token")
		cancel()
		s.Close()
		if !errors.Is(err, context.Canceled) || id.Sub != "" {
			t.Fatalf("validator returned %v, got %v, %v", result, id, err)
		}
	}
}

func TestAuthenticationPeerBudget(t *testing.T) {
	trusted := netip.MustParsePrefix("192.0.2.0/24")
	limits := newAuthLimiter([]netip.Prefix{trusted})
	connect := func(addr string, headers ...string) func(time.Time) bool {
		r := httptest.NewRequest("GET", "http://game.example/ws", nil)
		r.RemoteAddr = addr
		for _, v := range headers {
			r.Header.Add("X-Real-IP", v)
		}
		return limits.connection(r, worldRuntimeBase)
	}
	for _, headers := range [][]string{nil, {"invalid"}, {"1.2.3.4, 5.6.7.8"}, {"1.2.3.4", "5.6.7.8"}, {"1.2.3.4:80"}} {
		if connect("192.0.2.1:42", headers...)(worldRuntimeBase) {
			t.Fatal("untrusted proxy source", headers)
		}
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := range 96 {
		wg.Go(func() {
			// Alternate equivalent address forms across changing ports,
			// forged headers and the trusted proxy.
			a := fmt.Sprintf("198.51.100.1:%d", 1000+i)
			ip := fmt.Sprintf("198.51.100.%d", i+2)
			switch i % 3 {
			case 1:
				a = "[::ffff:198.51.100.1]:1234"
			case 2:
				a, ip = "192.0.2.1:8080", "198.51.100.1"
			}
			if connect(a, ip)(worldRuntimeBase) {
				successes.Add(1)
			}
		})
	}
	wg.Wait()
	if successes.Load() != 24 {
		t.Fatal(successes.Load())
	}
	if !connect("192.0.2.2:8080", "198.51.100.2")(worldRuntimeBase) {
		t.Fatal("proxy collapsed distinct peers")
	}
}

func TestAuthLimiterBounded(t *testing.T) {
	limits := newAuthLimiter(nil)
	for i := range authPeerLimit {
		ip := netip.AddrFrom4([4]byte{192, 0, byte(i >> 8), byte(i)})
		if !limits.allow(ip, worldRuntimeBase) {
			t.Fatal(i)
		}
	}
	extra := netip.MustParseAddr("203.0.113.1")
	if limits.allow(extra, worldRuntimeBase.Add(time.Minute-time.Nanosecond)) {
		t.Fatal("evicted active bucket")
	}
	if !limits.allow(extra, worldRuntimeBase.Add(time.Minute)) {
		t.Fatal("idle slot not reclaimed")
	}
	if len(limits.peers) > authPeerLimit || limits.order.Len() != len(limits.peers) {
		t.Fatal("lost memory bound")
	}
}
