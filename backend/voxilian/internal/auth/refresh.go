package auth

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// ErrKeysUnavailable distinguishes an unavailable verifier from an
// invalid user token. Never extend a session deadline on either error.
var ErrKeysUnavailable = errors.New("auth: verification keys unavailable")

const (
	refreshInterval = time.Minute
	maxKeyAge       = 5 * time.Minute
	maxBackoff      = 30 * time.Second
)

type signingSnapshot struct {
	validator *JWKSValidator
	fetched   time.Time
}

func (v *AccessValidator) usable(s *signingSnapshot) bool {
	if s == nil {
		return false
	}
	age := v.cfg.Clock.Now().Sub(s.fetched)
	return age >= 0 && age < maxKeyAge
}

// Ready covers authentication only. An IdP outage never changes world
// simulation, persistence or already-issued session deadlines.
func (v *AccessValidator) Ready() bool { return v.usable(v.current.Load()) }

// Run supervises the trust cache. There is one timer and at most one
// in-flight refresh. Only a complete, usable key set resets freshness.
// Shutdown cancels both the refresh timer wait and the HTTP operation.
func (v *AccessValidator) Run(ctx context.Context) error {
	if !v.running.CompareAndSwap(false, true) {
		return errors.New("auth: JWKS refresh already running")
	}
	defer v.running.Store(false)
	delay := max(0, v.current.Load().fetched.Add(refreshInterval).Sub(v.cfg.Clock.Now()))
	retry := time.Second
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return nil
		case <-v.cfg.After(delay):
		}
		fresh, err := fetchAccessKeys(ctx, v.cfg)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			// Network/library errors can carry URLs and remote response text.
			slog.Warn("auth: signing key refresh failed", "retry_in", retry, "usable", v.Ready())
			delay = retry
			retry = min(retry*2, maxBackoff)
			continue
		}
		v.current.Store(&signingSnapshot{fresh, v.cfg.Clock.Now()})
		retry, delay = time.Second, refreshInterval
	}
	return nil
}
