package loadtest

import (
	"fmt"
	"slices"
	"strings"

	dto "github.com/prometheus/client_model/go"

	"github.com/dlukt/voxilian/internal/proto"
)

func (f family) series(name string) []string {
	keys := []string{name}
	for _, d := range f.dims {
		var next []string
		for _, k := range keys {
			for _, v := range d.values {
				next = append(next, k+"/"+v)
			}
		}
		keys = next
	}
	return keys
}

// Failures checks only healthy mixed-play intervals. Fault trials have
// their own expected termination reasons. Coalescing within the state
// lane is part of the protocol and is reported separately from drops.
func (w Window) Failures(players int, requireCheckpoint bool) []string {
	return w.liveFailures(players, requireCheckpoint, 0, "")
}

// RecoveryFailures expects a known number of full retirements and
// reconnects during play. Only one deliberately induced transport
// disconnect is allowed, and only if its reason is explicitly given.
func (w Window) RecoveryFailures(players, returns int, reason string) []string {
	if returns < 1 || reason != "" && (returns != 1 || reason != "write_timeout" && reason != "ack_lag") {
		return []string{"invalid reconnect expectation"}
	}
	return w.liveFailures(players, true, uint64(returns), reason)
}

func (w Window) liveFailures(players int, requireCheckpoint bool, returns uint64, reason string) []string {
	var problems []string
	fail := func(s string) { problems = append(problems, s) }
	if w.Start.Sessions != uint64(players) || w.End.Sessions != uint64(players) {
		fail("unexpected session count")
	}
	if w.Start.FanoutCapacity != 1024 || w.End.FanoutCapacity != 1024 || w.Start.FanoutDepth >= 1024 || w.End.FanoutDepth >= 1024 {
		fail("fanout queue full or wrong capacity")
	}
	ticks := w.Histograms["voxilian_tick_work_seconds"]
	if ticks.Count == 0 || !w.TickP99OK || w.Counters["voxilian_tick_overruns_total"] > ticks.Count/100 {
		fail("tick p99 reached 50 ms or was unavailable")
	}
	if !w.CadenceOK || float64(ticks.Count+1) < .99*20*w.Seconds {
		fail("tick cadence below 99 percent")
	}
	if w.Out.Entities == 0 || w.Out.Ready != returns*proto.HeaderSize || w.Counters["voxilian_ws_frames_total/out/205"] == 0 {
		fail("missing live AOI traffic or unexpected entry")
	}
	if w.Counters["voxilian_sim_ingress_total/accepted"] == 0 {
		fail("missing simulation inputs")
	}
	if requireCheckpoint {
		if w.Counters["voxilian_persistence_total/checkpoint/ok"] == 0 {
			fail("missing checkpoint")
		}
		if w.Histograms["vox_saver_lag_seconds/character"].Count == 0 {
			fail("missing saver acknowledgements")
		}
	}
	// The parser enforces all dimensions. Check their presence again
	// here to catch accidental omissions when constructing a report.
	for name, f := range required {
		for _, key := range f.series(name) {
			switch f.kind {
			case dto.MetricType_COUNTER:
				if _, ok := w.Counters[key]; !ok {
					fail("missing " + key)
				}
			case dto.MetricType_HISTOGRAM:
				if _, ok := w.Histograms[key]; !ok {
					fail("missing " + key)
				}
			}
		}
	}
	for _, name := range []string{"voxilian_ws_frames_total", "voxilian_ws_frame_bytes_total"} {
		for dir, codes := range map[string][]string{"in": numbers(100, 127), "out": numbers(200, 221)} {
			for _, code := range codes {
				k := name + "/" + dir + "/" + code
				if _, ok := w.Counters[k]; !ok {
					fail("missing " + k)
				}
			}
		}
	}
	if returns != 0 {
		for _, key := range []string{"voxilian_ws_frames_total/in/100", "voxilian_ws_frames_total/out/200", "voxilian_ws_frames_total/in/124", "voxilian_ws_frames_total/out/217", "voxilian_ws_frames_total/out/219", "voxilian_persistence_total/retirement/ok"} {
			if n := w.Counters[key]; n != returns {
				fail(fmt.Sprintf("expected %d reconnects for %s, got %d", returns, key, n))
			}
		}
	}
	problems = append(problems, w.counterFailures(reason, returns)...)
	// Queue histograms report inclusive upper bounds. The configured
	// ceilings have exact buckets, so no extrapolation is necessary.
	for k, ceiling := range map[string]float64{
		"voxilian_sim_ingress_depth":                 256,
		"vox_outbound_ack_lag_messages":              1024,
		"vox_outbound_queue_depth_messages/critical": 1024,
		"vox_outbound_queue_depth_messages/state":    1024,
		"vox_outbound_queue_depth_bytes/critical":    262144,
		"vox_outbound_queue_depth_bytes/state":       262144,
	} {
		h := w.Histograms[k]
		v, ok := h.Percentile(100)
		if !ok || v > ceiling {
			fail("missing or excessive queue sample " + k)
		}
	}
	slices.Sort(problems)
	return problems
}

// CounterFailures checks admission and play alike for errors and drops.
// The per-stage checks supply their own session and activity expectations.
func (w Window) CounterFailures() []string { return w.counterFailures("", 0) }

func (w Window) counterFailures(reason string, returns uint64) []string {
	var problems []string
	fail := func(s string) { problems = append(problems, s) }
	expected := "vox_session_drops_total/" + reason
	if reason != "" && w.Counters[expected] != 1 {
		fail("expected one " + reason + " disconnect")
	}
	for k, n := range w.Counters {
		if n == 0 || k == expected && reason != "" && n == 1 {
			continue
		}
		// closeLocked discards the queued state of that one session.
		// Never allow more than one bounded queue per verified retirement.
		if k == "vox_outbound_state_drops_total/closed" && n <= 1024*returns {
			continue
		}
		switch {
		case k == "voxilian_fanout_movement_drops_total", k == "voxilian_tick_held_total",
			strings.HasPrefix(k, "voxilian_sim_ingress_total/") && k != "voxilian_sim_ingress_total/accepted",
			strings.HasPrefix(k, "vox_session_drops_total/"), strings.HasPrefix(k, "vox_outbound_state_drops_total/"),
			strings.HasPrefix(k, "voxilian_ws_errors_total/"), strings.HasPrefix(k, "voxilian_movement_anomalies_total/"),
			strings.HasPrefix(k, "voxilian_store_stale_revision_total/"), strings.HasSuffix(k, "/failed"),
			strings.HasSuffix(k, "/unknown"):
			fail(fmt.Sprintf("%s increased by %d", k, n))
		}
	}

	slices.Sort(problems)
	return problems
}
