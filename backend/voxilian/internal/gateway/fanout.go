package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Frozen fanout constants (spec §7.4).
const (
	// FanoutEventCapacity is the exact bounded movement/control event
	// queue depth: 1024. No unbounded slice, no per-event goroutine.
	FanoutEventCapacity = 1024
	// FanoutControlTimeout bounds control-event (bootstrap/remove)
	// admission: 1 s internal policy, not user config.
	FanoutControlTimeout = 1 * time.Second
	// MovementFanoutMaxHz caps 205 emission per recipient/entity
	// visibility epoch: 10 Hz via tick stride, never wall clock.
	MovementFanoutMaxHz = 10
)

// Stable fanout errors. Match with errors.Is.
var (
	// ErrFanoutClosed marks control admission or completion against a
	// shut-down fanout runtime.
	ErrFanoutClosed = errors.New("gateway: fanout closed")
	// ErrFanoutControlTimeout marks a control event that could not be
	// admitted within FanoutControlTimeout.
	ErrFanoutControlTimeout = errors.New("gateway: fanout control admission timeout")
	// ErrFanoutNoProducer marks a recipient with no queue-capable
	// outbound: missing session, nil conn, or non-OutboundProducer
	// transport. Callers fail that recipient closed.
	ErrFanoutNoProducer = errors.New("gateway: fanout recipient has no outbound producer")
	// ErrPresentationMissing marks a required entity presentation the
	// source cannot supply: an internal world/presentation invariant
	// (never a silent fallback kind/proto).
	ErrPresentationMissing = errors.New("gateway: entity presentation missing")
)

// EntityPresentation is the hot in-memory presentation of one live
// entity for 204 fanout (spec §7.4.2). Kind/Proto come from the real
// content/world layer (fakes in tests); only Position/Yaw/Speed may
// be overridden by the MovementUpdate that caused visibility.
type EntityPresentation struct {
	Appearance sim.Appearance
	EntityID   sim.EntityID
	Tick       uint32

	Kind  uint8
	Proto uint16

	Position world.Vec3
	Yaw      uint16
	Speed    uint8
}

// EntityPresentationSource is the narrow injected HOT IN-MEMORY seam
// for fanout (spec §7.4.2): race-safe, non-blocking, non-PG,
// non-network, authoritative/current. EntitiesInCell returns unique
// EntityIDs sorted ascending whose positions actually map to that
// cell, as copies. M9/M10 later supply the real layer.
type EntityPresentationSource interface {
	Entity(entity sim.EntityID) (EntityPresentation, bool)
	EntitiesInCell(cell world.CellCoord) []EntityPresentation
}

// FanoutLifecycle is the narrow lifecycle seam the world runtime
// composes (spec §7.4.6): post-219 bootstrap and post-sim-remove
// fanout removal. *FanoutRuntime satisfies it; tests may substitute
// a no-op/recording fake where fanout is not under test.
type FanoutLifecycle interface {
	BootstrapSession(ctx context.Context, sid session.ID) error
	RemovePresence(ctx context.Context, sid session.ID, entity sim.EntityID) error
}

type fanoutEventKind uint8

const (
	fanoutMovement fanoutEventKind = iota
	fanoutBootstrap
	fanoutRemove
	fanoutAppearance
	fanoutMovementTick
	fanoutMovementCutoff
)

// fanoutEvent is the private typed pump-union (spec §7.4.3):
// movement, appearance and bootstrap/remove controls. No arbitrary
// callbacks cross this boundary.
type fanoutEvent struct {
	appearance sim.Appearance
	kind       fanoutEventKind
	update     sim.MovementUpdate
	sid        session.ID
	entity     sim.EntityID
	// res is the cap-1 control completion signal; nil for movement.
	res chan error
}

// fanoutThrottleKey scopes 205 throttle state to one
// recipient/entity visibility epoch (spec §7.4.5).
type fanoutThrottleKey struct {
	sid    session.ID
	entity sim.EntityID
}

// fanoutThrottle records whether a 205 has been emitted in the
// current visibility epoch and the last emitted MovementUpdate.Tick.
type fanoutThrottle struct {
	sent bool
	last uint32
}

