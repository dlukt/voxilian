package persist

import (
	"context"
	"errors"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
)

// RetirePlayer runs under the session account lock, including during
// drain. The gateway must still remove presence and then call Release.
// The owner's ticket protects this incarnation while disk I/O runs.
func (p *Players) RetirePlayer(parent context.Context, id int64, entity sim.EntityID) (result error) {
	defer func() { p.observed("retirement", result) }()
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	var ticket sim.Retirement
	for {
		var err error
		ticket, err = p.engine.EnqueueBeginRetirement(ctx, sim.CharacterID(id), entity, p.recordCheckpoint)
		if err == nil {
			break
		}
		if !errors.Is(err, sim.ErrPlayerBusy) && !errors.Is(err, sim.ErrSimIngressFull) {
			return p.checkpointError(ctx, id, entity, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	key := deathCharacterKey(id)
	var err error
	if ticket.Recovery {
		err = p.saver.BlockForRecovery(ctx, key)
	} else {
		err = p.saver.FlushKey(ctx, key)
	}
	if err != nil {
		err = p.checkpointError(ctx, id, entity, err)
	}
	// The caller can time out during the write. Roll back or remove on
	// the owner before returning, even when the transport is already gone.
	finish, stop := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer stop()
	complete := retryOwner(finish, func() error {
		return p.engine.EnqueueFinishRetirement(finish, ticket, err == nil)
	})
	return errors.Join(err, complete)
}
