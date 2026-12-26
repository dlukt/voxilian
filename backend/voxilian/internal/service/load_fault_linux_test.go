//go:build linux

package service

import (
	"context"
	"errors"
	"maps"
	"os"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/world"
)

func TestLoadSlowPeerPG(t *testing.T) {
	if os.Getenv("VOXILIAN_FAULT_DRILL") != "1" {
		t.Skip("requires isolated Linux slow-client drill")
	}
	for _, mode := range []uint8{world.ModeClassic, world.ModeProcedural} {
		for _, tc := range []struct {
			fault  loadtest.Fault
			reason string
		}{{loadtest.WithholdACK, "ack_lag"}, {loadtest.StallReader, "write_timeout"}} {
			t.Run(modeLabel(mode)+"/"+tc.reason, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
				defer cancel()
				cpus := loadCPUs(t)
				g := prepareWithViewers(t, ctx, mode, 24, 1, 3)
				p := limitedWorld(t, g, cpus)
				defer g.close()
				g.join(t, ctx, p, 0, g.active, 16)
				g.checkEntry(t, p)
				if err := g.arm(ctx); err != nil {
					t.Fatal(err)
				}
				a := &g.actors[g.active]
				token, err := g.credential(ctx, g.active)
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				faulty, err := loadtest.ConnectFault(ctx, p.address, a.profile, token, tc.fault)
				if err != nil {
					t.Fatal(err)
				}
				a.client, a.entry = faulty, time.Since(start)
				prior := g.checkViewers(t, p, nil)
				key := "vox_session_drops_total/" + tc.reason
				const closed = "vox_outbound_state_drops_total/closed"
				var cleared uint64
				var lost, back time.Duration
				armed := time.Now()
				stage := g.playDuring(t, ctx, p, 15*time.Second, func() {
					for {
						s := sampleLoad(t, p)
						n, ok := s.Counter(key)
						if !ok || n > 1 {
							t.Fatal("unexpected drop count", tc.reason, n)
						}
						if n == 1 {
							break
						}
						if time.Since(armed) > 10*time.Second {
							ack, _ := s.Counter("vox_session_drops_total/ack_lag")
							write, _ := s.Counter("vox_session_drops_total/write_timeout")
							full, _ := s.Counter("vox_session_drops_total/critical_queue_saturated")
							enqueue, _ := s.Counter("vox_session_drops_total/reliable_enqueue_timeout")
							t.Fatalf("unexpected drop, ACK %d write %d full %d enqueue %d sessions %d frames %d", ack, write, full, enqueue, s.Gauges().Sessions, faulty.Stats().Frames)
						}
						time.Sleep(40 * time.Millisecond)
					}
					lost = time.Since(armed)
					g.checkDepartures(t, p, prior)
					// The healthy sockets remain open. No queued state may be
					// discarded after the deliberate closure and before drain.
					cleared, _ = sampleLoad(t, p).Counter(closed)
					if tc.fault == loadtest.WithholdACK {
						select {
						case <-faulty.Done():
						case <-time.After(2 * time.Second):
							t.Fatal("ACK peer did not disconnect")
						}
						if faulty.Err() == nil || errors.Is(faulty.Err(), context.Canceled) || faulty.Stats().Frames != faulty.EntryFrames()+1024 {
							t.Fatal("ACK window", faulty.Stats().Frames-faulty.EntryFrames(), faulty.Err())
						}
					} else if faulty.Err() != nil || faulty.Stats().Frames != faulty.EntryFrames() || lost < 5*time.Second {
						t.Fatal("reader not parked for the write deadline", lost, faulty.Err())
					}
					g.disconnectViewers()
					restarted := time.Now()
					g.join(t, ctx, p, g.active, len(g.actors), 1)
					g.checkViewers(t, p, prior)
					back = time.Since(restarted)
					waitFor(t, "rejoined viewer beyond old ACK window", func() bool {
						if err := a.client.Err(); err != nil {
							t.Fatal("new session", err)
						}
						return a.client.Stats().Frames > a.client.EntryFrames()+1024
					})
				})
				w, act := stage.Server, stage.Activity
				if w.Counters[closed] != cleared {
					t.Fatal("unrelated closure", cleared, w.Counters[closed])
				}
				if bad := w.RecoveryFailures(len(g.actors), 1, tc.reason); len(bad) != 0 {
					t.Fatal(bad)
				}
				if bad := stage.activityFailures(g.active); len(bad) != 0 {
					t.Fatal(bad)
				}
				// Exactly one drop, and only the expected reason.
				for _, v := range []uint64{0, 2} {
					bad := w
					bad.Counters = maps.Clone(w.Counters)
					bad.Counters[key] = v
					if len(bad.RecoveryFailures(len(g.actors), 1, tc.reason)) == 0 {
						t.Fatal("accepted wrong number of drops", v)
					}
				}
				if len(w.RecoveryFailures(len(g.actors), 1, "")) == 0 {
					t.Fatal("ignored unexpected disconnect")
				}
				g.drain(t, p)
				audit, err := g.reconcile(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if err = audit.check(len(g.actors), act); err != nil {
					t.Fatal(err)
				}
				t.Logf("drop %s in %v, live frames %d, restored %v, cleared %d, ticks %.3f, moves %d, receipts %d/%d/%d, ledger %d coins %d", tc.reason, lost, faulty.Stats().Frames-faulty.EntryFrames(), back, cleared, w.TickHz, act.Movement.Attempted, act.Swings, act.Transfers, act.Balances, audit.Ledger, audit.InitialCoins)
			})
		}
	}
}