// FanoutRuntime consumes authoritative sim.MovementUpdate events and
// composes recipient-local 204/205/206 transport (spec §7.4). It
// owns no gameplay or movement rules. Exactly one bounded queue and
// exactly one pump goroutine exist per runtime; the sim-owner
// MovementSink admission never blocks. Use NewFanoutRuntime to
// construct and Close to shut down (idempotent).
type FanoutRuntime struct {
	// Serialize the pump's public membership changes with synchronous
	// object, combat and respawn callbacks. Only in-memory operations
	// and nonblocking queue admission may run within a transition.
	// Never take this from movement admission or hold it over a
	// SendCritical, control submission or wait for terrain.
	membership sync.Mutex
	terrainMu  sync.Mutex
	terrain    map[session.ID]*terrainSender
	shops      atomic.Pointer[ShopCatalog]
	presence   *PresenceRegistry
	sessions   *session.Registry
	source     EntityPresentationSource
	stride     uint32

	events    chan fanoutEvent
	done      chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup

	dropped atomic.Uint64

	// adm is the short admission-vs-close gate (spec §7.4.3,
	// v0.3.24): control admission holds read ownership across queue
	// publication only; Close holds write ownership to mark closed.
	// It is never held across dispatch, Presence calls, outbound
	// calls, or event completion waits.
	adm       sync.RWMutex
	admClosed bool

	// meta is the ONE short fanout-local metadata mutex (spec
	// §7.4.6, v0.3.24): it protects ready and throttle only, because
	// the emergency ForgetSession path may run outside the pump. The
	// pump remains the sole visibility DECISION executor; meta is
	// never held across Presence calls, PresentationSource calls,
	// TryCritical/TryState, socket close, or event admission waits.
	meta     sync.Mutex
	ready    map[session.ID]bool
	throttle map[fanoutThrottleKey]fanoutThrottle
	stops    map[fanoutThrottleKey]pendingStop
	// relocated records the sim tick of the last accepted
	// post-death teleport per entity (spec §9.5.1l L5):
	// movement events at or before that tick predate the
	// authoritative relocation and must not resurrect
	// retired viewers or repaint stale positions after
	// it. Movement after the tick flows normally. Entity
	// entries clear on fanout removal; sim EntityIDs are
	// never reused, so no ABA arises.
	relocated map[sim.EntityID]uint32
}

var (
	_ sim.MovementSink = (*FanoutRuntime)(nil)
	_ FanoutLifecycle  = (*FanoutRuntime)(nil)
)

// NewFanoutRuntime wires a FanoutRuntime and starts its pump.
// Presence, sessions, and source are required; tickHz (the
// configured sim rate driving MovementUpdate.Tick) must be 1..120.
// The stride is max(1, (tickHz+9)/10): 20 Hz -> 2 for the 10 Hz cap.
func NewFanoutRuntime(presence *PresenceRegistry, sessions *session.Registry, source EntityPresentationSource, tickHz int) (*FanoutRuntime, error) {
	if presence == nil {
		return nil, errors.New("gateway: presence registry is required")
	}
	if sessions == nil {
		return nil, errors.New("gateway: session registry is required")
	}
	if source == nil {
		return nil, errors.New("gateway: presentation source is required")
	}
	if tickHz < 1 || tickHz > 120 {
		return nil, fmt.Errorf("gateway: invalid fanout tickHz %d", tickHz)
	}
	r := &FanoutRuntime{
		presence:  presence,
		sessions:  sessions,
		source:    source,
		stride:    uint32(max(1, (tickHz+9)/10)),
		events:    make(chan fanoutEvent, FanoutEventCapacity),
		terrain:   make(map[session.ID]*terrainSender),
		done:      make(chan struct{}),
		ready:     make(map[session.ID]bool),
		throttle:  make(map[fanoutThrottleKey]fanoutThrottle),
		stops:     make(map[fanoutThrottleKey]pendingStop),
		relocated: make(map[sim.EntityID]uint32),
	}
	r.wg.Add(1)
	go r.loop()
	return r, nil
}

// OnMovement implements sim.MovementSink (spec §7.4.3): immediate
// non-blocking admission only. A full queue drops the NEWEST update
// with a counted/sampled diagnostic; a closed runtime drops. It
// never waits, sleeps, writes sockets, or touches Presence locks or
// the presentation source from the sim owner goroutine. The
// admission gate is acquired only in immediate TryRLock mode, so a
// concurrent Close can never make the sim producer wait.
func (r *FanoutRuntime) OnMovement(u sim.MovementUpdate) {
	if !r.adm.TryRLock() {
		r.countDrop("closed")
		return
	}
	if r.admClosed {
		r.adm.RUnlock()
		r.countDrop("closed")
		return
	}
	select {
	case <-r.done:
		r.adm.RUnlock()
		r.countDrop("closed")
		return
	default:
	}
	select {
	case r.events <- fanoutEvent{kind: fanoutMovement, update: u}:
		r.adm.RUnlock()
	default:
		r.adm.RUnlock()
		r.countDrop("queue_full")
	}
}

func (r *FanoutRuntime) countDrop(reason string) {
	n := r.dropped.Add(1)
	if n%1000 == 1 {
		slog.Warn("gateway: fanout movement dropped",
			"reason", reason, "total", n)
	}
}

// MovementQueueDepth samples the shared movement and control FIFO.
// The event currently being dispatched no longer occupies a slot.
func (r *FanoutRuntime) MovementQueueDepth() int { return len(r.events) }

// DroppedMovementUpdates returns the bounded atomic diagnostic count
// of dropped movement fanout events (spec §7.4.3).
func (r *FanoutRuntime) DroppedMovementUpdates() uint64 {
	return r.dropped.Load()
}

// ForgetSession is the emergency fanout-local invalidation primitive
// (spec §7.4.6, v0.3.24): idempotent, synchronous, no socket I/O, no
// Presence operation, no PresentationSource call, no event enqueue.
// It removes ready[sid] and every throttle entry whose recipient
// sid == sid, and works even while the runtime is closing/closed.
// The WorldSessionRuntime post-sim-remove fallback (not the normal
// queued RemovePresence path) owns calling it.
func (r *FanoutRuntime) ForgetSession(sid session.ID) {
	r.stopTerrain(sid, false)
	r.meta.Lock()
	defer r.meta.Unlock()
	delete(r.ready, sid)
	for k := range r.throttle {
		if k.sid == sid {
			delete(r.throttle, k)
			delete(r.stops, k)
		}
	}
}

