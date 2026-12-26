package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

type walkingPolicy struct {
	mode       stepMode
	generation uint64
}

func (p *walkingPolicy) read() (bool, bool, uint64) {
	return p.mode == stepActive, p.mode != stepHeld, p.generation
}

type walkingSink struct {
	moves   []MovementUpdate
	ticks   []uint32
	cutoffs []int
}

func (s *walkingSink) OnMovement(u MovementUpdate) { s.moves = append(s.moves, u) }
func (s *walkingSink) OnMovementTick(tick uint32)  { s.ticks = append(s.ticks, tick) }
func (s *walkingSink) OnMovementCutoff(uint32)     { s.cutoffs = append(s.cutoffs, len(s.moves)) }

func sendControl(e *Engine, id EntityID, intent MoveIntent) (MoveDisposition, error) {
	cmd := ingressMove{id: id, intent: intent, res: make(chan ingressMoveResult, 1)}
	e.executeIngress(cmd)
	r := <-cmd.res
	return r.disp, r.err
}
func walkControl(t *testing.T, e *Engine, id EntityID, seq uint32, dirs uint8) {
	t.Helper()
	if d, err := sendControl(e, id, MoveIntent{InputSeq: seq, HeldDirs: dirs}); err != nil || d != MoveAccepted {
		t.Fatal(d, err)
	}
}

func TestWalkingControlTransitions(t *testing.T) {
	gate := &walkingPolicy{mode: stepActive}
	sink := &walkingSink{}
	e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(4), Clock: newManualClock(), Policy: gate.read, Movement: sink})
	id := personalPlayer(t, e, 60)
	p := entOf(t, e, id)
	walkControl(t, e, id, 1, MoveDirRight)
	e.runPulse()
	first := p.position
	if first.X <= 0 || p.speed == 0 {
		t.Fatal(p.snapshot())
	}
	walkControl(t, e, id, 2, MoveDirRight)
	gate.mode, gate.generation = stepWalking, 1
	e.runPulse()
	if p.position != first || p.speed != 0 || p.lastProcessedSeq != 1 || p.hasPending || p.activeHeldDirs != 0 {
		t.Fatal("replayed input", p.snapshot())
	}
	if len(sink.moves) != 2 || sink.moves[1].Speed != 0 || sink.moves[1].Tick != 1 || len(sink.cutoffs) != 1 || sink.cutoffs[0] != 2 {
		t.Fatal("unpublished cutoff", sink)
	}
	if d, err := sendControl(e, id, MoveIntent{InputSeq: 2}); err != nil || d != MoveDuplicate {
		t.Fatal("lost frontier", d, err)
	}
	walkControl(t, e, id, 3, MoveDirLeft)
	e.runPulse()
	if p.position.X >= first.X || p.lastProcessedSeq != 3 {
		t.Fatal("walk ignored", p.snapshot())
	}
	gate.mode = stepHeld
	if _, err := sendControl(e, id, MoveIntent{InputSeq: 4}); !errors.Is(err, ErrPersistenceUnavailable) {
		t.Fatal(err)
	}
	e.runPulse()
	if e.CurrentTick() != 3 || p.speed != 0 || len(sink.cutoffs) != 2 || sink.cutoffs[1] != 4 {
		t.Fatal("hold", p.snapshot(), sink)
	}
	// The first observation of recovery can be an input, before any pulse.
	gate.mode = stepActive
	walkControl(t, e, id, 4, MoveDirRight)
	e.runPulse()
	now := p.position
	if now != first || p.lastProcessedSeq != 4 || p.speed == 0 {
		t.Fatal("lost recovery input", p.snapshot())
	}
	gate.generation++ // a full outage between observations
	e.runPulse()
	if p.position != now || p.speed != 0 || len(sink.cutoffs) != 4 {
		t.Fatal("missed outage", p.snapshot(), sink)
	}
}

func TestWalkingParkedControl(t *testing.T) {
	for _, park := range []string{"retire", "migration"} {
		t.Run(park, func(t *testing.T) {
			gate := &walkingPolicy{mode: stepActive}
			e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(4), Clock: newManualClock(), Policy: gate.read})
			id := personalPlayer(t, e, 60)
			p := entOf(t, e, id)
			walkControl(t, e, id, 1, MoveDirRight)
			e.runPulse()
			pos := p.position
			var rollback func()
			if park == "retire" {
				walkControl(t, e, id, 2, MoveDirRight)
				ticket, err := e.BeginRetirement(p.characterID, id, func(CharacterCheckpoint) error { return nil })
				if err != nil {
					t.Fatal(err)
				}
				rollback = func() {
					if err := e.FinishRetirement(ticket, false); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				dst := world.Vec3{X: -1}
				if _, err := e.registry.beginHandoff(id, OwnerRef{Cell: p.cell, Generation: p.generation}, world.CellCoord{X: -1}, dst); err != nil {
					t.Fatal(err)
				}
				walkControl(t, e, id, 2, MoveDirRight)
				rollback = func() { e.registry.abortHandoff(id) }
			}
			gate.mode = stepHeld
			e.runPulse()
			gate.mode = stepActive
			e.runPulse()
			rollback()
			e.runPulse()
			if p.position != pos || p.lastProcessedSeq != 1 || p.speed != 0 {
				t.Fatal("rollback restored stale movement", p.snapshot())
			}
			if d, err := sendControl(e, id, MoveIntent{InputSeq: 2}); d != MoveDuplicate || err != nil {
				t.Fatal(d, err)
			}
		})
	}
}
