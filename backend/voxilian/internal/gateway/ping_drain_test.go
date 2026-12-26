package gateway

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/world"
)

type blockedPong struct {
	session.Connection
	started chan struct{}
	closed  bool
}

func (p *blockedPong) Ping(ctx context.Context) error {
	close(p.started)
	<-ctx.Done()
	return ctx.Err()
}
func (p *blockedPong) CloseNow() error { p.closed = true; return nil }

func TestDrainStalledPing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		live, r, presence, timers := closedLiveness(t)
		p := &blockedPong{started: make(chan struct{})}
		sid := r.Create(p)
		if _, err := presence.Activate(sid, 42, 1, world.CellCoord{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		s := NewServer(ServerDeps{Registry: r, Liveness: live})
		stop := live.StartPinger(sid, p)
		defer stop()
		timers.last(HeartbeatPingInterval).pulse()
		<-p.started
		deadline, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := s.WaitIdle(deadline); err != nil {
			t.Fatal("blocked on Pong", err)
		}
		if p.closed || r.Len() != 1 || presence.Len() != 1 {
			t.Fatal("intentional cancellation disconnected a healthy player")
		}
	})
}