// isReady reports fanout readiness under the metadata mutex.
func (r *FanoutRuntime) isReady(sid session.ID) bool {
	r.meta.Lock()
	defer r.meta.Unlock()
	return r.ready[sid]
}

// setReady marks sid fanout-ready under the metadata mutex.
func (r *FanoutRuntime) setReady(sid session.ID) {
	r.meta.Lock()
	defer r.meta.Unlock()
	r.ready[sid] = true
}

// clearReady removes sid readiness under the metadata mutex.
func (r *FanoutRuntime) clearReady(sid session.ID) {
	r.meta.Lock()
	defer r.meta.Unlock()
	delete(r.ready, sid)
}

// readySubset filters ids through the ready set under the metadata
// mutex, returning a fresh slice.
func (r *FanoutRuntime) readySubset(ids []session.ID) []session.ID {
	r.meta.Lock()
	defer r.meta.Unlock()
	var out []session.ID
	for _, sid := range ids {
		if r.ready[sid] {
			out = append(out, sid)
		}
	}
	return out
}

// setThrottle stores one visibility-epoch throttle entry.
func (r *FanoutRuntime) setThrottle(k fanoutThrottleKey, th fanoutThrottle) {
	r.meta.Lock()
	defer r.meta.Unlock()
	r.throttle[k] = th
}

// deleteThrottle removes one visibility-epoch throttle entry.
func (r *FanoutRuntime) deleteThrottle(k fanoutThrottleKey) {
	r.meta.Lock()
	defer r.meta.Unlock()
	delete(r.throttle, k)
	delete(r.stops, k)
}

// clearThrottleFor removes every throttle entry scoped to sid or to
// entity (source/entity epoch teardown on remove).
func (r *FanoutRuntime) clearThrottleFor(sid session.ID, entity sim.EntityID) {
	r.meta.Lock()
	defer r.meta.Unlock()
	for k := range r.throttle {
		if k.sid == sid || k.entity == entity {
			delete(r.throttle, k)
			delete(r.stops, k)
		}
	}
}

// BootstrapSession enqueues the reliable post-219 bootstrap control
// for sid and waits for its exact result (spec §7.4.3/§7.4.4).
func (r *FanoutRuntime) BootstrapSession(ctx context.Context, sid session.ID) error {
	return r.submitControl(ctx, fanoutEvent{kind: fanoutBootstrap, sid: sid})
}

// RemovePresence enqueues the reliable post-sim-remove cleanup
// control for sid's entity and waits for its exact result.
func (r *FanoutRuntime) RemovePresence(ctx context.Context, sid session.ID, entity sim.EntityID) error {
	r.stopTerrain(sid, true)
	return r.submitControl(ctx, fanoutEvent{kind: fanoutRemove, sid: sid, entity: entity})
}

func (r *FanoutRuntime) submitControl(ctx context.Context, ev fanoutEvent) error {
	ev.res = make(chan error, 1)
	if err := ctx.Err(); err != nil {
		return err
	}
	// Admission holds read ownership across queue publication only
	// (spec §7.4.3, v0.3.24): concurrent admissions share it, while
	// Close waits at most the bounded admission interval. Before
	// successful publication the caller may still be rejected by
	// context cancellation, admission timeout, or Close.
	r.adm.RLock()
	if r.admClosed {
		r.adm.RUnlock()
		return ErrFanoutClosed
	}
	timer := time.NewTimer(FanoutControlTimeout)
	defer timer.Stop()
	select {
	case <-r.done:
		r.adm.RUnlock()
		return ErrFanoutClosed
	case r.events <- ev:
	case <-ctx.Done():
		r.adm.RUnlock()
		return ctx.Err()
	case <-timer.C:
		r.adm.RUnlock()
		return ErrFanoutControlTimeout
	}
	r.adm.RUnlock()
	// After successful publication the event is authoritative: the
	// caller waits ONLY for that event's definitive result. The
	// pump/drain produces exactly one result for every admitted
	// control, so a later Close never changes it (spec §7.4.3,
	// v0.3.24).
	return <-ev.res
}

// Close shuts the runtime down idempotently: queued movements are
// discarded, queued-but-never-dispatched controls complete with
// ErrFanoutClosed through the final drain, in-flight dispatches
// complete with their exact result, the pump exits, and future
// movement drops / future control is rejected. No send-on-closed
// panic; no restart.
func (r *FanoutRuntime) Close() {
	r.adm.Lock()
	r.admClosed = true
	r.closeOnce.Do(func() { close(r.done) })
	r.adm.Unlock()
	r.stopAllTerrain()
	r.wg.Wait()
}

func (r *FanoutRuntime) loop() {
	defer r.wg.Done()
	for {
		select {
		case <-r.done:
			r.drain()
			return
		case ev := <-r.events:
			// Close wins over a taken-but-unprocessed event: once the
			// runtime is closed, controls complete with ErrFanoutClosed
			// instead of racing a dispatch (spec §7.4.3). An in-flight
			// dispatch (already past this check) completes normally —
			// its admitted event stays authoritative.
			select {
			case <-r.done:
				ev.complete(ErrFanoutClosed)
				r.drain()
				return
			default:
			}
			r.dispatch(ev)
		}
	}
}

