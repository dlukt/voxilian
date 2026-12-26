package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Open creates a checked pool for a command. Keep connection errors
// private because they can contain credentials from the input DSN.
func Open(ctx context.Context, dsn string, metrics prometheus.Registerer) (*PGStore, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, errors.New("store: invalid database configuration")
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, errors.New("store: database unavailable")
	}
	st, err := New(pool, metrics)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return st, nil
}
func (s *PGStore) Ping(ctx context.Context) error {
	if s.world != nil {
		if err := s.world.probe(ctx); err != nil {
			return err
		}
	}
	return s.pool.Ping(ctx)
}

func (s *PGStore) Close() {
	s.pool.Close()
	if s.world != nil {
		s.world.close()
	}
}
