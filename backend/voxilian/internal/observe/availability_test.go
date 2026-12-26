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

func TestPolicySnapshots(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(100, 0)
	var down bool
	m := NewAvailability(NewReadiness(), func(context.Context) error {
		if down {
			return errors.New("offline")
		}
		return nil
	}, func() time.Time { return now })
	type policy struct {
		ready, walk bool
		generation  uint64
	}
	sample := func() policy {
		r, w, g := m.Policy()
		return policy{r, w, g}
	}
	if got := sample(); got.ready || got.walk {
		t.Fatal(got)
	}
	check := func(fail bool) policy {
		t.Helper()
		down = fail
		if err := m.Check(ctx); (err != nil) != fail {
			t.Fatal(err)
		}
		return sample()
	}
	start := check(false)
	if !start.ready || !start.walk || check(false) != start {
		t.Fatal("unstable readiness", start)
	}
	grace := check(true)
	if grace.ready || !grace.walk || grace.generation == start.generation || check(true) != grace {
		t.Fatal("outage", grace)
	}
	now = now.Add(time.Minute)
	cutoff := sample()
	if cutoff.ready || cutoff.walk || cutoff.generation != grace.generation || check(true) != cutoff {
		t.Fatal("cutoff", cutoff)
	}
	restored := check(false)
	if !restored.ready || !restored.walk || restored.generation == start.generation {
		t.Fatal("recovery", restored)
	}
	check(true)
	again := check(false)
	if !again.ready || !again.walk || again.generation == restored.generation {
		t.Fatal("missed short outage", again)
	}
	m.Drain()
	if end := sample(); end.ready || end.walk {
		t.Fatal("drain", end)
	}
}
