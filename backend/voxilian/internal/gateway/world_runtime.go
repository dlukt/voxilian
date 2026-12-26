package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Stable world-entry errors (spec §7.3.4). The EnterWorldHandler maps
// ErrWorldEntryRetry to 202 retry; every other error fails closed as
// internal. Match with errors.Is, never string parsing.
var (
	// ErrWorldEntryRetry marks an operational world-entry failure
	// (spawn resolution, engine unavailable, owner-mailbox
	// saturation): the client may retry enter_world.
	ErrWorldEntryRetry = errors.New("gateway: world entry unavailable")
	// ErrWorldEntryPending marks a second PrepareEnter for a session
	// that already stages an entry: an internal lifecycle invariant.
	ErrWorldEntryPending = errors.New("gateway: world entry already staged")
	// ErrWorldEntryNoPending marks CommitEnter with no staged entry
	// for the session: an internal lifecycle invariant.
	ErrWorldEntryNoPending = errors.New("gateway: no staged world entry")
	// ErrWorldSpawnInvalid marks a trusted spawn position the sim
	// rejects: an internal trusted-data/world invariant, never
	// silently rewritten.
	ErrWorldSpawnInvalid = errors.New("gateway: invalid trusted spawn")
)

// SpawnResolver decides ONLY the authoritative initial world.Vec3
// for a world-presence epoch (spec §7.3.3). It never adds the
// entity, binds presence, sends a baseline, or changes session
// state. Tests use deterministic fakes; future real world/durable
// composition supplies it.
type SpawnResolver interface {
	ResolveSpawn(ctx context.Context, accountID int64, characterID int64) (world.Vec3, error)
}

// SpawnResolverFunc adapts a plain function to a SpawnResolver.
type SpawnResolverFunc func(ctx context.Context, accountID int64, characterID int64) (world.Vec3, error)

// ResolveSpawn implements SpawnResolver.
func (f SpawnResolverFunc) ResolveSpawn(ctx context.Context, accountID int64, characterID int64) (world.Vec3, error) {
	return f(ctx, accountID, characterID)
}

// WorldEnter is the staged world-entry seam EnterWorldHandler needs
// (spec §7.3.4/§7.4.4). PrepareEnter stages the sim entity without
// activating Presence; CommitEnter activates Presence after the
// physical 219 + CompleteEnterWorld barrier and bootstraps fanout
// visibility; AbortEnter removes a staged entity. The same concrete
// WorldSessionRuntime also implements WorldExit, so leave and
// takeover share one composition.
type WorldEnter interface {
	PrepareEnter(ctx context.Context, sid session.ID, accountID int64, characterID int64) error
	CommitEnter(ctx context.Context, sid session.ID) error
	AbortEnter(ctx context.Context, sid session.ID) error
}

// pendingEntry is the bounded ephemeral staged-entry metadata: at
// most one per session, never persisted, never a history.
type pendingEntry struct {
	accountID           int64
	characterID         int64
	entity              sim.EntityID
	cell                world.CellCoord
	staged              bool
	plan                *entryBaseline
	streaming, streamed bool
}

// WorldSessionRuntime composes SimIngress, PresenceRegistry, the
// session Registry (for fail-closed transport cleanup), FanoutLifecycle,
// SpawnResolver, NowFunc, and the downstream WorldExit quiesce/flush
// seam into one staged world-presence lifecycle (spec
// §7.3.4–§7.3.6, §7.4.6). It is safe for concurrent use; the small
// pending-entry mutex is never held across SpawnResolver calls,
// bootstrap-loader calls, sim Enqueue*, downstream WorldExit calls,
// fanout controls, socket writes, or PresenceRegistry calls.
type WorldSessionRuntime struct {
	sim        SimIngress
	presence   *PresenceRegistry
	sessions   *session.Registry
	fanout     FanoutLifecycle
	spawn      SpawnResolver
	now        NowFunc
	downstream WorldExit
	players    PlayerLifetime

	// bootstrap is the optional T5c4 reconnect player-bootstrap
	// loader (spec §9.5.1l L10/L11). Nil selects the legacy
	// generic-entity staging path; non-nil stages a gameplay
	// character as an atomic player entity from authoritative
	// materialized state. Set before use via
	// SetPlayerBootstrapLoader; no other mutation after wiring.
	bootstrap PlayerBootstrapLoader
	stream    *entryStream
	// respawnForget is the optional T5c4 teardown hook dropping
	// a session's ephemeral respawn correlation (spec §9.5.1l
	// L6/L14). Nil disables it. Set before use via
	// SetRespawnForgetter.
	respawnForget func(session.ID)

	mu      sync.Mutex
	pending map[session.ID]*pendingEntry
}

