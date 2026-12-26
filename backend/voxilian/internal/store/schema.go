package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"

	"github.com/dlukt/voxilian/migrations"
)

var ErrIncompatibleSchema = errors.New("store: database migrations do not match this server")

// VerifySchema compares every deployed migration to the embedded release.
// Goose's migration command can initialize a fresh version table, so serve
// uses only the source list and the database adapter's read operation.
// Closing the short-lived sql.DB returns its connection to the pgx pool.
func (s *PGStore) VerifySchema(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db := stdlib.OpenDBFromPool(s.pool)
	defer db.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		return fmt.Errorf("store: embedded migration sources: %w", err)
	}
	history, err := database.NewStore(database.DialectPostgres, goose.DefaultTablename)
	if err != nil {
		return fmt.Errorf("store: goose history: %w", err)
	}
	rows, err := history.ListMigrations(ctx, db)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: cannot read migration history", ErrIncompatibleSchema)
	}
	expected := map[int64]bool{0: true} // Goose's initial version.
	for _, source := range p.ListSources() {
		expected[source.Version] = true
	}
	for _, r := range rows {
		if !r.IsApplied || !expected[r.Version] {
			return fmt.Errorf("%w: unexpected migration %d", ErrIncompatibleSchema, r.Version)
		}
		delete(expected, r.Version)
	}
	if len(expected) != 0 {
		return fmt.Errorf("%w: missing %d migration entries", ErrIncompatibleSchema, len(expected))
	}
	return nil
}
