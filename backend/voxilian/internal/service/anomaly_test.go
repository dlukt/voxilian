package service

import (
	"context"
	"encoding/json"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/observe"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

type blockedLog struct {
	first   chan []byte
	release chan struct{}
	once    sync.Once
}

func (w *blockedLog) Write(b []byte) (int, error) {
	w.once.Do(func() { w.first <- append([]byte(nil), b...); <-w.release })
	return len(b), nil
}

func TestMovementAudit(t *testing.T) {
	r := testWorld(t)
	const actor = 11
	sid := r.sessions.Create(&blockedSocket{})
	for _, err := range []error{
		r.sessions.Authenticate(sid, "no-subject-in-logs", 7, time.Now().Add(time.Hour)),
		r.sessions.BeginEnterWorld(sid, 42), r.sessions.CompleteEnterWorld(sid, 42),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.presence.Activate(sid, 42, actor, world.CellCoord{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	sink := &blockedLog{first: make(chan []byte, 1), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(sink.release) })
	defer release()
	log, err := observe.NewLogger(sink, "info")
	if err != nil {
		t.Fatal(err)
	}
	r.log = log
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); r.logAnomalies(ctx) }()
	a := sim.MovementAnomaly{EntityID: actor, Tick: 112, Kind: sim.AnomalyNonFiniteCandidate, ObservedDistance: math.Inf(1)}
	pushed := make(chan struct{})
	go func() {
		r.MovementAnomaly(a)
		for range 9999 {
			r.MovementAnomaly(a)
		}
		close(pushed)
	}()
	select {
	case <-pushed:
	case <-ctx.Done():
		t.Fatal("owner blocked on log output")
	}
	var summarized float64
	select {
	case raw := <-sink.first:
		var row map[string]any
		if err = json.Unmarshal(raw, &row); err != nil || row["kind"] != string(a.Kind) || row["tick"] != float64(112) || row["charID"] != float64(42) || row["session"] != float64(sid) || row["sub"] != nil {
			t.Fatal(string(raw), err)
		}
		summarized, _ = row["suppressed"].(float64)
	case <-ctx.Done():
		t.Fatal("no audit event")
	}
	if cap(r.anomalies) > 256 || len(r.anomalies) == 0 || r.suppressed.Load()+uint64(summarized)+uint64(len(r.anomalies))+1 != 10000 {
		t.Fatal("diagnostics not bounded")
	}
	assertMetrics(t, r, `voxilian_movement_anomalies_total{kind="non_finite_candidate"} 10000`)
	cancel()
	release()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("logger did not stop")
	}
}
