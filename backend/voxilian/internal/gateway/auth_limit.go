package gateway

import (
	"container/list"
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/proto"
)

const (
	authPeerLimit      = 16384
	authPeerRate       = 24
	authConnectionRate = 4
	authIdle           = time.Minute
)

type authPeer struct {
	ip    netip.Addr
	limit tokenBucket
}

type authLimiter struct {
	trusted []netip.Prefix
	mu      sync.Mutex
	peers   map[netip.Addr]*list.Element
	order   list.List
}

func newAuthLimiter(trusted []netip.Prefix) *authLimiter {
	return &authLimiter{trusted: slices.Clone(trusted), peers: make(map[netip.Addr]*list.Element)}
}

// Require a single overwritten IP from explicit proxy peers. A direct
// client has no influence over its key through any forwarding header.
func (l *authLimiter) source(r *http.Request) netip.Addr {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	ip := peer.Addr().Unmap().WithZone("")
	for _, trusted := range l.trusted {
		if !trusted.Contains(ip) {
			continue
		}
		headers := r.Header.Values("X-Real-IP")
		if len(headers) != 1 {
			return netip.Addr{}
		}
		forwarded, err := netip.ParseAddr(headers[0])
		if err != nil || forwarded.Zone() != "" {
			return netip.Addr{}
		}
		return forwarded.Unmap()
	}
	return ip
}

// The single connection reader owns its first bucket. No shared lock
// spans verification, provider I/O or any account operation.
func (l *authLimiter) connection(r *http.Request, at time.Time) func(time.Time) bool {
	ip := l.source(r)
	local := newTokenBucket(authConnectionRate, at)
	return func(now time.Time) bool { return local.allow(now) && l.allow(ip, now) }
}

// At capacity only an idle peer can be replaced. One lookup and at
// most one eviction per attempt, even under constant address churn.
func (l *authLimiter) allow(ip netip.Addr, now time.Time) bool {
	if !ip.IsValid() {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if elem := l.peers[ip]; elem != nil {
		l.order.MoveToBack(elem)
		return elem.Value.(*authPeer).limit.allow(now)
	}
	if len(l.peers) >= authPeerLimit {
		first := l.order.Front()
		peer := first.Value.(*authPeer)
		if now.Sub(peer.limit.last) < authIdle {
			return false
		}
		delete(l.peers, peer.ip)
		l.order.Remove(first)
	}
	peer := &authPeer{ip: ip, limit: newTokenBucket(authPeerRate, now)}
	l.peers[ip] = l.order.PushBack(peer)
	return peer.limit.allow(now)
}

func (s *Server) verifyAccess(ctx context.Context, ca *connAuth, raw string) (auth.Identity, error) {
	if err := ctx.Err(); err != nil {
		return auth.Identity{}, err
	}
	if ca.allowVerification == nil || !ca.allowVerification(s.now()) {
		return auth.Identity{}, &ClientError{Code: proto.ErrorCodeRateLimited, Message: "authentication rate limited"}
	}
	id, err := s.validator.Validate(ctx, raw)
	// A forced shutdown may race either outcome, including a successful
	// key lookup. Do not start provisioning or replace a session's grants.
	if canceled := ctx.Err(); canceled != nil {
		return auth.Identity{}, canceled
	}
	if errors.Is(err, auth.ErrKeysUnavailable) {
		return auth.Identity{}, &ClientError{Code: proto.ErrorCodeRetry, Message: "authentication temporarily unavailable"}
	}
	if err != nil {
		return auth.Identity{}, &ClientError{Code: proto.ErrorCodeSessionExpired, Message: "authentication failed"}
	}
	return id, nil
}
