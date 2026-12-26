package loadtest

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

// Timing counts driver deadlines independently from server feedback.
// On error, any unvisited remainder is neither attempted nor skipped.
type Timing struct {
	Planned, Attempted, Skipped int
	MaxDelay                    time.Duration
}

func (v *Timing) Add(other Timing) {
	v.Planned += other.Planned
	v.Attempted += other.Attempted
	v.Skipped += other.Skipped
	v.MaxDelay = max(v.MaxDelay, other.MaxDelay)
}

// Pace uses absolute monotonic deadlines in [start,start+duration).
// Advance past each slot more than half a period late. A stalled I/O
// operation therefore cannot turn intended input into a catch-up burst.
func Pace(ctx context.Context, start time.Time, duration, period, offset time.Duration, act func(slot int) error) (Timing, error) {
	if duration <= 0 || period <= 0 || offset < 0 || offset >= period || act == nil {
		return Timing{}, errors.New("invalid input cadence")
	}
	var v Timing
	if offset >= duration {
		return v, nil
	}
	v.Planned = int((duration-offset-1)/period) + 1
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for i := 0; i < v.Planned; i++ {
		due := start.Add(offset + time.Duration(i)*period)
		if wait := time.Until(due); wait > 0 {
			timer.Reset(wait)
			select {
			case <-ctx.Done():
				return v, ctx.Err()
			case <-timer.C:
			}
		}
		if err := ctx.Err(); err != nil {
			return v, err
		}
		now := time.Now()
		late := now.Sub(due)
		v.MaxDelay = max(v.MaxDelay, late)
		if late > period/2 || now.Sub(start) >= duration {
			v.Skipped++
			continue
		}
		v.Attempted++
		if err := act(i); err != nil {
			return v, err
		}
	}
	return v, nil
}

// Walk steers back into the central plaza using the last authoritative
// position in millimetres. Yaw zero faces negative Z. Sim collision and
// the response delay still determine the actual path and excursions.
func Walk(r *rand.Rand, p proto.Position) uint8 {
	switch {
	case p.X >= 8000:
		return sim.MoveDirLeft
	case p.X <= -8000:
		return sim.MoveDirRight
	case p.Z >= 8000:
		return sim.MoveDirForward
	case p.Z <= -8000:
		return sim.MoveDirBackward
	default:
		return [...]uint8{sim.MoveDirLeft, sim.MoveDirRight, sim.MoveDirForward, sim.MoveDirBackward}[r.IntN(4)]
	}
}
