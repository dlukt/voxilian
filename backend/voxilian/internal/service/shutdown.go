package service

import (
	"context"
	"errors"
	"sync"

	"github.com/dlukt/voxilian/internal/store"
)

// game owns the world from successful composition through database
// release, including a failed worker start. No listener runs until
// start returns. The coordinator that starts it initiates shutdown.
type game struct {
	*workers
	edge    *gameEdge
	running bool

	once   sync.Once
	closed chan struct{}
	result error
}

func newGame(r *worldRuntime) (*game, error) {
	edge, err := r.newEdge()
	if err != nil {
		return nil, err
	}
	return &game{workers: &workers{worldRuntime: r}, edge: edge, closed: make(chan struct{})}, nil
}

func (g *game) start(ctx context.Context) error {
	if err := g.workers.start(ctx); err != nil {
		return err
	}
	g.running = true
	return nil
}

// shutdown uses one caller deadline across phases. On expiry the
// coordinator reports failure immediately, while the sole cleanup
// goroutine still owns the ordered joins and resource release. A
// repeated call observes the same terminal result.
func (g *game) shutdown(ctx context.Context) error {
	coordinator := false
	g.once.Do(func() {
		coordinator = true
		g.stopBackground()
		g.edge.StopAdmission()
		go g.finish(ctx)
	})
	select {
	case <-g.closed:
		return g.result
	default:
	}
	select {
	case <-g.closed:
		return g.result
	case <-ctx.Done():
		if coordinator {
			g.abort()
			_ = g.edge.CloseConnections(ctx)
		}
		return ctx.Err()
	}
}

func (g *game) finish(ctx context.Context) {
	defer close(g.closed)
	if g.running {
		g.result = g.flush(ctx)
	}
	// On failure we still have to stop serving. Interrupt the transports
	// even on an already-expired budget, including detached readers.
	if err := g.edge.CloseConnections(ctx); err != nil {
		g.result = errors.Join(g.result, err)
	}
	if g.result == nil {
		g.executors.stop()
		g.result = g.executors.wait(ctx)
	}
	g.abort()
	join := context.Background()
	_ = g.edge.WaitIdle(join)
	_ = g.edge.CloseConnections(join)
	_ = g.wait(join)
	// An abort can skip the graceful barrier. On-demand jobs own their
	// own bounded I/O and must release it before the pool goes away.
	_ = g.mobs.DrainContext(join)
	_ = g.players.DrainTransfers(join)
	_ = g.players.DrainChanges(join)
	g.live.Close()
	g.environment.close()
	select {
	case err := <-g.fatal:
		g.result = errors.Join(g.result, err)
	default:
	}
	if err := ctx.Err(); err != nil {
		g.result = errors.Join(g.result, err)
	}
}

func (g *game) flush(ctx context.Context) error {
	// Keep downstream receivers alive until all producers have delivered
	// their receipts. Quiesce can retry frozen work on the owner mailbox.
	steps := []struct {
		name string
		run  func(context.Context) error
	}{
		{"background work", g.background.wait},
		{"session requests", g.edge.WaitIdle},
		{"quiescence", g.players.Quiesce},
		{"death", g.deaths.Drain},
		{"portal", g.portals.Drain},
		{"penalty", g.penalties.Drain},
		{"mob defeat", g.mobs.DrainContext},
		{"transfer", g.players.DrainTransfers},
		{"character change", g.players.DrainChanges},
		{"player retirement", g.edge.reaper.ReapAll},
		{"final save", g.saver.FlushAll},
	}
	for _, step := range steps {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-g.store.OwnershipLost():
			return store.ErrWorldReplaced
		default:
		}
		if err := step.run(ctx); err != nil {
			// Avoid propagating database and network errors into process logs.
			return errors.Join(ctx.Err(), errors.New("service: shutdown failed during "+step.name))
		}
	}
	return ctx.Err()
}
