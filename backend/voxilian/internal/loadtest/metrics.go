// Package loadtest implements the private, isolated application load drill.
// Its inputs are protocol clients and metrics from a freshly built world.
package loadtest

import (
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

// Snapshot only contains explicitly measured values. Both scrapes in a
// difference must match the complete schema, even for unused opcodes.
type Snapshot struct {
	gauges     Gauges
	counters   map[string]uint64
	histograms map[string]Histogram
}

func (s Snapshot) Counter(key string) (uint64, bool) {
	v, ok := s.counters[key]
	return v, ok
}
func (s Snapshot) Gauges() Gauges { return s.gauges }

type Gauges struct {
	Sessions, FanoutDepth, FanoutCapacity uint64
}

// Histogram omits the redundant +Inf pair, represented by Count. Units
// are given by the name of the Prometheus family.
type Histogram struct {
	Count      uint64
	Sum        float64
	Upper      []float64
	Cumulative []uint64
}

// Percentile gives the nearest-rank upper bound, or false for missing
// observations, an invalid percentile, or a rank in the overflow bucket.
func (h Histogram) Percentile(p int) (float64, bool) {
	if h.Count == 0 || p < 1 || p > 100 || len(h.Upper) != len(h.Cumulative) {
		return 0, false
	}
	rank := (h.Count*uint64(p) + 99) / 100
	for i, n := range h.Cumulative {
		if n >= rank {
			return h.Upper[i], true
		}
	}
	return 0, false
}

type dimension struct {
	label  string
	values []string
}

type family struct {
	kind   dto.MetricType
	dims   []dimension
	bounds []float64
}

func counter(dims ...dimension) family { return family{kind: dto.MetricType_COUNTER, dims: dims} }
func histogram(bounds []float64, dims ...dimension) family {
	return family{kind: dto.MetricType_HISTOGRAM, dims: dims, bounds: bounds}
}
func doubling(start float64, n int) []float64 {
	v := make([]float64, n)
	for i := range v {
		v[i] = start
		start *= 2
	}
	return v
}
func numbers(from, to int) []string {
	v := []string{"unknown"}
	for i := from; i <= to; i++ {
		v = append(v, strconv.Itoa(i))
	}
	return v
}

// Keep the measurement contract independent from the producer. This
// also catches a collector consistently missing from *both* scrapes.
var required = func() map[string]family {
	aggregate := dimension{"aggregate", []string{"character", "item", "bank"}}
	lane := dimension{"lane", []string{"critical", "state"}}
	gauge := family{kind: dto.MetricType_GAUGE}
	return map[string]family{
		"voxilian_ws_sessions":                 gauge,
		"voxilian_fanout_queue_depth":          gauge,
		"voxilian_fanout_queue_capacity":       gauge,
		"voxilian_tick_work_seconds":           histogram([]float64{.00005, .0001, .00025, .0005, .001, .002, .005, .01, .015, .02, .025, .03, .035, .04, .045, .05, .06, .075, .1, .25, .5, 1}),
		"voxilian_tick_overruns_total":         counter(),
		"voxilian_tick_held_total":             counter(),
		"voxilian_sim_ingress_total":           counter(dimension{"outcome", []string{"accepted", "stopped", "full", "canceled"}}),
		"voxilian_sim_ingress_depth":           histogram([]float64{0, 1, 2, 4, 8, 16, 32, 64, 128, 192, 240, 256}),
		"voxilian_fanout_movement_drops_total": counter(),
		"vox_outbound_queue_depth_messages":    histogram(doubling(1, 17), lane),
		"vox_outbound_queue_depth_bytes":       histogram(doubling(1024, 17), lane),
		"vox_outbound_ack_lag_messages":        histogram(doubling(1, 21)),
		"vox_session_drops_total":              counter(dimension{"reason", []string{"critical_queue_saturated", "reliable_enqueue_timeout", "write_timeout", "ack_lag"}}),
		"vox_outbound_state_drops_total":       counter(dimension{"reason", []string{"evicted", "saturated", "closed"}}),
		"vox_outbound_state_coalesced_total":   counter(),
		"vox_saver_lag_seconds":                histogram(doubling(.25, 12), aggregate),
		"voxilian_store_stale_revision_total":  counter(aggregate),
		"voxilian_persistence_total": counter(
			dimension{"operation", []string{"checkpoint", "save_now", "retirement", "change", "transfer", "trade", "death", "penalty", "portal", "mob_kill", "release"}},
			dimension{"outcome", []string{"ok", "failed"}},
		),
		"voxilian_ws_errors_total":          counter(dimension{"code", numbers(1, 13)}),
		"voxilian_movement_anomalies_total": counter(dimension{"kind", []string{"non_finite_candidate", "excess_displacement", "invalid_candidate"}}),
	}
}()

// Labels are stored in the order declared above as name/value[/value].
// The opcode domain depends on the direction.
func (f family) key(name string, m *dto.Metric) (string, error) {
	if len(f.dims) != len(m.Label) {
		return "", fmt.Errorf("wrong label count on %s", name)
	}
	for _, d := range f.dims {
		var v string
		for _, l := range m.Label {
			if l.GetName() == d.label {
				v = l.GetValue()
			}
		}
		if !slices.Contains(d.values, v) {
			return "", fmt.Errorf("unknown or missing %s on %s", d.label, name)
		}
		name += "/" + v
	}
	return name, nil
}

func readHistogram(raw *dto.Histogram, bounds []float64) (Histogram, error) {
	if raw == nil || raw.SampleCount == nil || raw.SampleSum == nil || len(raw.Bucket) != len(bounds)+1 {
		return Histogram{}, fmt.Errorf("incomplete histogram")
	}
	h := Histogram{Count: raw.GetSampleCount(), Sum: raw.GetSampleSum(), Upper: slices.Clone(bounds), Cumulative: make([]uint64, len(bounds))}
	for i, b := range raw.Bucket {
		if b.CumulativeCount == nil || b.UpperBound == nil {
			return Histogram{}, fmt.Errorf("invalid bucket")
		}
		if i == len(bounds) {
			if !math.IsInf(b.GetUpperBound(), 1) || b.GetCumulativeCount() != h.Count {
				return Histogram{}, fmt.Errorf("wrong overflow bucket")
			}
		} else {
			if b.GetUpperBound() != bounds[i] {
				return Histogram{}, fmt.Errorf("wrong bucket at index %d", i)
			}
			h.Cumulative[i] = b.GetCumulativeCount()
		}
	}
	if !h.valid() {
		return Histogram{}, fmt.Errorf("invalid histogram")
	}
	return h, nil
}

func (h Histogram) valid() bool {
	return h.Count < 1<<53 && h.Sum >= 0 && !math.IsInf(h.Sum, 1) &&
		(h.Count != 0 || h.Sum == 0) && slices.IsSorted(h.Cumulative) &&
		h.Cumulative[len(h.Cumulative)-1] <= h.Count
}

// Parse consumes the native Prometheus text representation of /metrics.
func Parse(r io.Reader) (Snapshot, error) {
	parser := expfmt.NewTextParser(model.UTF8Validation)
	raw, err := parser.TextToMetricFamilies(r)
	if err != nil {
		return Snapshot{}, fmt.Errorf("metrics format: %w", err)
	}
	s := Snapshot{counters: make(map[string]uint64), histograms: make(map[string]Histogram)}
	gauges := map[string]uint64{}
	for name, f := range required {
		if err := s.read(raw[name], name, f, gauges); err != nil {
			return Snapshot{}, err
		}
	}
	for _, name := range []string{"voxilian_ws_frames_total", "voxilian_ws_frame_bytes_total"} {
		if raw[name] == nil {
			return Snapshot{}, fmt.Errorf("missing %s", name)
		}
		// The two directions have different legal opcode ranges.
		for dir, codes := range map[string][]string{"in": numbers(100, 127), "out": numbers(200, 221)} {
			subset := &dto.MetricFamily{Type: raw[name].Type}
			for _, m := range raw[name].Metric {
				for _, l := range m.Label {
					if l.GetName() == "direction" && l.GetValue() == dir {
						subset.Metric = append(subset.Metric, m)
					}
				}
			}
			f := counter(dimension{"direction", []string{dir}}, dimension{"opcode", codes})
			if err := s.read(subset, name, f, gauges); err != nil {
				return Snapshot{}, err
			}
		}
		if len(raw[name].Metric) != 52 {
			return Snapshot{}, fmt.Errorf("wrong series count for %s", name)
		}
	}
	s.gauges = Gauges{gauges["voxilian_ws_sessions"], gauges["voxilian_fanout_queue_depth"], gauges["voxilian_fanout_queue_capacity"]}
	if s.gauges.FanoutCapacity == 0 || s.gauges.FanoutDepth > s.gauges.FanoutCapacity {
		return Snapshot{}, fmt.Errorf("invalid fanout depths")
	}
	return s, nil
}

func (s Snapshot) read(raw *dto.MetricFamily, name string, f family, gauges map[string]uint64) error {
	size := 1
	for _, d := range f.dims {
		size *= len(d.values)
	}
	if raw == nil || raw.Type == nil || raw.GetType() != f.kind || len(raw.Metric) != size {
		return fmt.Errorf("missing or malformed family %s (need %d series)", name, size)
	}
	for _, m := range raw.Metric {
		k, err := f.key(name, m)
		if err != nil {
			return err
		}
		if f.kind == dto.MetricType_HISTOGRAM {
			if _, ok := s.histograms[k]; ok {
				return fmt.Errorf("duplicate %s", k)
			}
			h, err := readHistogram(m.GetHistogram(), f.bounds)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			s.histograms[k] = h
			continue
		}
		values := s.counters
		v := m.GetCounter().GetValue()
		if f.kind == dto.MetricType_GAUGE {
			values = gauges
			v = m.GetGauge().GetValue()
		}
		if _, ok := values[k]; ok || v < 0 || v >= 1<<53 || v != math.Trunc(v) {
			return fmt.Errorf("invalid or duplicate sample %s", k)
		}
		values[k] = uint64(v)
	}
	return nil
}

// Window retains the actual counter and cumulative histogram deltas.
// Start and End are instantaneous gauges, not maximum occupancies.
type Window struct {
	Seconds              float64
	Start, End           Gauges
	Counters             map[string]uint64
	Histograms           map[string]Histogram
	TickHz               float64
	Missed               int
	TickP99OK, CadenceOK bool
	Out                  Egress
}

type Egress struct {
	Total, Entities, Terrain, Ready, Listings uint64
	BytesPerSecond, EntityBytesPerSecond      float64
}

func Between(a, b Snapshot, elapsed time.Duration) (Window, error) {
	if elapsed <= 0 || a.gauges.FanoutCapacity == 0 || a.gauges.FanoutCapacity != b.gauges.FanoutCapacity {
		return Window{}, fmt.Errorf("invalid interval or changed capacity")
	}
	w := Window{Seconds: elapsed.Seconds(), Start: a.gauges, End: b.gauges, Counters: map[string]uint64{}, Histograms: map[string]Histogram{}}
	for k, after := range b.counters {
		before := a.counters[k]
		if after < before {
			return Window{}, fmt.Errorf("counter reset: %s", k)
		}
		w.Counters[k] = after - before
	}
	for k, after := range b.histograms {
		before := a.histograms[k]
		h := Histogram{Count: after.Count - before.Count, Sum: after.Sum - before.Sum, Upper: slices.Clone(after.Upper), Cumulative: slices.Clone(after.Cumulative)}
		for i := range h.Cumulative {
			h.Cumulative[i] -= before.Cumulative[i]
		}
		// An unsigned decrease also fails valid (beyond exact count
		// precision, or a cumulative bucket greater than Count).
		if !h.valid() {
			return Window{}, fmt.Errorf("histogram reset or invalid interval: %s", k)
		}
		w.Histograms[k] = h
	}
	n := w.Histograms["voxilian_tick_work_seconds"].Count
	if n == 0 {
		return Window{}, fmt.Errorf("no completed steps")
	}
	w.TickHz = float64(n) / w.Seconds
	expected := 20 * w.Seconds
	w.Missed = max(0, int(math.Round(expected))-int(n))
	w.CadenceOK = float64(n+1) >= .99*expected
	// A bucket ending at 50ms includes equality. Only the separate
	// overrun counter tests the strict inequality at ceil(0.99*n).
	w.TickP99OK = w.Counters["voxilian_tick_overruns_total"] <= n/100
	for k, n := range w.Counters {
		op, ok := strings.CutPrefix(k, "voxilian_ws_frame_bytes_total/out/")
		if !ok {
			continue
		}
		w.Out.Total += n
		switch op {
		case "203", "204", "205", "206":
			w.Out.Entities += n
		case "218":
			w.Out.Terrain = n
		case "219":
			w.Out.Ready = n
		case "220":
			w.Out.Listings = n
		}
	}
	w.Out.BytesPerSecond = float64(w.Out.Total) / w.Seconds
	w.Out.EntityBytesPerSecond = float64(w.Out.Entities) / w.Seconds
	return w, nil
}
