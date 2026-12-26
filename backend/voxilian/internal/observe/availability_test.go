package observe

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestAvailabilityAndGrace(t *testing.T) {
	r := NewReadiness()
	h := New(r).Handler()
	now := time.Unix(100, 0)
	var down bool
	pg := func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded PG check")
		}
		if down {
			return errors.New("offline")
		}
		return nil
	}
	m := NewAvailability(r, pg, func() time.Time { return now })
	ctx := t.Context()
	verify := func(ready, movement bool) {
		t.Helper()
		if m.Ready() != ready || r.Ready() != ready || m.AllowMovement() != movement {
			t.Fatal(m.Ready(), r.Ready(), m.AllowMovement())
		}
		if (get(t, h, "/readyz").Code == http.StatusOK) != ready || get(t, h, "/healthz").Code != http.StatusOK {
			t.Fatal("health mismatch")
		}
	}
	verify(false, false)
	if err := m.Check(ctx); err != nil {
		t.Fatal(err)
	}
	verify(true, true)
	down = true
	if err := m.Check(ctx); err == nil {
		t.Fatal("lost outage")
	}
	verify(false, true)
	now = now.Add(60*time.Second - time.Nanosecond)
	if err := m.Check(ctx); err == nil {
		t.Fatal("lost outage")
	}
	verify(false, true)
	now = now.Add(time.Nanosecond)
	verify(false, false)
	down = false
	if err := m.Check(ctx); err != nil {
		t.Fatal(err)
	}
	verify(true, true)
	down = true
	if err := m.Check(ctx); err == nil {
		t.Fatal("lost second outage")
	}
	verify(false, true)
	m.Drain()
	down = false
	if err := m.Check(ctx); err == nil {
		t.Fatal("reopened during drain")
	}
	verify(false, false)
}

func TestDrainWinsOverInFlightProbe(t *testing.T) {
	r := NewReadiness()
	started, release := make(chan struct{}), make(chan struct{})
	m := NewAvailability(r, func(ctx context.Context) error { close(started); <-release; return nil }, time.Now)
	done := make(chan error, 1)
	go func() { done <- m.Check(t.Context()) }()
	<-started
	m.Drain()
	close(release)
	if err := <-done; err == nil || m.Ready() || m.AllowMovement() || r.Ready() {
		t.Fatal(err)
	}
}

func TestAvailabilityProbeLifecycle(t *testing.T) {
	r := NewReadiness()
	checked := make(chan bool, 1)
	m := NewAvailability(r, func(ctx context.Context) error {
		select {
		case checked <- true:
		default:
		}
		return nil
	}, time.Now)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	select {
	case <-checked:
	case <-time.After(3 * time.Second):
		t.Fatal("monitor didn't run")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("monitor didn't stop")
	}
	if m.Ready() || m.AllowMovement() {
		t.Fatal("admission after shutdown")
	}
}

func TestOutOfOrderProbeAndUnreadyStartup(t *testing.T) {
	r := NewReadiness()
	start, done := make(chan struct{}), make(chan struct{})
	offline := errors.New("offline")
	first := true
	check := func(ctx context.Context) error {
		if first {
			first = false
			close(start)
			<-done
			return nil
		}
		return offline
	}
	m := NewAvailability(r, check, time.Now)
	late := make(chan error, 1)
	go func() { late <- m.Check(t.Context()) }()
	<-start
	if err := m.Check(t.Context()); !errors.Is(err, offline) {
		t.Fatal(err)
	}
	close(done)
	if err := <-late; err == nil || m.Ready() || m.AllowMovement() {
		t.Fatal(err)
	}
}