// NewWorldSessionRuntime wires a WorldSessionRuntime. Every
// dependency is required: a missing sim, presence, sessions,
// fanout, spawn, clock, or downstream flush seam must never
// silently succeed. Tests that do not exercise fanout pass a
// no-op/recording FanoutLifecycle fake.
func NewWorldSessionRuntime(simIngress SimIngress, presence *PresenceRegistry, sessions *session.Registry, spawn SpawnResolver, now NowFunc, downstream WorldExit, fanout FanoutLifecycle) (*WorldSessionRuntime, error) {
	if simIngress == nil {
		return nil, errors.New("gateway: sim ingress is required")
	}
	if presence == nil {
		return nil, errors.New("gateway: presence registry is required")
	}
	if sessions == nil {
		return nil, errors.New("gateway: session registry is required")
	}
	if spawn == nil {
		return nil, errors.New("gateway: spawn resolver is required")
	}
	if now == nil {
		return nil, errors.New("gateway: clock is required")
	}
	if downstream == nil {
		return nil, errors.New("gateway: downstream world exit is required")
	}
	if fanout == nil {
		return nil, errors.New("gateway: fanout lifecycle is required")
	}
	return &WorldSessionRuntime{
		sim:        simIngress,
		presence:   presence,
		sessions:   sessions,
		fanout:     fanout,
		spawn:      spawn,
		now:        now,
		downstream: downstream,
		pending:    make(map[session.ID]*pendingEntry),
	}, nil
}

// SetPlayerBootstrapLoader installs the optional T5c4
// reconnect player-bootstrap loader (spec §9.5.1l
// L10/L11). Call once before the runtime serves traffic;
// it is not safe to swap while PrepareEnter runs.
func (r *WorldSessionRuntime) SetPlayerBootstrapLoader(l PlayerBootstrapLoader) {
	r.bootstrap = l
}

// SetRespawnForgetter installs the optional T5c4 teardown
// hook dropping a session's ephemeral respawn correlation
// on world exit (spec §9.5.1l L6/L14). Call once before
// the runtime serves traffic.
func (r *WorldSessionRuntime) SetRespawnForgetter(f func(session.ID)) {
	r.respawnForget = f
}

// PrepareEnter reserves the pending slot, stages one sim
// entity through the owner, and retains the returned
// EntityID + authoritative cell. Presence does NOT exist
// yet and no wire message is sent. A second prepare while
// pending is a stable conflict with no second entity.
//
// With no bootstrap loader (legacy path) the spawn
// resolver decides the position and a generic entity is
// staged. With a T5c4 bootstrap loader the authoritative
// materialized player state is loaded and staged
// atomically as a real player entity (fresh Alive
// gameplay, pending hydrated iff durable state contains
// it, no old token/ack/epoch replay); the persisted
// position is authoritative and the spawn resolver is not
// consulted.
func (r *WorldSessionRuntime) PrepareEnter(ctx context.Context, sid session.ID, accountID int64, characterID int64) error {
	r.mu.Lock()
	if _, dup := r.pending[sid]; dup {
		r.mu.Unlock()
		return ErrWorldEntryPending
	}
	r.pending[sid] = &pendingEntry{accountID: accountID, characterID: characterID}
	r.mu.Unlock()

	if r.bootstrap != nil {
		return r.preparePlayerEnter(ctx, sid, characterID)
	}

	pos, err := r.spawn.ResolveSpawn(ctx, accountID, characterID)
	if err != nil {
		r.dropPending(sid)
		return fmt.Errorf("%w: resolve spawn: %w", ErrWorldEntryRetry, err)
	}
	snap, err := r.sim.EnqueueAddEntity(ctx, pos)
	if err != nil {
		r.dropPending(sid)
		switch {
		case errors.Is(err, sim.ErrPersistenceUnavailable), errors.Is(err, sim.ErrSimIngressFull),
			errors.Is(err, sim.ErrEngineNotRunning),
			errors.Is(err, sim.ErrEngineStopped):
			return fmt.Errorf("%w: stage entity: %w", ErrWorldEntryRetry, err)
		case errors.Is(err, sim.ErrInvalidPosition):
			return fmt.Errorf("%w: %v: %w", ErrWorldSpawnInvalid, pos, err)
		default:
			return fmt.Errorf("gateway: stage entity: %w", err)
		}
	}
	r.mu.Lock()
	p, ok := r.pending[sid]
	if !ok || p.staged {
		r.mu.Unlock()
		// Defensive: the reservation vanished under us (no path
		// under the account guard does this). Remove the orphan
		// rather than leak a sim entity.
		_ = r.sim.EnqueueRemoveEntity(ctx, snap.ID)
		return fmt.Errorf("gateway: staged entry vanished for session %d", uint64(sid))
	}
	p.entity = snap.ID
	p.cell = snap.Cell
	p.staged = true
	r.mu.Unlock()
	return nil
}