// complete delivers the control result exactly once.
func (ev *fanoutEvent) complete(err error) {
	if ev.res != nil {
		ev.res <- err
	}
}

func (r *FanoutRuntime) drain() {
	for {
		select {
		case ev := <-r.events:
			ev.complete(ErrFanoutClosed)
		default:
			return
		}
	}
}

func (r *FanoutRuntime) dispatch(ev fanoutEvent) {
	var err error
	switch ev.kind {
	case fanoutAppearance:
		r.handleAppearance(ev.entity, ev.appearance)
	case fanoutMovement:
		r.handleMovement(ev.update)
	case fanoutMovementTick, fanoutMovementCutoff:
		r.flushStops(ev.update.Tick, ev.kind == fanoutMovementCutoff)
	case fanoutBootstrap:
		err = r.handleBootstrap(ev.sid)
	case fanoutRemove:
		err = r.handleRemove(ev.sid, ev.entity)
	}
	ev.complete(err)
}

// producerFor resolves sid's queue-capable outbound without holding
// any Presence lock (spec §7.4.5: never hold it across outbound).
func (r *FanoutRuntime) producerFor(sid session.ID) (OutboundProducer, error) {
	snap, ok := r.sessions.Get(sid)
	if !ok || snap.Conn == nil {
		return nil, ErrFanoutNoProducer
	}
	p, ok := snap.Conn.(OutboundProducer)
	if !ok {
		return nil, ErrFanoutNoProducer
	}
	return p, nil
}

// failRecipient marks sid not-ready and best-effort closes its
// transport (spec §7.4.5/§7.4.6): reconnect/full-resync is recovery.
// Presence mappings stay for the reaper/takeover paths to tear down.
func (r *FanoutRuntime) failRecipient(sid session.ID, reason string, err error) {
	r.clearReady(sid)
	if snap, ok := r.sessions.Get(sid); ok && snap.Conn != nil {
		_ = snap.Conn.CloseNow()
	}
	slog.Warn("gateway: fanout recipient failed closed",
		"session", uint64(sid), "reason", reason, "err", err)
}

// setRelocationTick records an accepted post-death
// teleport tick for entity under the metadata mutex.
func (r *FanoutRuntime) setRelocationTick(entity sim.EntityID, tick uint32) {
	r.meta.Lock()
	defer r.meta.Unlock()
	r.relocated[entity] = tick
}

// staleAfterRelocation reports whether a movement event
// tick predates (or coincides with) the recorded
// relocation tick: (rel - tick) mod 2^32 below the exact
// half-range means tick is equal-or-before rel in serial
// arithmetic. Movement strictly after rel yields a large
// residue and flows normally. No record means no
// relocation: nothing is stale.
func (r *FanoutRuntime) staleAfterRelocation(entity sim.EntityID, tick uint32) bool {
	r.meta.Lock()
	defer r.meta.Unlock()
	rel, ok := r.relocated[entity]
	if !ok {
		return false
	}
	return rel-tick < 1<<31
}

// clearRelocationTick drops the relocation record for
// entity under the metadata mutex (fanout removal).
func (r *FanoutRuntime) clearRelocationTick(entity sim.EntityID) {
	r.meta.Lock()
	defer r.meta.Unlock()
	delete(r.relocated, entity)
}

// handleMovement fans one authoritative MovementUpdate out (spec
// §7.4.5). Best effort per recipient; no error propagates to sim.
func (r *FanoutRuntime) handleMovement(u sim.MovementUpdate) {
	r.membership.Lock()
	defer r.membership.Unlock()
	if index, ok := r.source.(*PresentationIndex); ok {
		// A queued sample can outlive an object removed by the owner.
		if _, live := index.Entity(u.EntityID); !live {
			return
		}
	}
	if r.staleAfterRelocation(u.EntityID, u.Tick) {
		// The entity teleported after this movement
		// was sampled (spec §9.5.1l L5): dispatching it
		// would resurrect retired viewers, repaint a
		// stale position, or drag the owner's center
		// back to the pre-death cell. Drop it; the
		// relocation presentation is authoritative.
		return
	}
	cell, err := world.CellForPosition(u.Position)
	if err != nil {
		slog.Error("gateway: fanout invalid authoritative position",
			"entity", uint64(u.EntityID), "err", err)
		return
	}
	owner, controlled := r.presence.Controller(u.EntityID)
	if controlled {
		snap, err := r.presence.Snapshot(owner)
		if err != nil {
			controlled = false
		} else if snap.CenterCell != cell {
			delta, err := r.presence.UpdateCenter(owner, cell)
			if err != nil {
				slog.Error("gateway: fanout owner center update",
					"session", uint64(owner), "err", err)
				return
			}
			// Same-cell movement causes no subscription churn:
			// the full visible-set reconciliation runs only on a
			// center-cell change (spec §7.4.5).
			if r.isReady(owner) {
				r.changeCoverage(snap, delta, u)
			}
		}
	}
	desired := r.readySubset(r.presence.Subscribers(cell))
	current := r.readySubset(r.presence.Viewers(u.EntityID))
	desiredSet := toSessionSet(desired)
	currentSet := toSessionSet(current)
	for _, sid := range desired {
		if !currentSet[sid] {
			r.addViewerCreate(sid, u.EntityID, &u)
		}
	}
	for _, sid := range current {
		if !desiredSet[sid] {
			r.removeViewerDestroy(sid, u.EntityID)
		}
	}
	for _, sid := range current {
		if desiredSet[sid] {
			if u.Remapped {
				r.refreshViewerPosition(sid, u.EntityID, &u, controlled && sid == owner)
			} else {
				r.sendMove(sid, u, controlled && sid == owner)
			}
		}
	}
}

