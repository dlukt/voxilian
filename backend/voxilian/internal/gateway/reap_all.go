package gateway

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dlukt/voxilian/internal/session"
)

const shutdownCause = "shutdown"

var errOrphanedPresence = errors.New("gateway: world presence without owning session")

// ReapAll runs after sealing the gateway and joining admitted handlers,
// raw disconnects and ticks. Include retained sessions whose sockets have
// already gone away. The caller owns transport closure after the flush.
func (re *SessionReaper) ReapAll(ctx context.Context) error {
	var failure error
	backoff := 10 * time.Millisecond
	for {
		if err := ctx.Err(); err != nil {
			return errors.Join(err, failure)
		}
		ids := re.registry.IDs()
		if len(ids) == 0 {
			if re.presence.Len() != 0 {
				return errOrphanedPresence
			}
			return nil
		}
		failure = re.retireBatch(ctx, ids)
		if failure == nil {
			continue
		}
		if errors.Is(failure, errOrphanedPresence) {
			return failure
		}
		// Only still-registered sessions can appear on the next pass.
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), failure)
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, 250*time.Millisecond)
	}
}

func (re *SessionReaper) retireBatch(ctx context.Context, ids []session.ID) error {
	var workers sync.WaitGroup
	var next atomic.Int64
	errs := make([]error, len(ids))
	for range min(4, len(ids)) {
		workers.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= len(ids) {
					return
				}
				errs[i] = re.reap(ctx, ids[i], shutdownCause)
			}
		})
	}
	workers.Wait()
	// Report a representative cause without growing the diagnostic for
	// every player on an unavailable database.
	var first error
	for _, err := range errs {
		if errors.Is(err, errOrphanedPresence) {
			return err
		}
		if first == nil {
			first = err
		}
	}
	return first
}
