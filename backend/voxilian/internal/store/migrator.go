package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/dlukt/voxilian/migrations"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// MigrationStatus is one embedded migration's deployment state.
type MigrationStatus struct {
	Version int64
	Path    string
	Applied bool
}

// MigrationReport summarizes embedded-vs-applied migration state.
// Target comes from the embedded provider, never a hardcoded constant.
type MigrationReport struct {
	Current int64
	Target  int64
	Entries []MigrationStatus
}

// Pending counts unapplied embedded migrations.
func (r MigrationReport) Pending() int {
	n := 0
	for _, e := range r.Entries {
		if !e.Applied {
			n++
		}
	}
	return n
}

// Migrator runs embedded goose migrations over PostgreSQL. Construct via
// OpenMigrator; it owns its *sql.DB until Close.
type Migrator struct {
	db       *sql.DB
	provider *goose.Provider
}

// The pgx parser can include the entire DSN and PostgreSQL can include
// data values in error details. Keep diagnostics to local operation
// names, cancellation and SQLSTATE.
func migrationError(stage string, err error) error {
	for _, reason := range []error{context.DeadlineExceeded, context.Canceled, ErrWorldInUse} {
		if errors.Is(err, reason) {
			return fmt.Errorf("%s: %w", stage, reason)
		}
	}
	var db interface{ SQLState() string }
	if errors.As(err, &db) {
		if code := db.SQLState(); len(code) == 5 && strings.Trim(code, "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ") == "" {
			return fmt.Errorf("%s failed (SQLSTATE %s)", stage, code)
		}
	}
	return errors.New(stage + " failed")
}

// OpenMigrator connects (verifying with ctx) and builds a goose v3.28
// Provider over the embedded migration FS. No global goose state is
// touched. The DSN never appears in returned errors.
func OpenMigrator(ctx context.Context, dsn string) (*Migrator, error) {
	return (Database{DSN: dsn}).OpenMigrator(ctx)
}

// OpenMigrator gives goose the exact pgx configuration checked for
// deployment, including all failover hosts.
func (source Database) OpenMigrator(ctx context.Context) (*Migrator, error) {
	cfg, err := source.config()
	if err != nil {
		return nil, err
	}
	db := stdlib.OpenDB(*cfg.ConnConfig)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, migrationError("migrate: connect postgres", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS, goose.WithSessionLocker(releaseLocker{}))
	if err != nil {
		_ = db.Close()
		return nil, migrationError("migrate: create provider", err)
	}
	return &Migrator{db: db, provider: provider}, nil
}

// Close releases the database handle.
func (m *Migrator) Close() error {
	if err := m.db.Close(); err != nil {
		return migrationError("migrate: close", err)
	}
	return nil
}

// Up applies all pending embedded migrations. Already-current is a
// strict no-op success (important for retried init jobs).
func (m *Migrator) Up(ctx context.Context) error {
	if _, err := m.provider.Up(ctx); err != nil {
		return migrationError("migrate up", err)
	}
	return nil
}

// Down rolls back exactly one currently applied migration.
func (m *Migrator) Down(ctx context.Context) error {
	if _, err := m.provider.Down(ctx); err != nil {
		return migrationError("migrate down", err)
	}
	return nil
}

// Status reports current/target plus per-migration applied state.
func (m *Migrator) Status(ctx context.Context) (MigrationReport, error) {
	// Status wraps even its read operations in the provider's locker.
	// Keep inspection of an initialized schema available to live operators.
	reader, err := goose.NewProvider(goose.DialectPostgres, m.db, migrations.FS)
	if err != nil {
		return MigrationReport{}, migrationError("migrate status: provider", err)
	}
	current, target, err := reader.GetVersions(ctx)
	if err != nil {
		return MigrationReport{}, migrationError("migrate status: versions", err)
	}
	stats, err := reader.Status(ctx)
	if err != nil {
		return MigrationReport{}, migrationError("migrate status", err)
	}
	rep := MigrationReport{Current: current, Target: target}
	for _, s := range stats {
		rep.Entries = append(rep.Entries, MigrationStatus{
			Version: s.Source.Version,
			Path:    filepath.Base(s.Source.Path),
			Applied: s.State == goose.StateApplied,
		})
	}
	return rep, nil
}
