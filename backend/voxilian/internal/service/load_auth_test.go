//go:build unix

package service

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// All clients use the same local address. One admission budget covers
// hello, reconnect and renewal. No proxies or server limits are changed.
type loadAuth struct {
	mu   sync.Mutex
	last time.Time
	used int
}

func sleepUntil(ctx context.Context, when time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	delay := time.Until(when)
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *loadAuth) admit(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.used == 16 {
		if err := sleepUntil(ctx, b.last.Add(time.Second)); err != nil {
			return err
		}
	}
	if time.Since(b.last) >= time.Second {
		b.used = 0
	}
	b.used++
	b.last = time.Now()
	return ctx.Err()
}

// One owner per slot. Sign immediately before use so late joiners do
// not spend their token lifetime waiting for early groups to stream.
func (g *loadGroup) credential(ctx context.Context, i int) (string, error) {
	if err := g.auth.admit(ctx); err != nil {
		return "", err
	}
	now := time.Now()
	token, err := g.fixture.signToken(g.actors[i].sub, false, now)
	if err != nil {
		return "", err
	}
	g.expiry[i] = now.Add(fixtureAccessLifetime).Truncate(time.Second)
	g.renewAt[i] = g.expiry[i].Add(-90 * time.Second)
	return token, nil
}

// Renew the oldest first. A private 201, never a successful write
// alone, acknowledges each authorization change. Other roles continue
// sending input during the renewal wave.
func (g *loadGroup) renew(ctx context.Context, end time.Time) (int, error) {
	sent := 0
	for {
		i := 0
		for j, at := range g.renewAt[:g.active] {
			if at.Before(g.renewAt[i]) {
				i = j
			}
		}
		if !g.renewAt[i].Before(end) || !time.Now().Before(end) {
			return sent, nil
		}
		if err := sleepUntil(ctx, g.renewAt[i]); err != nil {
			return sent, err
		}
		c := g.actors[i].client
		before := c.Stats().Reauths
		token, err := g.credential(ctx, i)
		if err != nil {
			return sent, err
		}
		if err = c.Reauth(ctx, token); err != nil {
			return sent, fmt.Errorf("renew slot %d: %w", i, err)
		}
		sent++
		if err = waitLoad(ctx, "reauth", func() bool { return c.Stats().Reauths == before+1 }, c); err != nil {
			return sent, fmt.Errorf("renew slot %d: %w", i, err)
		}
	}
}
