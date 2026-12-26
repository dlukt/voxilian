package gateway

import (
	"fmt"
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func stopFixture(t *testing.T, hz int) (*fanoutFixture, session.ID, session.ID) {
	t.Helper()
	f := newFanoutFixture(t, hz)
	a, b := f.addSession(DefaultOutboundPolicy()), f.addSession(DefaultOutboundPolicy())
	f.activate(a, 101, 1001, world.CellCoord{})
	f.activate(b, 102, 2001, world.CellCoord{})
	f.source.put(EntityPresentation{EntityID: 1001, Kind: 2, Proto: 7})
	f.source.put(EntityPresentation{EntityID: 2001, Kind: 2, Proto: 7})
	f.bootstrap(a)
	f.bootstrap(b)
	return f, a, b
}

func TestFanoutStopAnchor(t *testing.T) {
	for _, hz := range []int{7, 20, 60, 120} {
		t.Run(fmt.Sprint(hz), func(t *testing.T) {
			f, a, b := stopFixture(t, hz)
			stride := uint32((hz + 9) / 10)
			tick := uint32(math.MaxUint32 - 1)
			f.move(1001, world.Vec3{X: 1}, 2, 35, tick, 98)
			f.move(1001, world.Vec3{X: 2}, 9, 0, tick+1, 99)
			f.fanout.OnMovementTick(tick + 1)
			f.drainPump()
			if got := len(stateMoves(t, f.prods[a].snapshot())); stride > 1 && got != 1 || stride == 1 && got != 2 {
				t.Fatal("rate", got)
			}
			if stride > 2 {
				f.move(1001, world.Vec3{X: 2}, 10, 0, tick+2, 100)
				f.fanout.OnMovementTick(tick + stride - 1)
				f.drainPump()
				if len(stateMoves(t, f.prods[a].snapshot())) != 1 {
					t.Fatal("early stop")
				}
			}
			f.fanout.OnMovementTick(tick + stride)
			f.fanout.OnMovementTick(tick + stride + 1)
			f.drainPump()
			for _, sid := range []session.ID{a, b} {
				got := stateMoves(t, f.prods[sid].snapshot())
				anchor := uint32(99)
				angle := uint16(9)
				if stride > 2 {
					anchor, angle = 100, 10
				}
				if sid == b {
					anchor = 0
				}
				if len(got) != 2 || got[1].Pos.X != 2000 || got[1].Speed != 0 || got[1].Angle != angle || got[1].LastProcessedInputSeq != anchor {
					t.Fatal("missing or repeated stop", sid, got)
				}
			}
			if stride > 1 {
				f.move(1001, world.Vec3{X: 3}, 11, 35, tick+stride+1, 101)
				f.drainPump()
				if got := stateMoves(t, f.prods[a].snapshot()); len(got) != 2 {
					t.Fatal("charged wrong emission tick", got)
				}
			}
		})
	}
}

func TestCellSnapshotSupersedesDeferredObserverStop(t *testing.T) {
	f, a, b := stopFixture(t, 60)
	f.move(1001, world.Vec3{X: 1}, 1, 35, 1, 7)
	f.move(1001, world.Vec3{X: 2}, 2, 0, 2, 8)
	f.drainPump()
	snap, err := f.presence.Snapshot(b)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.fanout.introduceCells(snap, []world.CellCoord{{}}, []EntityPresentation{{EntityID: 1001, Kind: 2, Proto: 7, Tick: 3, Position: world.Vec3{X: 3}}}); err != nil {
		t.Fatal(err)
	}
	f.fanout.OnMovementTick(7)
	f.drainPump()
	if got := stateMoves(t, f.prods[b].snapshot()); len(got) != 1 {
		t.Fatal("old observer position followed newer snapshot", got)
	}
	if got := stateMoves(t, f.prods[a].snapshot()); len(got) != 2 || got[1].LastProcessedInputSeq != 8 {
		t.Fatal("lost owner acknowledgement", got)
	}
}

func TestFanoutStopSuperseded(t *testing.T) {
	for _, what := range []string{"resume", "retire", "remap"} {
		t.Run(what, func(t *testing.T) {
			f, a, b := stopFixture(t, 60)
			f.move(1001, world.Vec3{X: 1}, 1, 35, 1, 7)
			f.move(1001, world.Vec3{X: 2}, 2, 0, 2, 8)
			f.drainPump()
			switch what {
			case "resume":
				f.move(1001, world.Vec3{X: 3}, 3, 35, 3, 9)
			case "retire":
				if err := f.fanout.RemovePresence(t.Context(), a, 1001); err != nil {
					t.Fatal(err)
				}
			case "remap":
				f.fanout.OnMovement(sim.MovementUpdate{Tick: 3, EntityID: 1001, Position: world.Vec3{X: 4}, Remapped: true})
			}
			f.fanout.OnMovementCutoff(3)
			f.fanout.OnMovementTick(40)
			f.drainPump()
			for _, sid := range []session.ID{a, b} {
				for _, m := range stateMoves(t, f.prods[sid].snapshot()) {
					if m.Pos.X == 2000 {
						t.Fatal("stale stop", sid, m)
					}
				}
			}
		})
	}
}

func TestFanoutStopCutoff(t *testing.T) {
	for _, hz := range []int{7, 20, 60, 120} {
		t.Run(fmt.Sprint(hz), func(t *testing.T) {
			f, a, b := stopFixture(t, hz)
			stride := uint32((hz + 9) / 10)
			last := uint32(math.MaxUint32)
			f.move(1001, world.Vec3{X: 1}, 1, 35, last, 7)
			// The public tick may freeze immediately after a move.
			// Send a newer stop at the very same tick.
			f.move(1001, world.Vec3{X: 2}, 2, 0, last, 8)
			f.fanout.OnMovementCutoff(last)
			f.fanout.OnMovementCutoff(last)
			f.drainPump()
			for _, sid := range []session.ID{a, b} {
				got := stateMoves(t, f.prods[sid].snapshot())
				var anchor uint32
				if sid == a {
					anchor = 8
				}
				if len(got) != 2 || got[1].Pos.X != 2000 || got[1].Speed != 0 || got[1].LastProcessedInputSeq != anchor {
					t.Fatal("missing or repeated final stop", sid, got)
				}
			}
			if stride > 1 {
				f.move(1001, world.Vec3{X: 3}, 3, 35, last+stride-1, 9)
				f.fanout.OnMovementCutoff(last + stride - 1)
				f.drainPump()
				if len(stateMoves(t, f.prods[a].snapshot())) != 2 {
					t.Fatal("bypassed limit for motion")
				}
			}
			f.move(1001, world.Vec3{X: 4}, 4, 35, last+stride, 10)
			f.fanout.OnMovementTick(last + stride)
			f.drainPump()
			if got := stateMoves(t, f.prods[a].snapshot()); len(got) != 3 || got[2].Pos.X != 4000 {
				t.Fatal("recovery", got)
			}
		})
	}
}
