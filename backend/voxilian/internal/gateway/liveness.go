package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/dlukt/voxilian/internal/session"
)

// Frozen transport-liveness constants (spec §7.4.7). None is user
// config; all are internal policy.
const (
	// HeartbeatPingInterval is the preserved Ping/Pong cadence: 15 s.
	HeartbeatPingInterval = 15 * time.Second
	// HeartbeatPingTimeout bounds one Ping's wait for the matching
	// Pong: 15 s.
	HeartbeatPingTimeout = 15 * time.Second
	// StaleSweepInterval is the stale-presence sweep cadence: 30 s.
	StaleSweepInterval = 30 * time.Second
	// DisconnectCleanupTimeout bounds raw-disconnect/stale world
	// cleanup attempts on a fresh background context: 5 s.
	DisconnectCleanupTimeout = 5 * time.Second
)

// Pinger is the gateway-local WebSocket liveness seam (spec §7.4.7):
// one Ping sends a WebSocket control frame and waits for the matching
// Pong while the normal reader processes control frames. It is
// deliberately NOT part of session.Connection so transport-neutral
// session fakes never need WebSocket control-frame behavior.
type Pinger interface {
	Ping(ctx context.Context) error
}

// SessionReaper owns unexpected-transport-disconnect cleanup, stale
// heartbeat cleanup, and retry of detached world sessions (spec
// §7.4.7). It reuses the SAME WorldExit composition the
// CharacterHandler and EnterWorldHandler takeover use — there is no
// second cleanup implementation — and never handles opcode 126.
type SessionReaper struct {
	registry  *session.Registry
	presence  *PresenceRegistry
	worldExit WorldExit
}

// NewSessionReaper wires a SessionReaper. Every dependency is
// required: registry, presence, and the shared flush-first WorldExit
// composition.
func NewSessionReaper(registry *session.Registry, presence *PresenceRegistry, worldExit WorldExit) (*SessionReaper, error) {
	if registry == nil {
		return nil, errors.New("gateway: session registry is required")
	}
	if presence == nil {
		return nil, errors.New("gateway: presence registry is required")
	}
	if worldExit == nil {
		return nil, errors.New("gateway: world exit is required")
	}
	return &SessionReaper{registry: registry, presence: presence, worldExit: worldExit}, nil
}

// Reap performs idempotent disconnect/stale cleanup for sid (spec
// §7.4.7). Concurrent causes (read error, CloseNow, ACK lag, heartbeat
// timeout, hard auth expiry, kicked retirement, stale sweep) are safe:
// an authenticated session is guarded and re-read under its account
// lifecycle serialization, so no destructive WorldExit can race a
// leave/takeover/delete/enter and no double teardown follows a
// successful removal. The caller has already stopped the outbound
// queue, cancelled the authorization timer, and stopped the ping loop.
//
// No active world Presence (CONNECTED, AUTHENTICATED, or a
// CHARACTER_SELECTED session whose enter already rolled back) needs
// only Registry.Remove. A still-owned IN_WORLD + character + active
// Presence runs the flush-first WorldExit on a NEW bounded background
// context — never a dead request context — then CompleteLeaveWorld and
// Registry.Remove.
//
// A returned error means cleanup was intentionally NOT completed: the
// registry entry, Presence, sim entity, and fanout state are retained
// as world-cleanup-pending for the next sweep or a legitimate
// same-account takeover. Never Registry.Remove on world-cleanup
// failure.
func (re *SessionReaper) Reap(sid session.ID, cause string) error {
	return re.reap(context.Background(), sid, cause)
}

func (re *SessionReaper) reap(parent context.Context, sid session.ID, cause string) error {
	if err := parent.Err(); err != nil {
		return err
	}
	snap, ok := re.registry.Get(sid)
	if !ok {
		return nil
	}
	if snap.AccountID > 0 {
		unlock, err := re.registry.LockAccountContext(parent, snap.AccountID)
		if err != nil {
			return err
		}
		defer unlock()
		// Authoritative re-read under the guard: never trust the
		// pre-lock snapshot.
		snap, ok = re.registry.Get(sid)
		if !ok {
			return nil
		}
	}
	if _, perr := re.presence.Snapshot(sid); perr != nil {
		// No active world Presence: plain registry removal suffices.
		re.remove(snap, cause)
		return nil
	}
	if snap.State != session.StateInWorld || !snap.HasCharacter || snap.CharacterID == 0 {
		if cause == shutdownCause {
			return errOrphanedPresence
		}
		// Presence without a fully-owned IN_WORLD binding cannot exist
		// through the staged enter path (activation follows
		// CompleteEnterWorld): a loud internal invariant. Fail closed
		// by deactivating the orphaned Presence and removing the
		// session rather than wedging retry loops.
		slog.Error("gateway: reap invariant: presence without owned world binding",
			"session", uint64(sid), "state", snap.State.String(),
			"cause", cause)
		_, _ = re.presence.Deactivate(sid)
		re.remove(snap, cause)
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, DisconnectCleanupTimeout)
	defer cancel()
	if err := re.worldExit.ExitWorld(ctx, sid, snap.AccountID, snap.CharacterID); err != nil {
		// World state is NOT torn down: retain the registry entry,
		// Presence, entity, and fanout for the next sweep/takeover.
		return fmt.Errorf("gateway: reap world exit (%s): %w", cause, err)
	}
	if err := re.registry.CompleteLeaveWorld(sid, snap.CharacterID); err != nil {
		if !errors.Is(err, session.ErrNotFound) {
			// World state is already gone; a registry entry claiming
			// IN_WORLD would be the worse invariant (spec §7.4.7).
			slog.Error("gateway: reap complete-leave invariant",
				"session", uint64(sid), "cause", cause, "err", err)
		}
	}
	re.remove(snap, cause)
	return nil
}