// reconcileVisibleSet reconciles sid's entire visible set against
// its NEW 49-cell desired set (spec §7.4.5): desired-but-invisible
// creates, visible-but-undesired removes with old-handle ordering,
// intersection retained, own always retained. dyn carries an
// optional movement event overriding presentation dynamics.
func (r *FanoutRuntime) reconcileVisibleSet(sid session.ID, dyn *sim.MovementUpdate) {
	snap, err := r.presence.Snapshot(sid)
	if err != nil {
		return
	}
	desired := map[sim.EntityID]struct{}{snap.EntityID: {}}
	for _, c := range snap.Cells {
		for _, pres := range r.source.EntitiesInCell(c) {
			desired[pres.EntityID] = struct{}{}
		}
	}
	visible, err := r.presence.VisibleEntities(sid)
	if err != nil {
		return
	}
	visibleSet := make(map[sim.EntityID]struct{}, len(visible))
	for _, e := range visible {
		visibleSet[e] = struct{}{}
	}
	var creates, removes []sim.EntityID
	for e := range desired {
		if _, ok := visibleSet[e]; !ok {
			creates = append(creates, e)
		}
	}
	for e := range visibleSet {
		if _, ok := desired[e]; !ok && e != snap.EntityID {
			removes = append(removes, e)
		}
	}
	slices.Sort(creates)
	slices.Sort(removes)
	for _, e := range creates {
		if _, _, err := r.presence.EnsureVisible(sid, e); err != nil {
			r.failRecipient(sid, "reconcile_ensure", err)
			continue
		}
		var event *sim.MovementUpdate
		if dyn != nil && dyn.EntityID == e {
			event = dyn
		}
		r.emitCreate(sid, e, event)
	}
	for _, e := range removes {
		r.removeViewerDestroy(sid, e)
	}
}

// addViewerCreate EnsureVisibles entity for sid and emits its 204
// (spec §7.4.5). The update causing visibility supplies
// position/yaw/speed; kind/proto always come from the presentation
// source. Already-visible targets are left alone (no duplicate
// 204); failures fail the recipient closed.
func (r *FanoutRuntime) addViewerCreate(sid session.ID, entity sim.EntityID, u *sim.MovementUpdate) {
	_, created, err := r.presence.EnsureVisible(sid, entity)
	if err != nil {
		r.failRecipient(sid, "ensure_visible", err)
		return
	}
	if !created {
		return
	}
	r.emitCreate(sid, entity, u)
}

// emitCreate sends one 204 for an already-EnsureVisible mapping
// using the recipient's current handle (spec §7.4.5). New-handle
// admission failure retires the handle (never reused) and fails the
// recipient; own-handle failure closes the owner without hiding.
func (r *FanoutRuntime) emitCreate(sid session.ID, entity sim.EntityID, u *sim.MovementUpdate) {
	pres, ok := r.source.Entity(entity)
	if !ok {
		r.failRecipient(sid, "presentation_missing", ErrPresentationMissing)
		return
	}
	h, visible, err := r.presence.VisibleHandle(sid, entity)
	if err != nil || !visible {
		r.failRecipient(sid, "handle_missing", err)
		return
	}
	pos, yaw, speed := pres.Position, pres.Yaw, pres.Speed
	if u != nil {
		pos, yaw, speed = u.Position, u.Yaw, u.Speed
	}
	wire, err := WirePosition(pos)
	if err != nil {
		r.failRecipient(sid, "wire_position", err)
		return
	}
	entry := proto.EntityEntry{
		Entity: uint32(h),
		Kind:   pres.Kind,
		Proto:  pres.Proto,
		Pos:    wire,
		Angle:  yaw,
		Speed:  speed,
	}
	err = r.tryCritical(sid, proto.OpcodeEntityCreate,
		func(e *proto.Encoder) error {
			proto.EntityCreate{Entity: entry}.Encode(e)
			return nil
		})
	if err != nil {
		if snap, serr := r.presence.Snapshot(sid); serr != nil || snap.EntityID != entity {
			_, _, _ = r.presence.HideVisible(sid, entity)
		}
		r.failRecipient(sid, "create_critical", err)
		return
	}
	r.deleteThrottle(fanoutThrottleKey{sid: sid, entity: entity})
	_ = r.afterCreate(sid, pres, h)
}

