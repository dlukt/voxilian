package gateway

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

type entryStream struct {
	live    *PlayerFanout
	terrain *TerrainStream
}

// PlayerLifetime owns the same registrations from load through final
// retirement. Release follows removal of local visibility.
type PlayerLifetime interface {
	PlayerBootstrapLoader
	RetirePlayer(ctx context.Context, character int64, entity sim.EntityID) error
	Release(ctx context.Context, character int64) error
}

// NewPersistentWorldRuntime couples each streamed entry to its durable
// exit. RetirePlayer includes simulation removal after the write.
func NewPersistentWorldRuntime(live *PlayerFanout, players PlayerLifetime, now NowFunc) (*WorldSessionRuntime, error) {
	return newStreamingWorldRuntime(live, players, now, nil, players)
}

// NewStreamingWorldRuntime binds loader, owner, fanout and terrain to
// one world. Use the same runtime for Baseline, WorldEnter and WorldExit.
// The authoritative spawn comes from recovery, including new characters.
func NewStreamingWorldRuntime(live *PlayerFanout, loader PlayerBootstrapLoader, now NowFunc, downstream WorldExit) (*WorldSessionRuntime, error) {
	return newStreamingWorldRuntime(live, loader, now, downstream, nil)
}

func newStreamingWorldRuntime(live *PlayerFanout, loader PlayerBootstrapLoader, now NowFunc, downstream WorldExit, players PlayerLifetime) (*WorldSessionRuntime, error) {
	if live == nil || live.Engine == nil || live.FanoutRuntime == nil || live.Index == nil || live.source != live.Index || loader == nil || now == nil || (downstream == nil && players == nil) {
		return nil, errors.New("gateway: incomplete streaming world")
	}
	terrain, err := NewTerrainStream(live.presence.source, live.Engine.CurrentTick)
	if err != nil {
		return nil, err
	}
	return &WorldSessionRuntime{sim: live.Engine, presence: live.presence, sessions: live.sessions, fanout: live, now: now, downstream: downstream, players: players, bootstrap: loader, stream: &entryStream{live, terrain}, pending: make(map[session.ID]*pendingEntry)}, nil
}

func (r *WorldSessionRuntime) stageStreamed(ctx context.Context, b sim.PlayerRecoveryBootstrap) (sim.EntitySnapshot, *entryBaseline, error) {
	live := r.stream.live
	player, err := live.Engine.EnqueueStagePlayerEntry(ctx, b)
	if err != nil {
		return sim.EntitySnapshot{}, nil, err
	}
	snap := player.View.Entity
	plan, err := r.presence.prepareBaseline(player, live.Index, live.shops.Load())
	if err != nil {
		cleanup := r.discardStaged(ctx, snap.ID)
		return sim.EntitySnapshot{}, nil, fmt.Errorf("%w: prepare baseline: %w", ErrWorldEntryRetry, errors.Join(err, cleanup))
	}
	return snap, plan, nil
}

// A canceled socket must not cancel the abort. Admission is definitive
// once accepted by the owner. Retry only the no-mutation full-mailbox
// case. A removed reservation may already be gone after a failed commit.
func (r *WorldSessionRuntime) discardStaged(ctx context.Context, id sim.EntityID) error {
	if r.stream == nil {
		return r.sim.EnqueueRemoveEntity(ctx, id)
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	for {
		err := r.sim.EnqueueRemoveEntity(cleanup, id)
		if errors.Is(err, sim.ErrEntityNotFound) {
			return nil
		}
		if !errors.Is(err, sim.ErrSimIngressFull) {
			return err
		}
		select {
		case <-cleanup.Done():
			return cleanup.Err()
		case <-time.After(time.Millisecond):
		}
	}
}

// SetEntryReadiness binds the service gate to provisional streaming.
// Configure before the first connection is accepted.
func (r *WorldSessionRuntime) SetEntryReadiness(ready func() bool) {
	if r.stream != nil {
		r.stream.terrain.entryReady = ready
	}
}

// StreamBaseline runs synchronously under the account guard. Claim
// each plan once, including a partial write. A failed transfer must
// abort that epoch and start a fresh admission.
func (r *WorldSessionRuntime) StreamBaseline(ctx context.Context, sid session.ID, accountID, characterID int64, sink BaselineSink) error {
	s, ok := r.sessions.Get(sid)
	if !ok || s.State != session.StateCharacterSelected || s.AccountID != accountID || !s.HasCharacter || s.CharacterID != characterID || sink == nil {
		return ErrWorldEntryNoPending
	}
	r.mu.Lock()
	p := r.pending[sid]
	if p == nil || p.plan == nil || !p.staged || p.accountID != accountID || p.characterID != characterID || p.streaming {
		r.mu.Unlock()
		return ErrWorldEntryNoPending
	}
	p.streaming = true
	r.mu.Unlock()
	if err := r.stream.terrain.sendBaseline(ctx, p.plan, sink); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pending[sid] != p {
		return ErrWorldEntryNoPending
	}
	p.streamed = true
	return nil
}

func (r *WorldSessionRuntime) commitStreamed(ctx context.Context, sid session.ID, p *pendingEntry) error {
	s, ok := r.sessions.Get(sid)
	if !ok || s.State != session.StateInWorld || s.AccountID != p.accountID || !s.HasCharacter || s.CharacterID != p.characterID {
		return ErrWorldEntryNoPending
	}
	if _, err := r.presence.activateBaseline(sid, p.plan, r.now()); err != nil {
		return fmt.Errorf("gateway: commit presence: %w", err)
	}
	if err := r.fanout.BootstrapSession(ctx, sid); err != nil {
		// A failed private HUD may follow public introductions. The normal
		// bootstrap rollback retires them. If its control also failed, close
		// any viewers still holding the aborted actor before deactivation.
		if len(r.presence.Viewers(p.entity)) > 1 {
			r.removePresenceFallback(sid, p.entity)
		}
		_, _ = r.presence.Deactivate(sid)
		return fmt.Errorf("gateway: commit bootstrap: %w", err)
	}
	err := r.stream.live.startTerrain(sid, r.stream.terrain, p.plan.budget)
	if err == nil {
		err = r.stream.live.Engine.EnqueueActivatePlayerEntry(ctx, p.entity)
	}
	if err != nil {
		// Existing viewers may already know the new player. Retire those
		// handles before allowing AbortEnter to release the reservation.
		if cleanup := r.fanout.RemovePresence(context.WithoutCancel(ctx), sid, p.entity); cleanup != nil {
			r.removePresenceFallback(sid, p.entity)
		}
		_, _ = r.presence.Deactivate(sid)
		return fmt.Errorf("gateway: start player: %w", err)
	}
	r.dropPending(sid)
	return nil
}

var _ BaselineProvider = (*WorldSessionRuntime)(nil)