// preparePlayerEnter stages a T5c4 reconnect bootstrap:
// load the already-resolved materialized player state and
// install it atomically as a player entity (spec §9.5.1l
// L10/L12). Loader failure is an operational retry; owner
// validation failure of the trusted position fails closed
// as invalid spawn; saturation/unavailability fails
// closed as retry. Any other owner failure is an internal
// trusted-data invariant. On failure the pending
// reservation is dropped with no staged entity left
// behind.
func (r *WorldSessionRuntime) preparePlayerEnter(ctx context.Context, sid session.ID, characterID int64) error {
	boot, err := r.bootstrap.LoadPlayerBootstrap(ctx, characterID)
	if err != nil {
		r.dropPending(sid)
		return fmt.Errorf("%w: load player bootstrap: %w", ErrWorldEntryRetry, err)
	}
	staged := false
	defer func() {
		if !staged {
			r.releasePlayer(ctx, characterID)
		}
	}()
	if sim.CharacterID(characterID) != boot.CharacterID {
		r.dropPending(sid)
		return fmt.Errorf("gateway: bootstrap character %d for %d: %w",
			int64(boot.CharacterID), characterID, ErrWorldSpawnInvalid)
	}
	var snap sim.EntitySnapshot
	var plan *entryBaseline
	if r.stream != nil {
		snap, plan, err = r.stageStreamed(ctx, boot)
	} else {
		snap, err = r.sim.EnqueueAddPlayerEntityWithRecovery(ctx, boot)
	}
	if err != nil {
		r.dropPending(sid)
		switch {
		case errors.Is(err, sim.ErrPersistenceUnavailable), errors.Is(err, sim.ErrSimIngressFull),
			errors.Is(err, sim.ErrEngineNotRunning),
			errors.Is(err, sim.ErrEngineStopped):
			return fmt.Errorf("%w: stage player entity: %w", ErrWorldEntryRetry, err)
		case errors.Is(err, sim.ErrInvalidPosition):
			return fmt.Errorf("%w: %v: %w", ErrWorldSpawnInvalid, boot.Position, err)
		default:
			return fmt.Errorf("gateway: stage player entity: %w", err)
		}
	}
	r.mu.Lock()
	p, ok := r.pending[sid]
	if !ok || p.staged {
		r.mu.Unlock()
		// Defensive: the reservation vanished under us (no path
		// under the account guard does this). Remove the orphan
		// rather than leak a sim entity.
		_ = r.discardStaged(ctx, snap.ID)
		return fmt.Errorf("gateway: staged entry vanished for session %d", uint64(sid))
	}
	p.entity = snap.ID
	p.cell = snap.Cell
	p.plan = plan
	p.staged = true
	staged = true
	r.mu.Unlock()
	return nil
}

// AbortEnter removes a prepared staged entry: EnqueueRemoveEntity,
// then pending metadata. No Presence existed, so none is
// deactivated. With no prepared entry it returns nil (frozen
// idempotent rollback choice). A pre-mutation removal failure
// retains pending state for retry/cleanup.
func (r *WorldSessionRuntime) AbortEnter(ctx context.Context, sid session.ID) error {
	r.mu.Lock()
	p, ok := r.pending[sid]
	r.mu.Unlock()
	if !ok {
		return nil
	}
	if !p.staged {
		r.dropPending(sid)
		return nil
	}
	if err := r.discardStaged(ctx, p.entity); err != nil {
		return fmt.Errorf("gateway: abort staged entity: %w", err)
	}
	r.releasePlayer(ctx, p.characterID)
	r.dropPending(sid)
	return nil
}

// CommitEnter activates Presence from the staged entry AFTER the
// physical 219 write and CompleteEnterWorld (spec §7.3.4), then
// bootstraps fanout visibility (spec §7.4.4). Buckets start at
// commit time via Now(). On activation failure the staged entry is
// retained so AbortEnter still removes the sim entity. On bootstrap
// failure Presence is deactivated, source-session fanout bookkeeping
// is cleared with ready=false, the staged entry is retained, and the
// existing post-219 handler path aborts the entity and rolls back
// the binding. On success pending metadata is dropped. No wire
// message is emitted by CommitEnter itself.
func (r *WorldSessionRuntime) CommitEnter(ctx context.Context, sid session.ID) error {
	r.mu.Lock()
	p, ok := r.pending[sid]
	if !ok || !p.staged || r.stream != nil && !p.streamed {
		r.mu.Unlock()
		return ErrWorldEntryNoPending
	}
	r.mu.Unlock()
	if r.stream != nil {
		return r.commitStreamed(ctx, sid, p)
	}
	if _, err := r.presence.Activate(sid, p.characterID, p.entity, p.cell, r.now()); err != nil {
		return fmt.Errorf("gateway: commit presence: %w", err)
	}
	if err := r.fanout.BootstrapSession(ctx, sid); err != nil {
		_, _ = r.presence.Deactivate(sid)
		return fmt.Errorf("gateway: commit bootstrap: %w", err)
	}
	r.dropPending(sid)
	return nil
}

