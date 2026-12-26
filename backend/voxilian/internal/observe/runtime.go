package observe

import (
	"slices"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
)

// WatchFanout attaches pull-based counters to one world's registry.
// Neither movement admission nor dispatch has to call Prometheus.
func (s *Server) WatchFanout(capacity int, depth func() int, dropped func() uint64) {
	s.registry.MustRegister(
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "voxilian_fanout_queue_capacity", Help: "Maximum queued movement and control events.",
		}, func() float64 { return float64(capacity) }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "voxilian_fanout_queue_depth", Help: "Queued movement and control events at scrape time, excluding the current dispatch.",
		}, func() float64 { return float64(depth()) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{
			Name: "voxilian_fanout_movement_drops_total", Help: "Movement updates refused by a full or closed fanout queue.",
		}, func() float64 { return float64(dropped()) }),
	)
}

// RuntimeMetrics has one bounded series per protocol value. It receives
// application byte counts and numeric codes, never payloads or identities.
type RuntimeMetrics struct {
	sessions                                      prometheus.Gauge
	frames, bytes, errors, anomalies, persistence *prometheus.CounterVec
}

var anomalyKinds = []string{"non_finite_candidate", "excess_displacement", "invalid_candidate"}
var persistenceOps = []string{"checkpoint", "save_now", "retirement", "change", "transfer", "trade", "death", "penalty", "portal", "mob_kill", "release"}

func newRuntimeMetrics(reg prometheus.Registerer) *RuntimeMetrics {
	counter := func(name, help string, labels ...string) *prometheus.CounterVec {
		v := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "voxilian_" + name, Help: help}, labels)
		reg.MustRegister(v)
		return v
	}
	m := &RuntimeMetrics{
		sessions:    prometheus.NewGauge(prometheus.GaugeOpts{Name: "voxilian_ws_sessions", Help: "Open upgraded game connections, including unauthenticated sockets."}),
		frames:      counter("ws_frames_total", "Application WebSocket frames read or written successfully.", "direction", "opcode"),
		bytes:       counter("ws_frame_bytes_total", "Application bytes including binary headers, excluding WebSocket and TLS overhead.", "direction", "opcode"),
		errors:      counter("ws_errors_total", "Delivered protocol error replies by numeric code.", "code"),
		anomalies:   counter("movement_anomalies_total", "Authoritative movement tripwire events.", "kind"),
		persistence: counter("persistence_total", "Observed durable operation results.", "operation", "outcome"),
	}
	reg.MustRegister(m.sessions)
	// A zero baseline is needed to distinguish unused values from
	// incomplete scrapes, including during world entry.
	for _, dir := range []string{"in", "out"} {
		first, last := 100, 127
		if dir == "out" {
			first, last = 200, 221
		}
		for op := first; op <= last+1; op++ {
			label := "unknown"
			if op <= last {
				label = strconv.Itoa(op)
			}
			m.frames.WithLabelValues(dir, label)
			m.bytes.WithLabelValues(dir, label)
		}
	}
	for code := 1; code <= 13; code++ {
		m.errors.WithLabelValues(strconv.Itoa(code))
	}
	m.errors.WithLabelValues("unknown")
	for _, kind := range anomalyKinds {
		m.anomalies.WithLabelValues(kind)
	}
	for _, op := range persistenceOps {
		m.persistence.WithLabelValues(op, "ok")
		m.persistence.WithLabelValues(op, "failed")
	}
	return m
}

func (s *Server) RuntimeMetrics() *RuntimeMetrics { return s.runtime }

func (m *RuntimeMetrics) Socket(open bool) {
	if open {
		m.sessions.Inc()
	} else {
		m.sessions.Dec()
	}
}

func (m *RuntimeMetrics) Frame(out bool, op uint16, n int, code uint16) {
	if n < 0 {
		return
	}
	dir, label := "in", "unknown"
	if out {
		dir = "out"
	}
	if !out && op >= 100 && op <= 127 || out && op >= 200 && op <= 221 {
		label = strconv.Itoa(int(op))
	}
	m.frames.WithLabelValues(dir, label).Inc()
	m.bytes.WithLabelValues(dir, label).Add(float64(n))
	if out && op == 202 {
		name := "unknown"
		if code >= 1 && code <= 13 {
			name = strconv.Itoa(int(code))
		}
		m.errors.WithLabelValues(name).Inc()
	}
}

func (m *RuntimeMetrics) Anomaly(kind string) {
	if slices.Contains(anomalyKinds, kind) {
		m.anomalies.WithLabelValues(kind).Inc()
	}
}

func (m *RuntimeMetrics) Persistence(op string, ok bool) {
	if slices.Contains(persistenceOps, op) {
		outcome := "failed"
		if ok {
			outcome = "ok"
		}
		m.persistence.WithLabelValues(op, outcome).Inc()
	}
}
