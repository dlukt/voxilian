package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/dlukt/voxilian/internal/store/gen"
)

// Goose can commit several migrations on one connection. Use that
// same session for exclusion so losing it cannot leave a writer alive
// on a second connection after the lock has already gone away.
type releaseLocker struct{}

func (releaseLocker) SessionLock(ctx context.Context, conn *sql.Conn) error {
	return releaseLock(ctx, conn, (*gen.Queries).TryLockRelease, ErrWorldInUse)
}

func (releaseLocker) SessionUnlock(ctx context.Context, conn *sql.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return releaseLock(ctx, conn, (*gen.Queries).UnlockRelease, errors.New("store: deployment lock lost"))
}

func releaseLock(ctx context.Context, conn *sql.Conn, op func(*gen.Queries, context.Context) (bool, error), rejected error) error {
	return conn.Raw(func(raw any) error {
		db, ok := raw.(*stdlib.Conn)
		if !ok {
			return driver.ErrBadConn
		}
		ok, err := op(gen.New(db.Conn()), ctx)
		if err != nil {
			// Discard a session whose lock state is uncertain. Returning it
			// to the pool could keep the offline lock alive indefinitely.
			return errors.Join(driver.ErrBadConn, err)
		}
		if !ok {
			return rejected
		}
		return nil
	})
}
