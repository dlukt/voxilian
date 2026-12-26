package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/world"
)

// One admitted write can outlive a cell. Model the reliable writer's
// definitive completion with an explicit release per physical frame.
type heldFragment struct {
	message proto.ChunkFragment
	release chan error
}
type heldTerrainWriter struct {
	OutboundProducer
	admitted chan heldFragment
}

func (p heldTerrainWriter) SendCritical(ctx context.Context, sid session.ID, op, version uint16, encode func(*proto.Encoder) error) error {
	if sid != 5 || op != proto.OpcodeChunkFragment || version != proto.MessageVersion1 {
		return errors.New("wrong terrain envelope")
	}
	e := proto.NewEncoder()
	if err := encode(e); err != nil {
		return err
	}
	b, err := e.Bytes()
	if err != nil {
		return err
	}
	m, err := proto.DecodeChunkFragment(proto.NewDecoder(b))
	if err != nil {
		return err
	}
	held := heldFragment{message: m, release: make(chan error, 1)}
	select {
	case p.admitted <- held:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-held.release:
		return err
	case <-time.After(4 * time.Second):
		return context.DeadlineExceeded
	}
}
func (p heldTerrainWriter) next(t *testing.T, c world.CellCoord, index uint32) heldFragment {
	t.Helper()
	select {
	case h := <-p.admitted:
		if h.message.Cell != proto.Cell(c) || h.message.ChunkIdx != index || len(h.message.Bytes) == 0 {
			t.Fatal(c, index, h.message.Cell, h.message.ChunkIdx)
		}
		return h
	case <-time.After(3 * time.Second):
		t.Fatal("missing chunk", c, index)
	}
	return heldFragment{}
}

func TestLiveTerrainProgress(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	now := worldRuntimeBase
	tick := uint32(90)
	stream, err := NewTerrainStream(w, func() uint32 { return tick })
	if err != nil {
		t.Fatal(err)
	}
	stream.now = func() time.Time { return now }
	paced := make(chan time.Duration, 10)
	stream.wait = func(ctx context.Context, d time.Duration) error {
		paced <- d
		tick++
		now = now.Add(50 * time.Millisecond)
		return ctx.Err()
	}
	p := heldTerrainWriter{admitted: make(chan heldFragment)}
	worker := newTerrainSender(stream, 5, p, terrainBudget{tick: tick, count: 8})
	done := make(chan error, 1)
	go func() { done <- worker.run() }()
	defer worker.cancel()
	a, b, c := world.CellCoord{}, world.CellCoord{X: 1}, world.CellCoord{X: 2}
	worker.replace(SubscriptionDelta{Entered: []world.CellCoord{a, b}})
	first := p.next(t, a, 0)
	select {
	case d := <-paced:
		if d <= 0 {
			t.Fatal("zero wait")
		}
	default:
		t.Fatal("reset budget at 219")
	}
	worker.replace(SubscriptionDelta{Entered: []world.CellCoord{c}, Exited: []world.CellCoord{b}})
	first.release <- nil
	for n := uint32(1); n < 4; n++ {
		p.next(t, a, n).release <- nil
	}
	stale := p.next(t, c, 0)
	// A backlog of rapid coverage swaps must collapse to active work,
	// including when a previously removed cell comes back immediately.
	for range 500 {
		worker.replace(SubscriptionDelta{Entered: []world.CellCoord{b}, Exited: []world.CellCoord{c}})
		worker.replace(SubscriptionDelta{Entered: []world.CellCoord{c}, Exited: []world.CellCoord{b}})
	}
	stale.release <- nil
	for n := range uint32(4) {
		p.next(t, c, n).release <- nil
	}
	select {
	case <-paced:
	default:
		t.Fatal("ninth live frame exceeded tick budget")
	}
	worker.cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("idle sender leaked")
	}
}

func TestLiveTerrainCancelsObsoleteWait(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	tick := uint32(3)
	stream, err := NewTerrainStream(w, func() uint32 { return tick })
	if err != nil {
		t.Fatal(err)
	}
	waiting := make(chan struct{})
	stream.wait = func(ctx context.Context, d time.Duration) error {
		close(waiting)
		<-ctx.Done()
		tick++
		return ctx.Err()
	}
	p := heldTerrainWriter{admitted: make(chan heldFragment)}
	worker := newTerrainSender(stream, 5, p, terrainBudget{tick: tick, count: 8})
	done := make(chan error, 1)
	go func() { done <- worker.run() }()
	defer worker.cancel()
	a, b := world.CellCoord{}, world.CellCoord{X: 1}
	worker.replace(SubscriptionDelta{Entered: []world.CellCoord{a}})
	select {
	case <-waiting:
	case <-time.After(time.Second):
		t.Fatal("first wait")
	}
	worker.replace(SubscriptionDelta{Entered: []world.CellCoord{b}, Exited: []world.CellCoord{a}})
	denied := errors.New("write failure")
	p.next(t, b, 0).release <- denied
	select {
	case err := <-done:
		if !errors.Is(err, denied) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("lost write failure")
	}
}

func TestLiveTerrainBoundAndShutdown(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewTerrainStream(w, func() uint32 { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	p := heldTerrainWriter{admitted: make(chan heldFragment)}
	worker := newTerrainSender(s, 5, p, terrainBudget{})
	defer worker.cancel()
	cells, err := BaseAOICells(world.CellCoord{})
	if err != nil {
		t.Fatal(err)
	}
	if err = worker.replace(SubscriptionDelta{Entered: cells}); err != nil {
		t.Fatal(err)
	}
	if err = worker.replace(SubscriptionDelta{Entered: []world.CellCoord{{X: 8}}}); err == nil {
		t.Fatal("unbounded coverage")
	}
	done := make(chan error, 1)
	go func() { done <- worker.run() }()
	held := p.next(t, cells[0], 0)
	worker.cancel()
	select {
	case <-done:
		t.Fatal("abandoned admitted write")
	default:
	}
	held.release <- nil
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("sender did not drain")
	}
	if err = worker.replace(SubscriptionDelta{Entered: cells}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
