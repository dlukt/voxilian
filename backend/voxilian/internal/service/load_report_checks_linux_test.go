//go:build linux

package service

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
)

func TestLoadPlan(t *testing.T) {
	defaults, err := capacityPlan(func(string) string { return "" })
	if err != nil || defaults.Mode != "classic" || defaults.Players != 16 || defaults.Seconds != 120 || defaults.SnapshotSeconds != 60 || defaults.WarmupSeconds != 10 {
		t.Fatal(defaults, err)
	}
	for _, bad := range [][2]string{{"MODE", "bad"}, {"PLAYERS", "7"}, {"PLAYERS", "513"}, {"PLAYERS", "-9"}, {"PLAYERS", "16 "}, {"SECONDS", "9"}, {"SECONDS", "86401"}, {"WARMUP", "5"}, {"WARMUP", "6000"}, {"SNAPSHOT_SECONDS", "0"}, {"SNAPSHOT_SECONDS", "121"}} {
		_, err := capacityPlan(func(k string) string {
			if k == "VOXILIAN_LOAD_"+bad[0] {
				return bad[1]
			}
			return ""
		})
		if err == nil {
			t.Error("accepted", bad)
		}
	}
	args := map[string]string{"MODE": "procedural", "PLAYERS": "64", "SECONDS": "21", "WARMUP": "7", "SNAPSHOT_SECONDS": "10"}
	p, err := capacityPlan(func(k string) string { return args[strings.TrimPrefix(k, "VOXILIAN_LOAD_")] })
	if err != nil || p.Mode != "procedural" || p.Players != 64 || p.Seconds != 21 || p.WarmupSeconds != 7 || p.SnapshotSeconds != 10 {
		t.Fatal(p, err)
	}
}

func TestLoadReport(t *testing.T) {
	r := capacityReport{Version: 1, Phase: "admission", StartedUTC: time.Now().UTC()}
	if r.success() {
		t.Fatal("incomplete trial passed")
	}
	r.Phase = "complete"
	r.Problems = []string{"a dropped session"}
	if r.success() {
		t.Fatal("failed trial passed")
	}
	raw, err := r.record()
	if err != nil {
		t.Fatal(err)
	}
	head, body, ok := strings.Cut(raw, " ")
	if !ok || head != fmt.Sprintf("%x", sha256.Sum256([]byte(body))) || strings.ContainsAny(raw, "\r\n") {
		t.Fatal("missing record integrity or multiline JSON")
	}
	var back capacityReport
	if err = json.Unmarshal([]byte(body), &back); err != nil || back.Phase != "complete" || len(back.Problems) != 1 || back.StartedUTC != r.StartedUTC {
		t.Fatal("incomplete report", err)
	}
}

func TestLoadEntryEvidence(t *testing.T) {
	w := loadtest.Window{End: loadtest.Gauges{Sessions: 12}, Counters: map[string]uint64{
		"voxilian_ws_frames_total/in/100": 12, "voxilian_ws_frames_total/out/200": 12, "voxilian_ws_frames_total/out/217": 12,
		"voxilian_ws_frames_total/out/203": 49 * 12, "voxilian_ws_frames_total/out/218": 196 * 12, "voxilian_ws_frames_total/out/219": 12,
	}}
	if bad := entryFailures(w, 12, "classic"); len(bad) != 0 {
		t.Fatal(bad)
	}
	if len(entryFailures(w, 12, "procedural")) == 0 {
		t.Fatal("procedural sent terrain")
	}
	w.Counters["voxilian_ws_frames_total/out/218"] = 0
	if bad := entryFailures(w, 12, "procedural"); len(bad) != 0 {
		t.Fatal(bad)
	}
	for _, key := range []string{"voxilian_ws_frames_total/out/219", "voxilian_ws_frames_total/out/203", "vox_session_drops_total/ack_lag", "voxilian_ws_errors_total/5", "voxilian_fanout_movement_drops_total"} {
		w.Counters[key]++
		if len(entryFailures(w, 12, "procedural")) == 0 {
			t.Error("accepted bad entry", key)
		}
		w.Counters[key]--
	}
}
