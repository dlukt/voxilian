package observe

import (
	"strings"
	"testing"
	"time"
)

func TestOwnerHeartbeatAndMetrics(t *testing.T) {
	ready := NewReadiness()
	s := New(ready)
	m := s.WatchOwner(50 * time.Millisecond)
	var age time.Duration
	m.age = func() time.Duration { return age }
	check := func(live, admit int) {
		t.Helper()
		if got := get(t, s.Handler(), "/healthz").Code; got != live {
			t.Fatal(got, live)
		}
		if got := get(t, s.Handler(), "/readyz").Code; got != admit {
			t.Fatal(got, admit)
		}
	}
	check(200, 503)
	ready.SetReady()
	m.OwnerPulse(5*time.Millisecond, false)
	age = 5*time.Second - time.Nanosecond
	check(200, 200)
	age++
	check(503, 503)
	ready.SetNotReady()
	m.OwnerPulse(0, true)
	check(200, 503)
	ready.SetReady()
	m.OwnerPulse(51*time.Millisecond, false)
	check(200, 200)
	m.OwnerAdmission("accepted", 1)
	m.OwnerAdmission("full", 256)
	m.OwnerAdmission("never-record-user", 12)
	body := get(t, s.Handler(), "/metrics").Body.String()
	for _, want := range []string{"voxilian_tick_work_seconds_count 2", "voxilian_tick_overruns_total 1", "voxilian_tick_held_total 1", `voxilian_sim_ingress_total{outcome="full"} 1`, "voxilian_sim_ingress_depth_count 2"} {
		if !strings.Contains(body, want) {
			t.Error("missing", want)
		}
	}
	if strings.Contains(body, "never-record-user") {
		t.Fatal("unbounded label")
	}
	if strings.Contains(get(t, New(NewReadiness()).Handler(), "/metrics").Body.String(), "voxilian_tick_work") {
		t.Fatal("registry leaked")
	}
}
