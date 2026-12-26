package observe

import (
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// LoopMetrics is a per-process observer. Heartbeat age uses a monotonic
// origin, independent of wall clock corrections and persistence health.
type LoopMetrics struct {
	age            func() time.Duration
	last           atomic.Int64
	period         time.Duration
	work           prometheus.Histogram
	overruns, held prometheus.Counter
	ingress        *prometheus.CounterVec
	depth          prometheus.Histogram
}

// WatchOwner attaches diagnostics once before serving the HTTP mux.
func (s *Server) WatchOwner(period time.Duration) *LoopMetrics {
	start := time.Now()
	m := &LoopMetrics{
		age: func() time.Duration { return time.Since(start) }, period: period,
		work: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "voxilian_tick_work_seconds", Help: "Completed fixed-step work, excluding ticker wait and held pulses.",
			Buckets: []float64{.00005, .0001, .00025, .0005, .001, .002, .005, .01, .015, .02, .025, .03, .035, .04, .045, .05, .06, .075, .1, .25, .5, 1},
		}),
		overruns: prometheus.NewCounter(prometheus.CounterOpts{Name: "voxilian_tick_overruns_total", Help: "Completed steps at or above the tick period."}),
		held:     prometheus.NewCounter(prometheus.CounterOpts{Name: "voxilian_tick_held_total", Help: "Pulses consumed during an operational hold."}),
		ingress:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "voxilian_sim_ingress_total", Help: "Simulation command admission outcomes."}, []string{"outcome"}),
		depth:    prometheus.NewHistogram(prometheus.HistogramOpts{Name: "voxilian_sim_ingress_depth", Help: "Owner mailbox depth sampled at command admission.", Buckets: []float64{0, 1, 2, 4, 8, 16, 32, 64, 128, 192, 240, 256}}),
	}
	for _, label := range []string{"accepted", "stopped", "full", "canceled"} {
		m.ingress.WithLabelValues(label)
	}
	s.registry.MustRegister(m.work, m.overruns, m.held, m.ingress, m.depth)
	s.owner = m
	return m
}

func (m *LoopMetrics) live() bool {
	if m == nil {
		return true
	}
	return m.age()-time.Duration(m.last.Load()) < 5*time.Second
}

func (m *LoopMetrics) OwnerPulse(work time.Duration, held bool) {
	m.last.Store(int64(m.age()))
	if held {
		m.held.Inc()
		return
	}
	m.work.Observe(work.Seconds())
	if work >= m.period {
		m.overruns.Inc()
	}
}

func (m *LoopMetrics) OwnerAdmission(kind string, depth int) {
	switch kind {
	case "accepted", "stopped", "full", "canceled":
		m.ingress.WithLabelValues(kind).Inc()
		m.depth.Observe(float64(depth))
	}
}
