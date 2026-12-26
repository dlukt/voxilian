//go:build unix

package service

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

// Additional observers have their own stationary locations outside
// the walkers' 16 m guard square. They share the original AOI.
func viewerStart(i int) proto.Position {
	// Stay on the open plaza strips inside the ramparts.
	return proto.Position{X: -7500 + 1000*int32(i%16), Z: [4]int32{17250, 18250, -17250, -18250}[i/16]}
}

func viewerHandles(v loadtest.View, n int) ([]uint32, bool) {
	ids := make([]uint32, n)
	for h, e := range v.Entities {
		if e.Kind != sim.KindPlayer {
			continue
		}
		for i := range n {
			if e.Pos == viewerStart(i) {
				if h == 0 || e.Entity != h || ids[i] != 0 {
					return nil, false
				}
				ids[i] = h
			}
		}
	}
	return ids, !slices.Contains(ids, uint32(0))
}

func retiredViewers(v loadtest.View, old []uint32) bool {
	for i, h := range old {
		if _, ok := v.Entities[h]; ok {
			return false
		}
		for _, e := range v.Entities {
			if e.Kind == sim.KindPlayer && e.Pos == viewerStart(i) {
				return false
			}
		}
	}
	return true
}

type viewerTrace struct {
	handles          []uint32
	removed, created uint64
}

// Every healthy player must observe each introduction and retirement,
// with handles local to that receiving session. The reconnecting player
// gets a new handle namespace and always refers to itself as 1.
func (g *loadGroup) checkViewers(t *testing.T, p *binaryProcess, old []viewerTrace) []viewerTrace {
	t.Helper()
	n := len(g.actors) - g.active
	if n == 0 || old != nil && len(old) != g.active {
		t.Fatal("invalid viewer cohort")
	}
	if sessions := sampleLoad(t, p).Gauges().Sessions; sessions != uint64(len(g.actors)) {
		t.Fatal("viewer sessions", sessions)
	}
	traces := make([]viewerTrace, g.active)
	for i := range g.actors {
		a := &g.actors[i]
		waitFor(t, "all live viewer bindings", func() bool {
			if err := a.client.Err(); err != nil {
				t.Fatal("disconnected slot", i, err)
			}
			v := a.client.View()
			ids, ok := viewerHandles(v, n)
			if !ok || playerCount(v) != len(g.actors) {
				return false
			}
			if i >= g.active {
				if v.Position != viewerStart(i-g.active) || ids[i-g.active] != 1 || v.HP <= 0 || v.Cells != 49 ||
					!packMatches(i, v, a.amount, 0) || a.entry <= 0 || a.client.EntryFrames() == 0 || len(v.Shops) == 0 {
					t.Fatal("wrong returning viewer", i, v.Stats)
				}
				return true
			}
			if old != nil {
				if v.Creates < old[i].created+uint64(n) {
					return false
				}
				for _, h := range old[i].handles {
					if _, ok := v.Entities[h]; ok {
						t.Fatal("retired viewer rebound", i, h)
					}
				}
			}
			traces[i] = viewerTrace{ids, v.Removes, v.Creates}
			return true
		})
	}
	return traces
}

func (g *loadGroup) disconnectViewers() {
	var closed sync.WaitGroup
	for i := g.active; i < len(g.actors); i++ {
		closed.Go(g.actors[i].client.Close)
	}
	closed.Wait()
}

func (g *loadGroup) checkDepartures(t *testing.T, p *binaryProcess, old []viewerTrace) {
	t.Helper()
	waitFor(t, "retired sessions", func() bool { return sampleLoad(t, p).Gauges().Sessions == uint64(g.active) })
	for i := range g.active {
		c := g.actors[i].client
		waitFor(t, "retirements on all healthy clients", func() bool {
			if err := c.Err(); err != nil {
				t.Fatal("lost healthy player", i, err)
			}
			v := c.View()
			return playerCount(v) == g.active && v.Removes >= old[i].removed+uint64(len(old[i].handles)) && retiredViewers(v, old[i].handles)
		})
	}
}

// New movement on every live socket and a new authoritative
// input frontier on every walker delimit each fault or cohort event.
func (g *loadGroup) progress(t *testing.T) {
	t.Helper()
	before := make([]loadtest.Stats, g.active)
	for i := range before {
		before[i] = g.actors[i].client.Stats()
	}
	waitFor(t, "all healthy players still receiving live movement", func() bool {
		for i, s := range before {
			c := g.actors[i].client
			if err := c.Err(); err != nil {
				t.Fatal("healthy client", i, err)
			}
			now := c.Stats()
			if now.Moves <= s.Moves || i >= 4+g.bankers && now.InputEchoes <= s.InputEchoes {
				return false
			}
		}
		return true
	})
}

// Only the test goroutine may call fatal assertions. If it aborts
// during an event, join all active work before closing any socket.
func (g *loadGroup) driveDuring(ctx context.Context, d time.Duration, seed uint64, event func()) (stageWork, error) {
	start := time.Now()
	if event == nil {
		return g.drive(ctx, start, d, seed)
	}
	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	var w stageWork
	var err error
	go func() {
		defer close(done)
		w, err = g.drive(run, start, d, seed)
	}()
	defer func() { stop(); <-done }()
	event()
	late := time.Since(start) >= d
	<-done
	if late {
		err = errors.Join(err, errors.New("viewer event exceeded play window"))
	}
	return w, err
}

func (g *loadGroup) playDuring(t *testing.T, ctx context.Context, p *binaryProcess, d time.Duration, event func()) loadStage {
	t.Helper()
	stage, err := g.measureDuring(t, ctx, p, d, 44, func() {
		g.progress(t)
		event()
		g.progress(t)
	})
	if err != nil {
		t.Fatal(err)
	}
	return stage
}