// The writer assigns sequences from the registry only after taking
// its physical write slot. Retire the queue before that source goes
// away so a late 205 cannot force-close the socket during the flush.
func (re *SessionReaper) remove(snap session.Snapshot, cause string) {
	if cause == shutdownCause {
		if producer, ok := snap.Conn.(OutboundProducer); ok {
			producer.StopOutbound(shutdownCause)
		}
	}
	re.registry.Remove(snap.ID)
}

// Ticker is the deterministic timer seam (spec §7.4.7): production
// wraps time.Ticker; tests pulse manually with no sleeps.
type Ticker interface {
	// Fire yields each period elapsed.
	Fire() <-chan time.Time
	// Stop releases the timer.
	Stop()
}

// TickerFactory builds one Ticker for a period.
type TickerFactory func(period time.Duration) Ticker

// prodTicker adapts time.Ticker.
type prodTicker struct {
	t *time.Ticker
}

func (p *prodTicker) Fire() <-chan time.Time { return p.t.C }
func (p *prodTicker) Stop()                  { p.t.Stop() }

// ProdTickerFactory is the production TickerFactory.
func ProdTickerFactory(period time.Duration) Ticker {
	return &prodTicker{t: time.NewTicker(period)}
}

// A loop owns both its ticker and any outstanding wait for a Pong.
// Concurrent local and server shutdown are safe on a CancelFunc.
type pingLoop struct {
	shutdown context.CancelFunc
	done     chan struct{}
}

// TransportLiveness composes PresenceRegistry, SessionReaper, NowFunc,
// and a ticker factory into the server-level liveness runtime (spec
// §7.4.7): exactly one 30 s stale-sweep goroutine plus at most one
// 15 s heartbeat ping loop per accepted WebSocket. The liveness owns
// every started ping loop strongly enough that Close stops them all.
// Construct with NewTransportLiveness; Start the sweep; Close is
// idempotent.
type TransportLiveness struct {
	presence  *PresenceRegistry
	registry  *session.Registry
	reaper    *SessionReaper
	now       NowFunc
	newTicker TickerFactory

	mu        sync.Mutex
	stopSweep chan struct{}
	closed    bool
	pingers   map[session.ID]*pingLoop
	wg        sync.WaitGroup
}

// NewTransportLiveness wires a TransportLiveness. Presence, registry,
// reaper, clock, and ticker factory are all required. It starts
// nothing; call Start for the sweep loop.
func NewTransportLiveness(presence *PresenceRegistry, registry *session.Registry, reaper *SessionReaper, now NowFunc, newTicker TickerFactory) (*TransportLiveness, error) {
	if presence == nil {
		return nil, errors.New("gateway: presence registry is required")
	}
	if registry == nil {
		return nil, errors.New("gateway: session registry is required")
	}
	if reaper == nil {
		return nil, errors.New("gateway: session reaper is required")
	}
	if now == nil {
		return nil, errors.New("gateway: clock is required")
	}
	if newTicker == nil {
		return nil, errors.New("gateway: ticker factory is required")
	}
	return &TransportLiveness{
		presence:  presence,
		registry:  registry,
		reaper:    reaper,
		now:       now,
		newTicker: newTicker,
		pingers:   make(map[session.ID]*pingLoop),
	}, nil
}

// Reaper exposes the composed SessionReaper (the Server teardown path
// delegates to it).
func (l *TransportLiveness) Reaper() *SessionReaper { return l.reaper }

// Start starts the single 30 s stale-sweep goroutine. Idempotent; a
// closed liveness never restarts. The open/closed decision, stopSweep
// publication, WaitGroup accounting, and sweep launch ownership form
// one lifecycle transition under the mutex, so no positive Add can
// race a zero-count Wait after Close begins.
func (l *TransportLiveness) Start() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.stopSweep != nil {
		return
	}
	stop := make(chan struct{})
	l.stopSweep = stop
	l.wg.Add(1)
	go l.sweepLoop(stop)
}

