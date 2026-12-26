package store

import (
	"context"
	"crypto/tls"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Database supplies the connection policy for every command.
// Parse once and use that validated configuration for the actual dial.
type Database struct {
	DSN                string
	RequireVerifiedTLS bool
}

var ErrDatabaseTLS = errors.New("store: production requires verified PostgreSQL TLS on every host")

func (db Database) config() (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(db.DSN)
	if err != nil {
		return nil, errors.New("store: invalid database configuration")
	}
	if db.RequireVerifiedTLS {
		secure := func(host string, c *tls.Config) bool {
			return c != nil && !c.InsecureSkipVerify && host != "" && c.ServerName == host
		}
		c := cfg.ConnConfig
		if !secure(c.Host, c.TLSConfig) {
			return nil, ErrDatabaseTLS
		}
		for _, alternate := range c.Fallbacks {
			if !secure(alternate.Host, alternate.TLSConfig) {
				return nil, ErrDatabaseTLS
			}
		}
	}
	return cfg, nil
}

// Open creates a checked pool for a command. Keep connection errors
// private because they can contain credentials from the input DSN.
func Open(ctx context.Context, dsn string, metrics prometheus.Registerer) (*PGStore, error) {
	return (Database{DSN: dsn}).Open(ctx, metrics)
}

// Open checks the deployment policy before opening any sockets.
func (db Database) Open(ctx context.Context, metrics prometheus.Registerer) (*PGStore, error) {
	cfg, err := db.config()
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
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
