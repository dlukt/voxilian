package store

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dlukt/voxilian/internal/store/gen"
)

var (
	ErrWorldInUse    = errors.New("store: another server owns this world")
	ErrWorldReplaced = errors.New("store: world ownership lost, restart from materialized state")
	errClaim         = errors.New("store: cannot establish world ownership")
)

// The dedicated connection keeps the world claimed across idle pool
// recycling. Every data connection independently holds the same shared
// lock so losing just the monitor cannot authorize a replacement.
type worldClaim struct {
	epoch pgtype.UUID
	lost  chan struct{}
	once  sync.Once

	mu     sync.Mutex
	guard  *pgx.Conn
	closed bool
	config *pgx.ConnConfig
}

// ClaimWorld is a single-threaded startup transition after read-only
// verification and before publishing the store to workers. No connection
// from the original pool may be used for gameplay.
func (s *PGStore) ClaimWorld(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.world != nil {
		select {
		case <-s.world.lost:
			return ErrWorldReplaced
		default:
			return ErrWorldInUse
		}
	}
	cfg := s.pool.Config()
	w := &worldClaim{lost: make(chan struct{}), config: cfg.ConnConfig.Copy()}
	c, err := pgx.ConnectConfig(ctx, w.config.Copy())
	if err != nil {
		return errors.Join(ctx.Err(), errClaim)
	}
	w.guard = c
	defer func() {
		if s.world != w {
			w.close()
		}
	}()
	if err := w.claim(ctx); err != nil {
		if errors.Is(err, ErrWorldInUse) {
			return err
		}
		return errors.Join(ctx.Err(), errClaim)
	}
	prev := cfg.AfterConnect
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		if prev != nil {
			if err := prev(ctx, conn); err != nil {
				return err
			}
		}
		return w.verify(ctx, conn)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return errors.Join(ctx.Err(), errClaim)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return errors.Join(ctx.Err(), errClaim)
	}
	s.pool.Close()
	s.pool, s.world = pool, w
	return nil
}

func (w *worldClaim) claim(ctx context.Context) error {
	return pgx.BeginFunc(ctx, w.guard, func(tx pgx.Tx) error {
		q := gen.New(tx)
		ok, err := q.TryClaimWorld(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return ErrWorldInUse
		}
		w.epoch, err = q.ReplaceWorldOwner(ctx)
		if err != nil {
			return err
		}
		// The session lock outlives the transaction lock. Acquire it on
		// this very connection before commit so there is no ownership gap.
		return q.HoldWorld(ctx)
	})
}

func (w *worldClaim) verify(parent context.Context, c *pgx.Conn) error {
	select {
	case <-w.lost:
		return ErrWorldReplaced
	default:
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	q := gen.New(c)
	if err := q.HoldWorld(ctx); err != nil {
		return errors.Join(ctx.Err(), errClaim)
	}
	// Use a separate statement after acquiring the lock for a current
	// snapshot if another process was committing a replacement.
	ok, err := q.OwnsWorld(ctx, w.epoch)
	if err != nil {
		return errors.Join(ctx.Err(), errClaim)
	}
	if !ok {
		w.once.Do(func() { close(w.lost) })
		return ErrWorldReplaced
	}
	return nil
}

func (w *worldClaim) probe(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return errClaim
	}
	select {
	case <-w.lost:
		return ErrWorldReplaced
	default:
	}
	if w.guard != nil {
		if err := w.guard.Ping(ctx); err == nil {
			return nil
		}
		_ = w.guard.Close(ctx)
		w.guard = nil
		return errors.Join(ctx.Err(), errClaim)
	}
	c, err := pgx.ConnectConfig(ctx, w.config.Copy())
	if err != nil {
		return errors.Join(ctx.Err(), errClaim)
	}
	if err := w.verify(ctx, c); err != nil {
		_ = c.Close(ctx)
		return err
	}
	w.guard = c
	return nil
}

func (w *worldClaim) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.guard != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = w.guard.Close(ctx)
		w.guard = nil
	}
}

// OwnershipLost closes only on positive evidence that another process
// replaced this one. Transient connectivity loss uses normal PG gating.
func (s *PGStore) OwnershipLost() <-chan struct{} {
	if s.world == nil {
		return nil
	}
	return s.world.lost
}
