package observe

import (
	"strings"
	"testing"
)

func TestRuntimeMetricsBounds(t *testing.T) {
	s := New(NewReadiness())
	r := s.RuntimeMetrics()
	for i := range 65536 {
		r.Frame(false, uint16(i), 10, 0)
		r.Frame(true, uint16(i), 10, uint16(i))
	}
	r.Frame(true, 202, 45, 11)
	for _, kind := range []string{"non_finite_candidate", "excess_displacement", "invalid_candidate", "private-anomaly"} {
		r.Anomaly(kind)
	}
	r.Persistence("checkpoint", true)
	r.Persistence("trade", false)
	r.Persistence("private-operation", true)
	metrics := get(t, s.Handler(), "/metrics").Body.String()
	for _, want := range []string{
		`voxilian_ws_errors_total{code="11"} 1`,
		`voxilian_persistence_total{operation="trade",outcome="failed"} 1`,
		`voxilian_persistence_total{operation="checkpoint",outcome="ok"} 1`,
		`voxilian_movement_anomalies_total{kind="excess_displacement"} 1`,
	} {
		if !strings.Contains(metrics, want) {
			t.Error("missing", want)
		}
	}
	if strings.Count(metrics, "voxilian_ws_frames_total{") > 52 || strings.Contains(metrics, "private-") || strings.Contains(metrics, `code="65535"`) {
		t.Fatal("unbounded series")
	}
	other := get(t, New(NewReadiness()).Handler(), "/metrics").Body.String()
	if strings.Contains(other, "voxilian_ws_frames_total{") {
		t.Fatal("leaked registry")
	}
}