// Close stops the stale-sweep loop and EVERY active registered ping
// loop, prevents any future StartPinger from creating another loop,
// and waits for the sweep + all ping loops to exit (spec §7.4.7,
// v0.3.24). Idempotent. It does not require the WebSocket transport
// itself to close first, and it reaps/closes no session merely to
// stop liveness.
func (l *TransportLiveness) Close() {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		l.wg.Wait()
		return
	}
	l.closed = true
	stop := l.stopSweep
	loops := make([]*pingLoop, 0, len(l.pingers))
	for _, lp := range l.pingers {
		loops = append(loops, lp)
	}
	// Clear the registry so exiting goroutines (and any in-flight
	// superseded loop) find nothing to double-remove; each loop is
	// stopped exactly once via its idempotent shutdown below.
	l.pingers = make(map[session.ID]*pingLoop)
	l.mu.Unlock()
	if stop != nil {
		close(stop)
	}
	for _, lp := range loops {
		lp.shutdown()
	}
	l.wg.Wait()
}

func (l *TransportLiveness) sweepLoop(stop <-chan struct{}) {
	defer l.wg.Done()
	ticker := l.newTicker(StaleSweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.Fire():
			l.Sweep()
		}
	}
}

// Sweep runs one stale sweep (spec §7.4.7) over the sorted
// StaleSessions(Now()) result: each stale session gets CloseNow on a
// live connection and reaper cleanup in sorted order. A WorldExit
// failure retains the stale world session for the NEXT sweep. It
// returns stale presences with no corresponding registry entry — an
// internal invariant that is already logged loudly, never silently
// accepted.
func (l *TransportLiveness) Sweep() []session.ID {
	var orphans []session.ID
	for _, sid := range l.presence.StaleSessions(l.now()) {
		l.mu.Lock()
		stopped := l.closed
		l.mu.Unlock()
		if stopped {
			break
		}
		snap, ok := l.registry.Get(sid)
		if !ok {
			orphans = append(orphans, sid)
			slog.Error("gateway: stale presence without session entry",
				"session", uint64(sid))
			continue
		}
		if snap.Conn != nil {
			_ = snap.Conn.CloseNow()
		}
		if err := l.reaper.Reap(sid, "stale_sweep"); err != nil {
			slog.Warn("gateway: stale world cleanup retained for retry",
				"session", uint64(sid), "err", err)
		}
	}
	return orphans
}

// StartPinger starts ONE heartbeat ping loop for an accepted
// connection (spec §7.4.7): each 15 s pulse pings only when the
// session has an active Presence (the pre-world baseline never pings).
// A successful Pong touches the heartbeat at the injected Now;
// application frames never count. A ping failure CloseNows the
// transport without touching the heartbeat — authoritative world
// cleanup belongs to the reaper. The returned stop ends the loop; it
// is idempotent and safe to call from teardown, and races safely
// with the global Close (spec §7.4.7, v0.3.24).
//
// Lifecycle under the liveness mutex: a closed liveness starts no
// ticker and no goroutine and returns a safe idempotent no-op stop.
// Otherwise the loop is registered and WaitGroup-accounted BEFORE
// the mutex is released, so no positive Add can race a zero-count
// Wait after Close begins. A session never has two simultaneously
// registered loops: re-starting supersedes (stops) the previous one.
// A completed/stopped loop removes itself from the registry only if
// it is still the registered one.
func (l *TransportLiveness) StartPinger(sid session.ID, p Pinger) (stop func()) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return func() {}
	}
	if old, ok := l.pingers[sid]; ok {
		old.shutdown()
		delete(l.pingers, sid)
	}
	ctx, stopLoop := context.WithCancel(context.Background())
	loop := &pingLoop{shutdown: stopLoop, done: make(chan struct{})}
	l.pingers[sid] = loop
	ticker := l.newTicker(HeartbeatPingInterval)
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		defer close(loop.done)
		defer ticker.Stop()
		defer func() {
			l.mu.Lock()
			if cur, ok := l.pingers[sid]; ok && cur == loop {
				delete(l.pingers, sid)
			}
			l.mu.Unlock()
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.Fire():
				l.pingOnce(ctx, sid, p)
			}
		}
	}()
	l.mu.Unlock()
	return sync.OnceFunc(func() {
		loop.shutdown()
		<-loop.done
	})
}

func (l *TransportLiveness) pingOnce(parent context.Context, sid session.ID, p Pinger) {
	if parent.Err() != nil {
		return
	}
	if _, err := l.presence.Snapshot(sid); err != nil {
		// No active Presence: skip the ping entirely.
		return
	}
	ctx, cancel := context.WithTimeout(parent, HeartbeatPingTimeout)
	defer cancel()
	err := p.Ping(ctx)
	if parent.Err() != nil {
		return
	}
	if err != nil {
		// No heartbeat touch; the reaper owns authoritative world
		// cleanup after the read loop unblocks.
		if snap, ok := l.registry.Get(sid); ok && snap.Conn != nil {
			_ = snap.Conn.CloseNow()
		}
		return
	}
	// TouchHeartbeat after a concurrent deactivation reports
	// ErrPresenceNotFound: normal lifecycle convergence, never a
	// recreate.
	_ = l.presence.TouchHeartbeat(sid, l.now())
}
