package service

import (
	"context"
	"strconv"

	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

type anomalyRecord struct {
	sim.MovementAnomaly
	session   session.ID
	character int64
}

// MovementAnomaly runs on the owner. Capture the controller now so a
// delayed diagnostic cannot implicate a later session. Never wait for
// the log writer. Invalid candidates have already been corrected.
func (r *worldRuntime) MovementAnomaly(a sim.MovementAnomaly) {
	r.metrics.RuntimeMetrics().Anomaly(string(a.Kind))
	record := anomalyRecord{MovementAnomaly: a}
	if sid, ok := r.presence.Controller(a.EntityID); ok {
		if s, ok := r.sessions.Get(sid); ok {
			record.session = sid
			record.character = s.CharacterID
		}
	}
	select {
	case r.anomalies <- record:
	default:
		r.suppressed.Add(1)
	}
}

func (r *worldRuntime) logAnomalies(ctx context.Context) {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case a := <-r.anomalies:
			// JSON numeric values cannot encode a non-finite distance.
			r.log.Warn("movement corrected", "kind", string(a.Kind), "tick", a.Tick,
				"session", a.session, "charID", a.character, "entity", a.EntityID,
				"max_m", strconv.FormatFloat(a.ExpectedMaxDistance, 'g', -1, 64),
				"observed_m", strconv.FormatFloat(a.ObservedDistance, 'g', -1, 64),
				"suppressed", r.suppressed.Swap(0))
		}
	}
}