// removeViewerDestroy emits 206 with the OLD handle then retires the
// mapping (spec §7.4.5, v0.3.24): before admitting the critical 206
// it cancels any still-queued 205 for the same recipient handle, so
// a stale queued 205 can never physically appear after the 206.
// Critical failure still retires: the recipient is already failed
// closed and reconnects/resyncs.
func (r *FanoutRuntime) removeViewerDestroy(sid session.ID, entity sim.EntityID) error {
	h, visible, err := r.presence.VisibleHandle(sid, entity)
	if err != nil || !visible {
		return err
	}
	if p, perr := r.producerFor(sid); perr == nil {
		// Canceled → stale queued 205 gone; InFlight → that 205
		// owns the writer and completes before the 206; NotQueued
		// → proceed; Closed → retire anyway (resync owns
		// recovery). The result never blocks the 206.
		_ = p.CancelState(StateKey{Kind: proto.OpcodeEntityMove, ID: uint64(h)})
	}
	if cerr := r.tryCritical(sid, proto.OpcodeEntityRemove,
		func(e *proto.Encoder) error {
			proto.EntityRemove{Entity: uint32(h)}.Encode(e)
			return nil
		}); cerr != nil {
		slog.Warn("gateway: fanout 206 critical failed, retiring anyway",
			"session", uint64(sid), "entity", uint64(entity), "err", cerr)
		r.failRecipient(sid, "remove_critical", cerr)
		err = cerr
	}
	_, _, _ = r.presence.HideVisible(sid, entity)
	r.deleteThrottle(fanoutThrottleKey{sid: sid, entity: entity})
	return err
}

// sendMove emits one throttled 205 to an already-visible recipient
// (spec §7.4.5). Owners carry the processed-input anchor; observers
// always see 0. State drops change nothing; closed recipients stop
// being targeted.
func (r *FanoutRuntime) sendMove(sid session.ID, u sim.MovementUpdate, isOwner bool) {
	h, visible, err := r.presence.VisibleHandle(sid, u.EntityID)
	if err != nil || !visible {
		return
	}
	key := fanoutThrottleKey{sid: sid, entity: u.EntityID}
	if r.throttled(key, h, u) {
		return
	}
	r.emitMove(key, h, u, isOwner)
}

// The pump has checked the handle and the normal stride or cutoff
// rule. Keep the same state lane and accounting for both paths.
func (r *FanoutRuntime) emitMove(key fanoutThrottleKey, h NetEntityID, u sim.MovementUpdate, isOwner bool) {
	sid := key.sid
	wire, err := WirePosition(u.Position)
	if err != nil {
		r.failRecipient(sid, "move_wire_position", err)
		return
	}
	var anchor uint32
	if isOwner {
		anchor = u.LastProcessedInputSeq
	}
	move := proto.EntityMove{
		Entity:                uint32(h),
		Pos:                   wire,
		Angle:                 u.Yaw,
		Speed:                 u.Speed,
		LastProcessedInputSeq: anchor,
	}
	p, err := r.producerFor(sid)
	if err != nil {
		r.failRecipient(sid, "move_no_producer", err)
		return
	}
	res, err := p.TryState(sid,
		StateKey{Kind: proto.OpcodeEntityMove, ID: uint64(h)},
		proto.OpcodeEntityMove, proto.MessageVersion1,
		func(e *proto.Encoder) error {
			move.Encode(e)
			return nil
		})
	if err != nil {
		r.failRecipient(sid, "move_state", err)
		return
	}
	switch res {
	case StateClosed:
		r.clearReady(sid)
	case StateDropped:
		// Coalescing budget shed newest state only: mapping and
		// throttle epoch are untouched; later movement corrects.
	case StateQueued, StateCoalesced:
		r.setThrottle(key, fanoutThrottle{sent: true, last: u.Tick})
	}
}

func (r *FanoutRuntime) tryCritical(sid session.ID, opcode uint16, encode func(*proto.Encoder) error) error {
	p, err := r.producerFor(sid)
	if err != nil {
		return err
	}
	return p.TryCritical(sid, opcode, proto.MessageVersion1, encode)
}

// EmitDeath fans one authoritative S→C 214 death frame to every
// currently-ready viewer of entity (spec §9.5.1l L2), each with
// its own recipient-local VisibleHandle as the wire victim.
// The controlling session is included exactly when it
// currently sees the victim. Viewer IDs are already a sorted
// copy; no Presence lock is held across outbound. A viewer
// whose mapping vanished mid-fanout is skipped harmlessly;
// one failed/slow recipient fails closed alone and never
// corrupts another recipient. Best effort; no error
// propagates to sim.
func (r *FanoutRuntime) EmitDeath(entity sim.EntityID) {
	r.membership.Lock()
	defer r.membership.Unlock()
	for _, sid := range r.readySubset(r.presence.Viewers(entity)) {
		h, visible, err := r.presence.VisibleHandle(sid, entity)
		if err != nil || !visible {
			continue
		}
		if err := r.tryCritical(sid, proto.OpcodeDeath,
			func(e *proto.Encoder) error {
				proto.Death{Victim: uint32(h)}.Encode(e)
				return nil
			}); err != nil {
			r.failRecipient(sid, "death_critical", err)
		}
	}
}

