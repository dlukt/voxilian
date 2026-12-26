package gateway

import (
	"context"
	"sync"
)

// An admitted upgrade counts as work until the registry entry and all
// teardown hooks are installed. The socket lifetime lasts longer, even
// if retirement has already removed the registry entry.
type serverDrain struct {
	mu            sync.Mutex
	sealed        bool
	work, sockets sync.WaitGroup
	idle, closed  chan struct{}
	transport     context.Context
	abort         context.CancelFunc
}

func newServerDrain() *serverDrain {
	ctx, cancel := context.WithCancel(context.Background())
	return &serverDrain{idle: make(chan struct{}), closed: make(chan struct{}), transport: ctx, abort: cancel}
}

func (d *serverDrain) admit(upgrade bool) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sealed {
		return false
	}
	d.work.Add(1)
	if upgrade {
		d.sockets.Add(1)
	}
	return true
}

// StopAdmission seals both upgrades and dispatch, including disconnects.
// From the cutoff onward SessionReaper.ReapAll owns retained bindings.
func (s *Server) StopAdmission() {
	d := s.drain
	d.mu.Lock()
	if d.sealed {
		d.mu.Unlock()
		return
	}
	d.sealed = true
	d.mu.Unlock()
	// After the sealed transition neither count can increase. Only one
	// joiner per barrier, even on repeated timed-out attempts.
	go func() {
		s.Close()
		d.work.Wait()
		close(d.idle)
	}()
	go func() {
		d.sockets.Wait()
		close(d.closed)
	}()
}

// WaitIdle is the barrier before quiescing the world. It does not wait
// for idle readers. Those will be interrupted after durable retirement.
func (s *Server) WaitIdle(ctx context.Context) error {
	s.StopAdmission()
	select {
	case <-s.drain.idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// CloseConnections interrupts all upgraded connections, including those
// no longer indexed by the registry. On timeout cancellation still runs.
// Join both handlers and writer pumps before reporting completion.
func (s *Server) CloseConnections(ctx context.Context) error {
	s.StopAdmission()
	s.drain.abort()
	select {
	case <-s.drain.closed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