// ExitWorld implements WorldExit for a healthy active presence
// (spec §7.3.6/§7.4.6). Verify the sid/character match, flush and
// retire the exact entity, then remove visibility and deactivate
// Presence. A failed flush leaves the session bound for retry.
// Reliable fanout-removal failure after real sim
// removal falls back to closing/resyncing every indexed viewer with
// mapping retirement while local teardown continues — never
// resurrecting the entity or leaving stale addressable handles.
func (r *WorldSessionRuntime) ExitWorld(ctx context.Context, sid session.ID, accountID int64, characterID int64) error {
	snap, err := r.presence.Snapshot(sid)
	if err != nil {
		return fmt.Errorf("gateway: exit without active presence %d: %w", uint64(sid), err)
	}
	if snap.CharacterID != characterID {
		return fmt.Errorf("gateway: exit character mismatch session %d", uint64(sid))
	}
	if r.players != nil {
		if err := r.players.RetirePlayer(ctx, characterID, snap.EntityID); err != nil {
			return err
		}
	} else {
		if err := r.downstream.ExitWorld(ctx, sid, accountID, characterID); err != nil {
			return err
		}
		if err := r.sim.EnqueueRemoveEntity(ctx, snap.EntityID); err != nil {
			return fmt.Errorf("gateway: exit remove entity: %w", err)
		}
	}
	if err := r.fanout.RemovePresence(ctx, sid, snap.EntityID); err != nil {
		r.removePresenceFallback(sid, snap.EntityID)
	}
	if _, err := r.presence.Deactivate(sid); err != nil {
		return fmt.Errorf("gateway: exit deactivate presence: %w", err)
	}
	r.releasePlayer(ctx, characterID)
	if r.respawnForget != nil {
		r.respawnForget(sid)
	}
	return nil
}

// fanoutSessionForgetter is the narrow emergency-invalidation seam
// (spec §7.4.6, v0.3.24) the post-sim-remove fallback uses when the
// reliable RemovePresence control cannot run. *FanoutRuntime
// satisfies it; recording fakes that predate the correction do not,
// and the fallback degrades to the legacy close/retire behavior for
// those.
type fanoutSessionForgetter interface {
	ForgetSession(sid session.ID)
}

// removePresenceFallback runs when the reliable fanout removal
// cannot complete after real sim removal (spec §7.4.6, v0.3.24):
// every currently indexed viewer of the entity — including the
// source — is closed/resynced with its LOCAL fanout ready/throttle
// bookkeeping emergency-invalidated, non-source visibility mappings
// are retired, and local Presence teardown continues afterwards.
// The removed sim entity is never resurrected.
func (r *WorldSessionRuntime) removePresenceFallback(sid session.ID, entity sim.EntityID) {
	for _, v := range r.presence.Viewers(entity) {
		if s, ok := r.sessions.Get(v); ok && s.Conn != nil {
			_ = s.Conn.CloseNow()
		}
		if fg, ok := r.fanout.(fanoutSessionForgetter); ok {
			fg.ForgetSession(v)
		}
		if v == sid {
			continue
		}
		_, _, _ = r.presence.HideVisible(v, entity)
	}
	// The source may already have left the viewer set: its local
	// bookkeeping must still be invalidated, and ForgetSession is
	// idempotent.
	if fg, ok := r.fanout.(fanoutSessionForgetter); ok {
		fg.ForgetSession(sid)
	}
}

// dropPending removes the pending reservation unconditionally.
func (r *WorldSessionRuntime) dropPending(sid session.ID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.pending, sid)
}

// Optional for loaders that own revision registrations. After removal
// this is cleanup, never a reason to resurrect a session or entity.
func (r *WorldSessionRuntime) releasePlayer(ctx context.Context, id int64) {
	loader, ok := r.bootstrap.(interface {
		Release(context.Context, int64) error
	})
	if !ok {
		return
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := loader.Release(cleanup, id); err != nil {
		slog.Error("player release failed", "charID", id, "err", err)
	}
}