// RelocateEntity reconciles Presence/fanout for an accepted
// post-death teleport to the authoritative position carried
// by snap (spec §9.5.1l L5). It is NOT ordinary movement:
// no intent is synthesized and no movement tick is awaited.
// It reuses the existing primitives only: the controller's
// Presence center is synchronized with the new
// authoritative cell, the victim's visible set is
// reconciled, stale old-cell viewer mappings retire via
// the existing 206 path (which cancels queued stale 205
// first), new-cell viewers discover the victim via the
// existing 204 path with the accepted position override,
// retained viewers get their stale queued 205 cancelled
// plus one forced fresh 205 at the new position (bypassing
// the 10 Hz movement throttle: a teleport is not a walk).
// It reports the controlling session, or false when the
// entity has no controller (disconnect/takeover race: the
// authoritative death stands, fresh reconnect owns
// recovery). Best effort; no error propagates to sim.
func (r *FanoutRuntime) RelocateEntity(snap sim.EntitySnapshot, tick uint32) (session.ID, bool) {
	r.membership.Lock()
	defer r.membership.Unlock()
	cell, err := world.CellForPosition(snap.Position)
	if err != nil {
		slog.Error("gateway: death relocation invalid authoritative position",
			"entity", uint64(snap.ID), "err", err)
		return 0, false
	}
	owner, controlled := r.presence.Controller(snap.ID)
	// Record the relocation BEFORE any presentation or
	// subscription change so a concurrently dispatched
	// stale movement event can never resurrect pre-death
	// visibility, repaint a stale position, or drag the
	// owner's center back to the pre-death cell.
	r.setRelocationTick(snap.ID, tick)
	if index, ok := r.source.(*PresentationIndex); ok {
		index.relocate(snap, tick)
	}
	var previous PresenceSnapshot
	var delta SubscriptionDelta
	if controlled {
		if osnap, serr := r.presence.Snapshot(owner); serr != nil {
			controlled = false
		} else if osnap.CenterCell != cell {
			previous = osnap
			var uerr error
			if delta, uerr = r.presence.UpdateCenter(owner, cell); uerr != nil {
				slog.Error("gateway: death relocation owner center update",
					"session", uint64(owner), "err", uerr)
				// The relocation did not happen: roll
				// back the staleness record so future
				// movement for the entity still flows.
				r.clearRelocationTick(snap.ID)
				return 0, false
			}
		}
	}
	dyn := &sim.MovementUpdate{
		EntityID:              snap.ID,
		Position:              snap.Position,
		Yaw:                   snap.Yaw,
		Speed:                 snap.Speed,
		Tick:                  tick,
		LastProcessedInputSeq: snap.LastProcessedInputSeq,
	}
	if previous.Streamed && r.isReady(owner) {
		r.changeCoverage(previous, delta, *dyn)
	}
	desired := r.readySubset(r.presence.Subscribers(cell))
	current := r.readySubset(r.presence.Viewers(snap.ID))
	desiredSet := toSessionSet(desired)
	currentSet := toSessionSet(current)
	for _, sid := range desired {
		if !currentSet[sid] {
			r.addViewerCreate(sid, snap.ID, dyn)
		}
	}
	for _, sid := range current {
		if !desiredSet[sid] {
			r.removeViewerDestroy(sid, snap.ID)
		}
	}
	for _, sid := range current {
		if !desiredSet[sid] {
			continue
		}
		r.refreshViewerPosition(sid, snap.ID, dyn, controlled && sid == owner)
	}
	if controlled && !previous.Streamed && r.isReady(owner) {
		r.reconcileVisibleSet(owner, nil)
	}
	return owner, controlled
}

// refreshViewerPosition cancels a retained viewer's stale
// queued 205 for entity and emits one forced fresh 205 at
// the accepted post-death dynamics (spec §9.5.1l L5): the
// same CancelState-before-new-state discipline as the 206
// path, so a stale queued 205 can never appear after the
// teleport. Throttle state is reset for the new visibility
// epoch first so the forced update is never suppressed.
func (r *FanoutRuntime) refreshViewerPosition(sid session.ID, entity sim.EntityID, dyn *sim.MovementUpdate, isOwner bool) {
	h, visible, err := r.presence.VisibleHandle(sid, entity)
	if err != nil || !visible {
		return
	}
	if p, perr := r.producerFor(sid); perr == nil {
		_ = p.CancelState(StateKey{Kind: proto.OpcodeEntityMove, ID: uint64(h)})
	}
	r.deleteThrottle(fanoutThrottleKey{sid: sid, entity: entity})
	anchor := dyn.LastProcessedInputSeq
	if !isOwner {
		anchor = 0
	}
	wire, err := WirePosition(dyn.Position)
	if err != nil {
		r.failRecipient(sid, "relocate_wire_position", err)
		return
	}
	move := proto.EntityMove{
		Entity:                uint32(h),
		Pos:                   wire,
		Angle:                 dyn.Yaw,
		Speed:                 dyn.Speed,
		LastProcessedInputSeq: anchor,
	}
	p, err := r.producerFor(sid)
	if err != nil {
		r.failRecipient(sid, "relocate_no_producer", err)
		return
	}
	res, err := p.TryState(sid,
		StateKey{Kind: proto.OpcodeEntityMove, ID: uint64(h)},
		proto.OpcodeEntityMove, proto.MessageVersion1,
		func(e *proto.Encoder) error {
			move.Encode(e)
			return nil
		})
	if err != nil {
		r.failRecipient(sid, "relocate_state", err)
		return
	}
	switch res {
	case StateClosed:
		r.clearReady(sid)
	case StateDropped:
	case StateQueued, StateCoalesced:
		r.setThrottle(fanoutThrottleKey{sid: sid, entity: entity},
			fanoutThrottle{sent: true, last: dyn.Tick})
	}
}

