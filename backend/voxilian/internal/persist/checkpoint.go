package persist

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
)

type checkpointReceipt struct {
	revision int64
	image    sim.CharacterCheckpoint
}

func (r checkpointReceipt) matches(v sim.CharacterCheckpoint, state sim.SaverEntrySnapshot) bool {
	w := r.image
	return !state.Dirty && !state.InFlight && !state.Blocked && r.revision == state.KnownRevision && w.Entity.ID == v.Entity.ID &&
		w.Entity.CharacterID == v.Entity.CharacterID && w.Entity.Position == v.Entity.Position && w.Vitals == v.Vitals && w.Karma == v.Karma && w.Flags == v.Flags &&
		bytes.Equal(w.Advancement, v.Advancement) && slices.Equal(w.Spells, v.Spells) && slices.Equal(w.Skills, v.Skills)
}

// recordCheckpoint is called on the simulation owner. Publish the exact
// capture now, before a subsequent action can acquire a newer generation.
// All conversion, JSON work and PG calls run on the off-owner write path.
func (p *Players) recordCheckpoint(v sim.CharacterCheckpoint) error {
	id := int64(v.Entity.CharacterID)
	key := deathCharacterKey(id)
	state, err := p.saver.Inspect(key)
	if err != nil {
		return err
	}
	p.mu.Lock()
	last := p.acknowledged[id]
	p.mu.Unlock()
	if last.matches(v, state) {
		return nil
	}
	return p.saver.MarkDirty(key, func(ctx context.Context, rev int64) (int64, error) {
		snap, err := checkpointImage(v)
		if err != nil {
			return 0, err
		}
		job, err := NewCharacterSnapshotJob(p.store, snap)
		if err != nil {
			return 0, err
		}
		next, err := job.Write(ctx, rev)
		if err == nil {
			p.mu.Lock()
			p.acknowledged[id] = checkpointReceipt{next, v}
			p.mu.Unlock()
		}
		return next, err
	})
}

func (p *Players) checkpointError(ctx context.Context, id int64, entity sim.EntityID, cause error) error {
	if errors.Is(cause, sim.ErrSnapshotStale) || errors.Is(cause, sim.ErrSaverReconcileRequired) || errors.Is(cause, sim.ErrSaverRevisionInvariant) {
		fence, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		var affected bool
		err := retryOwner(fence, func() error {
			var err error
			affected, err = p.engine.EnqueueFenceCheckpoint(fence, sim.CharacterID(id), entity)
			return err
		})
		if affected && p.CheckpointFailed != nil {
			p.CheckpointFailed(entity, cause)
		}
		cause = errors.Join(cause, err)
	}
	return fmt.Errorf("checkpoint character %d: %w", id, cause)
}

func (p *Players) registeredCharacters() []int64 {
	p.mu.Lock()
	ids := make([]int64, 0, len(p.roots))
	for id := range p.roots {
		if !p.retiring[id] {
			ids = append(ids, id)
		}
	}
	p.mu.Unlock()
	slices.Sort(ids)
	return ids
}

type checkpointJob struct {
	index  int
	entity sim.EntityID
	err    error
}

// SaveNow sends owner commands in stable order. Bounded workers flush
// independent keys while held players get another chance on the next
// sweep. Only one pass can collect jobs. No worker outlives the pass.
func (p *Players) SaveNow(parent context.Context) error {
	return p.checkpointPass(parent, "save_now")
}

func (p *Players) checkpointPass(parent context.Context, op string) (result error) {
	defer func() { p.observed(op, result) }()
	if !p.available() {
		return sim.ErrPersistenceUnavailable
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	select {
	case p.checkpoints <- struct{}{}:
		defer func() { <-p.checkpoints }()
	case <-ctx.Done():
		return ctx.Err()
	}
	ids := p.registeredCharacters()
	jobs := make(chan checkpointJob, len(ids))
	results := make([]error, len(ids))
	var group sync.WaitGroup
	for range min(4, len(ids)) {
		group.Go(func() {
			for job := range jobs {
				id := ids[job.index]
				err := job.err
				if err == nil {
					work, stop := context.WithTimeout(ctx, 5*time.Second)
					err = p.saver.FlushKey(work, deathCharacterKey(id))
					stop()
				}
				if errors.Is(err, sim.ErrAggregateNotTracked) {
					// Retirement may already have flushed and unregistered this job.
					p.mu.Lock()
					released := p.retiring[id] || len(p.roots[id]) == 0
					p.mu.Unlock()
					if released {
						continue
					}
				}
				if err != nil {
					results[job.index] = p.checkpointError(ctx, id, job.entity, err)
				}
			}
		})
	}
	pending := make([]int, len(ids))
	for i := range pending {
		pending[i] = i
	}
	for len(pending) > 0 && ctx.Err() == nil {
		retry := pending[:0]
		for _, i := range pending {
			if ctx.Err() != nil {
				break
			}
			ent, err := p.engine.EnqueueCheckpointPlayer(ctx, sim.CharacterID(ids[i]), p.recordCheckpoint)
			if errors.Is(err, sim.ErrPlayerBusy) || errors.Is(err, sim.ErrSimIngressFull) {
				retry = append(retry, i)
			} else if ent != 0 || err != nil {
				jobs <- checkpointJob{i, ent, err}
			}
		}
		pending = retry
		if len(pending) > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	close(jobs)
	group.Wait()
	return errors.Join(ctx.Err(), errors.Join(results...))
}

func (p *Players) RunCheckpoints(ctx context.Context, clock sim.Clock, interval time.Duration, report func(error)) error {
	if interval <= 0 || clock == nil {
		return errors.New("invalid live checkpoint clock or interval")
	}
	tick := clock.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C():
			if err := p.checkpointPass(ctx, "checkpoint"); err != nil && ctx.Err() == nil && report != nil {
				report(err)
			}
		}
	}
}
