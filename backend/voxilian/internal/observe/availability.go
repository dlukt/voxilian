package observe

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Availability starts after migrations, content and the world have
// been verified. Probes run off the simulation owner. A failed probe
// closes critical admission immediately and starts one movement grace
// window per outage. It never changes process liveness.
type Availability struct {
	readiness  *Readiness
	ping       func(context.Context) error
	now        func() time.Time
	mu         sync.Mutex
	draining   bool
	probe      uint64
	graceUntil atomic.Pointer[time.Time]
}

var errDraining = errors.New("observe: readiness check superseded or draining")

func NewAvailability(readiness *Readiness, ping func(context.Context) error, now func() time.Time) *Availability {
	readiness.SetNotReady()
	return &Availability{readiness: readiness, ping: ping, now: now}
}

func (m *Availability) Ready() bool { return m.readiness.Ready() }

func (m *Availability) AllowMovement() bool {
	if m.Ready() {
		return true
	}
	until := m.graceUntil.Load()
	return until != nil && m.now().Before(*until)
}

// Check performs no I/O while holding the state lock. A late successful
// check cannot undo a drain or a more recent failure.
func (m *Availability) Check(ctx context.Context) error {
	m.mu.Lock()
	if m.draining {
		m.mu.Unlock()
		return errDraining
	}
	m.probe++
	n := m.probe
	m.mu.Unlock()
	probe, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	err := m.ping(probe)
	if err == nil {
		err = probe.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.draining || n != m.probe {
		return errDraining
	}
	if err != nil {
		if m.Ready() {
			until := m.now().Add(time.Minute)
			m.graceUntil.Store(&until)
		}
		m.readiness.SetNotReady()
		return err
	}
	m.readiness.SetReady()
	m.graceUntil.Store(nil)
	return nil
}

// Drain is terminal. Interrupted payments still deliver completions
// and previously admitted dirty state can still be flushed.
func (m *Availability) Drain() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.draining = true
	m.graceUntil.Store(nil)
	m.readiness.SetNotReady()
}

func (m *Availability) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	defer m.Drain()
	for ctx.Err() == nil {
		if errors.Is(m.Check(ctx), errDraining) {
			m.mu.Lock()
			draining := m.draining
			m.mu.Unlock()
			if draining {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