// handleBootstrap brings one committed session to fanout-ready
// (spec §7.4.4): deterministic EntityID-ascending 204s (own handle 1
// included), then ready=true, then existing-viewer notification for
// the new controlled entity. Any joining-session failure leaves
// ready=false for the runtime rollback path.
func (r *FanoutRuntime) handleBootstrap(sid session.ID) error {
	snap, err := r.presence.Snapshot(sid)
	if err != nil {
		return err
	}
	if plan := r.presence.entryPlan(sid); plan != nil {
		return r.reconcileBaseline(snap, plan)
	}
	seen := map[sim.EntityID]struct{}{snap.EntityID: {}}
	for _, c := range snap.Cells {
		for _, pres := range r.source.EntitiesInCell(c) {
			seen[pres.EntityID] = struct{}{}
		}
	}
	ids := make([]sim.EntityID, 0, len(seen))
	for e := range seen {
		ids = append(ids, e)
	}
	slices.Sort(ids)
	if _, ok := r.source.Entity(snap.EntityID); !ok {
		return fmt.Errorf("%w: own entity %d", ErrPresentationMissing, uint64(snap.EntityID))
	}
	for _, e := range ids {
		if _, _, err := r.presence.EnsureVisible(sid, e); err != nil {
			return err
		}
		if berr := r.emitCreateBoot(sid, snap, e); berr != nil {
			return berr
		}
	}
	r.setReady(sid)
	r.notifyExistingViewers(snap)
	return nil
}

// emitCreateBoot sends one bootstrap 204 from presentation state.
// New-handle failure retires the handle; own-handle failure closes
// the joining session without hiding.
func (r *FanoutRuntime) emitCreateBoot(sid session.ID, snap PresenceSnapshot, entity sim.EntityID) error {
	pres, ok := r.source.Entity(entity)
	if !ok {
		r.failRecipient(sid, "bootstrap_presentation_missing", ErrPresentationMissing)
		return fmt.Errorf("%w: entity %d", ErrPresentationMissing, uint64(entity))
	}
	return r.emitCaptured(snap, pres)
}

func (r *FanoutRuntime) emitCaptured(snap PresenceSnapshot, pres EntityPresentation) error {
	sid, entity := snap.SessionID, pres.EntityID
	h, visible, err := r.presence.VisibleHandle(sid, entity)
	if err != nil || !visible {
		r.failRecipient(sid, "bootstrap_handle_missing", err)
		if err == nil {
			err = ErrFanoutNoProducer
		}
		return err
	}
	wire, err := WirePosition(pres.Position)
	if err != nil {
		r.failRecipient(sid, "bootstrap_wire_position", err)
		return err
	}
	entry := proto.EntityEntry{
		Entity: uint32(h),
		Kind:   pres.Kind,
		Proto:  pres.Proto,
		Pos:    wire,
		Angle:  pres.Yaw,
		Speed:  pres.Speed,
	}
	if err := r.tryCritical(sid, proto.OpcodeEntityCreate,
		func(e *proto.Encoder) error {
			proto.EntityCreate{Entity: entry}.Encode(e)
			return nil
		}); err != nil {
		if entity != snap.EntityID {
			_, _, _ = r.presence.HideVisible(sid, entity)
		}
		r.failRecipient(sid, "bootstrap_create_critical", err)
		return err
	}
	r.deleteThrottle(fanoutThrottleKey{sid: sid, entity: entity})
	return r.afterCreate(sid, pres, h)
}

// notifyExistingViewers exposes a freshly bootstrapped controlled
// entity to every OTHER ready session subscribed to its cell (spec
// §7.4.4). One viewer's failure closes only that viewer.
func (r *FanoutRuntime) notifyExistingViewers(snap PresenceSnapshot) {
	r.membership.Lock()
	defer r.membership.Unlock()
	ownPres, ok := r.source.Entity(snap.EntityID)
	if !ok {
		return
	}
	cell, err := world.CellForPosition(ownPres.Position)
	if err != nil {
		return
	}
	for _, other := range r.readySubset(r.presence.Subscribers(cell)) {
		if other == snap.SessionID {
			continue
		}
		r.addViewerCreate(other, snap.EntityID, nil)
	}
}

// handleRemove processes the post-sim-remove cleanup control (spec
// §7.4.6): source goes not-ready with throttle cleared, ready
// viewers get 206 with mapping retirement, the source gets no own
// 206. Non-ready viewers retire silently (no wire debt).
func (r *FanoutRuntime) handleRemove(sid session.ID, entity sim.EntityID) error {
	r.membership.Lock()
	defer r.membership.Unlock()
	r.clearReady(sid)
	r.clearThrottleFor(sid, entity)
	r.clearRelocationTick(entity)
	viewers := r.presence.Viewers(entity)
	for _, v := range viewers {
		if v == sid {
			continue
		}
		if r.isReady(v) {
			r.removeViewerDestroy(v, entity)
		} else if r.presence.entryPlan(v) != nil {
			// A streamed 203 already exposed this handle. Cutover owes it a 206.
			continue
		} else if _, _, err := r.presence.HideVisible(v, entity); err != nil {
			slog.Warn("gateway: fanout silent retire failed",
				"session", uint64(v), "entity", uint64(entity), "err", err)
		}
	}
	return nil
}

func toSessionSet(ids []session.ID) map[session.ID]bool {
	set := make(map[session.ID]bool, len(ids))
	for _, sid := range ids {
		set[sid] = true
	}
	return set
}
