//go:build unix

package service

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
)

type loadStage struct {
	Seed                           uint64
	ScheduledSeconds               float64
	StartedUTC                     time.Time
	ScrapeStart, ScrapeEnd, Settle time.Duration
	Activity                       loadActivity
	Server                         loadtest.Window
}

type loadSample struct {
	snapshot loadtest.Snapshot
	at       time.Time
	latency  time.Duration
}

// Use the midpoint of each local scrape. Report both latencies so the
// timing uncertainty is visible. No wall-clock jumps affect the delta.
func boundary(t *testing.T, p *binaryProcess) loadSample {
	t.Helper()
	began := time.Now()
	s := sampleLoad(t, p)
	took := time.Since(began)
	return loadSample{s, began.Add(took / 2), took}
}

func (g *loadGroup) measure(t *testing.T, ctx context.Context, p *binaryProcess, d time.Duration, seed uint64) (loadStage, error) {
	t.Helper()
	return g.measureDuring(t, ctx, p, d, seed, nil)
}

func (g *loadGroup) measureDuring(t *testing.T, ctx context.Context, p *binaryProcess, d time.Duration, seed uint64, during func()) (loadStage, error) {
	t.Helper()
	stage := loadStage{Seed: seed, ScheduledSeconds: d.Seconds()}
	for i, a := range g.actors[:g.active] {
		if err := a.client.Err(); err != nil {
			return stage, fmt.Errorf("inactive slot %d: %w", i, err)
		}
	}
	before := boundary(t, p)
	stage.StartedUTC = before.at.UTC()
	stage.ScrapeStart = before.latency
	work, driveErr := g.driveDuring(ctx, d, seed, during)
	// Include the tail of the work in the interval. Do not assign a
	// delayed final acknowledgement to the next load level or phase.
	delivery := time.Now()
	confirmErr := g.confirm(ctx, &work)
	stage.Settle = time.Since(delivery)
	stage.Activity = work.Activity
	after := boundary(t, p)
	stage.ScrapeEnd = after.latency
	window, err := loadtest.Between(before.snapshot, after.snapshot, after.at.Sub(before.at))
	stage.Server = window
	if failure := errors.Join(driveErr, confirmErr, err); failure != nil {
		return stage, failure
	}
	return stage, stage.delivery()
}

func (s loadStage) delivery() error {
	a := s.Activity
	// Every measured operation has a distinct server admission, not
	// necessarily a distinct state frame (movement can be coalesced).
	for key, want := range map[string]int{
		"voxilian_ws_frames_total/in/101":        a.Renewals,
		"voxilian_ws_frames_total/out/201":       a.Renewed,
		"voxilian_ws_frames_total/in/102":        a.Movement.Attempted,
		"voxilian_ws_frames_total/in/103":        a.Swings,
		"voxilian_ws_frames_total/in/109":        a.Transfers,
		"voxilian_ws_frames_total/in/117":        a.ChatSent + a.Balances,
		"voxilian_persistence_total/change/ok":   a.Balances,
		"voxilian_persistence_total/transfer/ok": a.Transfers,
	} {
		got, ok := s.Server.Counters[key]
		if !ok || got != uint64(want) {
			return fmt.Errorf("delivery mismatch for %s: got %d, want %d", key, got, want)
		}
	}
	return nil
}

func (g *loadGroup) drain(t *testing.T, p *binaryProcess) time.Duration {
	t.Helper()
	start := time.Now()
	p.signal(t, syscall.SIGTERM, true)
	elapsed := time.Since(start)
	// The process has exited. Verify the readers also saw termination
	// before initiating any client-side cleanup.
	waitFor(t, "load sockets to close", func() bool {
		for _, a := range g.actors {
			select {
			case <-a.client.Done():
			default:
				return false
			}
		}
		return true
	})
	return elapsed
}
