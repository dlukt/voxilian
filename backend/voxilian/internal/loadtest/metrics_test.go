package loadtest_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/observe"
	"github.com/dlukt/voxilian/internal/store"
)

type registry struct {
	*observe.Server
	owner *observe.LoopMetrics
	depth int
	drops uint64
}

func fresh(t *testing.T) *registry {
	r := &registry{Server: observe.New(observe.NewReadiness())}
	if _, err := store.New(nil, r.Registry()); err != nil {
		t.Fatal(err)
	}
	r.owner = r.WatchOwner(50 * time.Millisecond)
	r.WatchFanout(1024, func() int { return r.depth }, func() uint64 { return r.drops })
	r.RuntimeMetrics().Socket(true)
	return r
}

func (r *registry) text() string {
	w := httptest.NewRecorder()
	r.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	return w.Body.String()
}

func (r *registry) snapshot(t *testing.T) loadtest.Snapshot {
	t.Helper()
	s, err := loadtest.Parse(strings.NewReader(r.text()))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestWindow(t *testing.T) {
	r := fresh(t)
	m := r.RuntimeMetrics()
	r.owner.OwnerPulse(5*time.Second, false)
	m.Frame(true, 205, 500, 0)
	r.SaverMetrics().SaverLag("character", 6*time.Second)
	a := r.snapshot(t)
	for range 98 {
		r.owner.OwnerPulse(3*time.Millisecond, false)
	}
	r.owner.OwnerPulse(49*time.Millisecond, false)
	r.owner.OwnerPulse(50*time.Millisecond, false)
	r.owner.OwnerAdmission("accepted", 10)
	m.Frame(false, 102, 31, 0)
	for op := uint16(203); op <= 206; op++ {
		m.Frame(true, op, 40, 0)
	}
	m.Frame(true, 218, 6001, 0)
	m.Frame(true, 219, 28, 0)
	m.Frame(true, 220, 560, 0)
	m.Frame(true, 209, 111, 0)
	m.Persistence("checkpoint", true)
	r.OutboundMetrics().QueueDepth("critical", 31, 8000)
	r.OutboundMetrics().AckLag(133)
	r.SaverMetrics().SaverLag("character", 700*time.Millisecond)
	r.SaverMetrics().SaverLag("item", time.Hour)
	r.depth = 47
	b := r.snapshot(t)
	w, err := loadtest.Between(a, b, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if w.TickHz != 20 || w.Missed != 0 || !w.TickP99OK || !w.CadenceOK || w.Start.Sessions != 1 || w.End.FanoutDepth != 47 || w.End.FanoutCapacity != 1024 || w.Counters["voxilian_tick_overruns_total"] != 1 {
		t.Fatal(w.TickHz, w.Missed, w.Start, w.End, w.TickP99OK, w.CadenceOK)
	}
	if e := w.Out; e.Total != 6860 || e.Entities != 160 || e.Terrain != 6001 || e.Ready != 28 || e.Listings != 560 || e.BytesPerSecond != 1372 || e.EntityBytesPerSecond != 32 {
		t.Fatal(e)
	}
	ticks := w.Histograms["voxilian_tick_work_seconds"]
	if ticks.Count != 100 || ticks.Sum < .39299 || ticks.Sum > .39301 || ticks.Cumulative[6] != 98 {
		t.Fatal(ticks)
	}
	for k, upper := range map[string]float64{"voxilian_tick_work_seconds": .05, "vox_saver_lag_seconds/character": 1, "vox_outbound_ack_lag_messages": 256, "vox_outbound_queue_depth_messages/critical": 32, "vox_outbound_queue_depth_bytes/critical": 8192, "voxilian_sim_ingress_depth": 16} {
		if v, ok := w.Histograms[k].Percentile(99); !ok || v != upper {
			t.Error(k, v, ok)
		}
	}
	if v, ok := ticks.Percentile(98); !ok || v != .005 {
		t.Fatal(v, ok)
	}
	for _, k := range []string{"vox_saver_lag_seconds/item", "vox_saver_lag_seconds/bank"} {
		if _, ok := w.Histograms[k].Percentile(50); ok {
			t.Error("empty or overflow", k)
		}
	}
	if _, err = json.Marshal(w); err != nil {
		t.Fatal(err)
	}
	if _, err = loadtest.Between(b, a, time.Second); err == nil {
		t.Fatal("reset accepted")
	}
	if _, err = loadtest.Between(a, b, 0); err == nil {
		t.Fatal("invalid interval")
	}
}

func TestCadenceAndDrops(t *testing.T) {
	r := fresh(t)
	a := r.snapshot(t)
	for range 98 {
		r.owner.OwnerPulse(5*time.Millisecond, false)
	}
	for range 2 {
		r.owner.OwnerPulse(50*time.Millisecond, false)
	}
	r.owner.OwnerPulse(time.Second, true)
	r.owner.OwnerAdmission("full", 256)
	r.depth = 1024
	r.drops = 7
	r.OutboundMetrics().StateDropped("saturated")
	r.OutboundMetrics().SessionDropped("ack_lag")
	r.RuntimeMetrics().Persistence("checkpoint", false)
	r.RuntimeMetrics().Frame(true, 202, 45, 11)
	b := r.snapshot(t)
	for n, ok := range map[int]bool{100: true, 102: true, 103: false} {
		w, err := loadtest.Between(a, b, time.Duration(n)*50*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if w.Missed != n-100 || w.TickP99OK || w.CadenceOK != ok || w.End.FanoutDepth != 1024 || w.Counters["voxilian_fanout_movement_drops_total"] != 7 {
			t.Fatal(w.Missed, w.TickP99OK, w.CadenceOK, w.End)
		}
		for _, k := range []string{"voxilian_tick_held_total", "voxilian_sim_ingress_total/full", "vox_outbound_state_drops_total/saturated", "vox_session_drops_total/ack_lag", "voxilian_persistence_total/checkpoint/failed", "voxilian_ws_errors_total/11"} {
			if w.Counters[k] != 1 {
				t.Error(k, w.Counters[k])
			}
		}
	}
	if _, err := loadtest.Between(b, b, time.Second); err == nil {
		t.Fatal("no completed steps")
	}
}

func TestRejectPartialScrapes(t *testing.T) {
	r := fresh(t)
	raw := r.text()
	for _, tc := range [][2]string{
		{"voxilian_tick_work_seconds_count 0", ""},
		{"voxilian_tick_work_seconds_sum 0", ""},
		{`voxilian_tick_work_seconds_bucket{le="0.05"} 0`, ""},
		{`voxilian_tick_work_seconds_bucket{le="+Inf"} 0`, `voxilian_tick_work_seconds_bucket{le="+Inf"} 1`},
		{`voxilian_tick_work_seconds_bucket{le="0.05"} 0`, `voxilian_tick_work_seconds_bucket{le="0.05"} 1`},
		{"voxilian_ws_sessions 1", "voxilian_ws_sessions NaN"},
		{"voxilian_fanout_queue_depth 0", "voxilian_fanout_queue_depth 1025"},
		{"voxilian_tick_held_total 0", "voxilian_tick_held_total 0.1"},
		{"voxilian_tick_held_total 0", "voxilian_tick_held_total 0\nvoxilian_tick_held_total 0"},
		{`voxilian_ws_frame_bytes_total{direction="out",opcode="205"} 0`, ""},
		{`voxilian_store_stale_revision_total{aggregate="item"} 0`, ""},
		{`vox_session_drops_total{reason="ack_lag"} 0`, ""},
		{`vox_saver_lag_seconds_count{aggregate="item"} 0`, ""},
		{`voxilian_persistence_total{operation="trade",outcome="failed"} 0`, ""},
		{`voxilian_ws_errors_total{code="2"} 0`, `voxilian_ws_errors_total{bad="2"} 0`},
	} {
		body := strings.Replace(raw, tc[0], tc[1], 1)
		if body == raw {
			t.Error("fixture missing", tc[0])
			continue
		}
		if _, err := loadtest.Parse(strings.NewReader(body)); err == nil {
			t.Error("accepted", tc)
		}
	}
}

func TestDetectHistogramReset(t *testing.T) {
	r := fresh(t)
	r.owner.OwnerPulse(1*time.Millisecond, false)
	a := r.snapshot(t)
	next := fresh(t)
	for range 2 {
		next.owner.OwnerPulse(5*time.Millisecond, false)
	}
	if _, err := loadtest.Between(a, next.snapshot(t), time.Second); err == nil {
		t.Fatal("earlier bucket decreased")
	}
}

func TestHealthyWindow(t *testing.T) {
	r := fresh(t)
	before := r.snapshot(t)
	for range 20 {
		r.owner.OwnerPulse(time.Millisecond, false)
	}
	r.owner.OwnerAdmission("accepted", 1)
	r.RuntimeMetrics().Frame(true, 205, 36, 0)
	r.OutboundMetrics().QueueDepth("critical", 1, 28)
	r.OutboundMetrics().QueueDepth("state", 3, 108)
	r.OutboundMetrics().StateCoalesced()
	r.OutboundMetrics().AckLag(4)
	calculate := func() loadtest.Window {
		t.Helper()
		w, err := loadtest.Between(before, r.snapshot(t), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := calculate()
	if len(w.Failures(1, false)) != 0 || len(w.Failures(1, true)) != 2 {
		t.Fatal(w.Failures(1, true))
	}
	r.RuntimeMetrics().Persistence("checkpoint", true)
	r.SaverMetrics().SaverLag("character", 50*time.Millisecond)
	if problems := calculate().Failures(1, true); len(problems) != 0 {
		t.Fatal(problems)
	}
	r.OutboundMetrics().AckLag(1025)
	r.OutboundMetrics().QueueDepth("state", 1025, 262145)
	r.owner.OwnerAdmission("full", 256)
	r.RuntimeMetrics().Persistence("change", false)
	r.drops++
	if problems := calculate().Failures(1, true); len(problems) != 6 {
		t.Fatal(problems)
	}
}

func TestRecoveryWindow(t *testing.T) {
	r := fresh(t)
	before := r.snapshot(t)
	for range 20 {
		r.owner.OwnerPulse(time.Millisecond, false)
	}
	r.owner.OwnerAdmission("accepted", 1)
	m := r.RuntimeMetrics()
	m.Frame(true, 205, 35, 0)
	m.Persistence("checkpoint", true)
	r.OutboundMetrics().QueueDepth("critical", 1, 28)
	r.OutboundMetrics().QueueDepth("state", 3, 105)
	r.OutboundMetrics().AckLag(1024)
	r.SaverMetrics().SaverLag("character", 50*time.Millisecond)
	check := func(drop string, returns int, ok bool) {
		t.Helper()
		w, err := loadtest.Between(before, r.snapshot(t), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		bad := w.RecoveryFailures(1, returns, drop)
		if (len(bad) == 0) != ok {
			t.Fatal(drop, returns, bad)
		}
	}
	check("", 0, false)
	check("write_timeout", 1, false)
	for _, op := range []uint16{100, 124, 200, 217, 219} {
		m.Frame(op > 199, op, 12, 0)
	}
	check("", 1, false) // No durable retirement.
	m.Persistence("retirement", true)
	check("", 1, true)
	check("ack_lag", 1, false)
	check("arbitrary", 1, false)
	check("", 2, false)
	r.OutboundMetrics().SessionDropped("ack_lag")
	check("", 1, false)
	check("ack_lag", 1, true)
	r.OutboundMetrics().StateDropped("closed")
	check("ack_lag", 1, true)
	for range 1024 {
		r.OutboundMetrics().StateDropped("closed")
	}
	check("ack_lag", 1, false)
	check("write_timeout", 1, false)
	r.OutboundMetrics().SessionDropped("write_timeout")
	check("ack_lag", 1, false)
	check("write_timeout", 1, false)
}
