package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
)

// ReauthGrace is the canonical hard authorization grace period
// (spec §6.2.2): authorizationDeadline = TokenExp + ReauthGrace. At or
// after the deadline no new opcode is dispatched, a best-effort 202
// session_expired goes out, and the connection closes. Defined once,
// here, where the connection deadline is owned.
const ReauthGrace = 90 * time.Second

// errAuthDeadline ends a connection whose hard authorization deadline
// has passed. It is internal: the client already received (best-effort)
// a 202 session_expired.
var errAuthDeadline = errors.New("gateway: authorization deadline exceeded")

// AccountProvisioner maps a validated subject to its durable account.
// *store.PGStore satisfies this structurally; the gateway never imports
// the store package, pgx, or sqlc.
type AccountProvisioner interface {
	EnsureAccount(ctx context.Context, sub string, email *string) (int64, error)
}

// LoginSanctions is implemented alongside AccountProvisioner by the
// live store. A failed lookup must leave the session unbound.
type LoginSanctions interface {
	Banned(ctx context.Context, accountID int64, at time.Time) (bool, error)
}

// AccountProvisionerFunc adapts a plain function to an
// AccountProvisioner (nil-guard defaults, tests).
type AccountProvisionerFunc func(ctx context.Context, sub string, email *string) (int64, error)

// EnsureAccount implements AccountProvisioner.
func (f AccountProvisionerFunc) EnsureAccount(ctx context.Context, sub string, email *string) (int64, error) {
	return f(ctx, sub, email)
}

// NowFunc supplies wall-clock authorization time. Simulation tick and
// authorization time are different concepts: TickFunc never drives JWT
// expiry or deadline checks.
type NowFunc func() time.Time

// CancelFunc releases a scheduled callback.
type CancelFunc func()

// ScheduleFunc arranges fn to run at wall-clock time at and returns its
// cancellation. Production uses time.AfterFunc; tests use a manual
// deterministic scheduler.
type ScheduleFunc func(at time.Time, fn func()) CancelFunc

// TickFunc supplies the S→C frame tick. T1 owns no sim, so the tick
// source is injected; tests use a deterministic constant and M4 will
// supply the real sim tick.
type TickFunc func() uint32

// WelcomeFunc supplies the 200 welcome payload for a successful hello
// without importing world/sim/config into the gateway.
type WelcomeFunc func(ctx context.Context) proto.Welcome

// SendFunc is the narrow responder handed to MessageHandlers: it
// allocates the session's next S→C sequence number, frames the payload
// with proto.EncodeFrame, and writes one binary message. Handlers must
// not invent frame sequencing themselves.
type SendFunc func(opcode uint16, msgVersion uint16, encode func(*proto.Encoder) error) error

// MessageHandler owns the semantics of recognized C→S opcodes other
// than hello/reauth. T1 owns transport plus the lifecycle gate; later
// tasks (character CRUD, enter_world, gameplay) implement this seam.
type MessageHandler interface {
	Handle(
		ctx context.Context,
		sid session.ID,
		header proto.Header,
		payload *proto.Decoder,
		send SendFunc,
	) error
}

// ClientError asks the gateway to emit a 202 error reply with the given
// machine-readable code and keep the connection alive, without the
// handler importing WebSocket details.
type ClientError struct {
	Code    uint16
	Message string
}

// Error implements error.
func (e *ClientError) Error() string {
	return fmt.Sprintf("client error %d: %s", e.Code, e.Message)
}

// wsConnection adapts *websocket.Conn to session.Connection. It owns
// the connection's ONE application-writer serialization: a buffered
// channel used as a context-aware semaphore rather than a naked mutex,
// so a takeover kick write can bound its wait behind a stuck writer
// instead of blocking forever.
type wsConnection struct {
	traffic   TrafficObserver
	conn      *websocket.Conn
	writeGate chan struct{}
}

// newWSConnection wraps an accepted WebSocket connection; the writer
// gate is always initialized here so no construction path can share an
// uninitialized channel.
func newWSConnection(conn *websocket.Conn) *wsConnection {
	return &wsConnection{conn: conn, writeGate: make(chan struct{}, 1)}
}

// WriteBinary implements session.Connection: acquire the writer gate
// (context-aware, never a blind lock), invoke build exactly once
// inside the slot, write the returned frame as one binary message,
// release the gate.
func (w *wsConnection) WriteBinary(ctx context.Context, build session.BinaryFrameBuilder) error {
	select {
	case w.writeGate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	var sent []byte
	defer func() {
		<-w.writeGate
		if sent != nil && w.traffic != nil {
			w.observeWrite(sent)
		}
	}()
	frame, err := build()
	if err != nil {
		return err
	}
	if err = w.conn.Write(ctx, websocket.MessageBinary, frame); err == nil {
		sent = frame
	}
	return err
}

// Close implements session.Connection (graceful close handshake).
func (w *wsConnection) Close(reason string) error {
	return w.conn.Close(websocket.StatusNormalClosure, reason)
}

// CloseNow implements session.Connection: immediate transport close
// that deliberately does NOT acquire the writer gate — a forced
// takeover must be able to interrupt a stuck writer, a broken client,
// or a blocked old session.
func (w *wsConnection) CloseNow() error {
	return w.conn.CloseNow()
}

// Ping implements the gateway-local Pinger seam (spec §7.4.7): it
// sends one WebSocket Ping and waits for the matching Pong while the
// normal reader processes control frames. Control frames carry no
// opcode, seq, or tick, create no ACK debt, consume no outbound queue
// budget, and never touch the application writer gate — the websocket
// library owns control-frame synchronization.
func (w *wsConnection) Ping(ctx context.Context) error {
	return w.conn.Ping(ctx)
}

// ServerDeps wires a gateway. Registry is required; every nil seam gets
// a safe default (failing validator/provisioner, zero welcome/tick,
// wall clock, AfterFunc scheduling, no-op handler) so tests only set
// what they exercise. No DI framework, no config wiring (later tasks).
type ServerDeps struct {
	// TrustedProxies must overwrite X-Real-IP on every upgrade. Defaults to direct TCP peer addresses.
	TrustedProxies []netip.Prefix
	Registry       *session.Registry
	Validator      auth.Validator
	Accounts       AccountProvisioner
	// LoginReady checks persistence admission without I/O. Standalone
	// gateways may omit it. Reauth never provisions or queries PG.
	LoginReady func() bool
	Admin      admin.Service

	Welcome  WelcomeFunc
	Tick     TickFunc
	Now      NowFunc
	Schedule ScheduleFunc

	// Outbound is the per-session outbound queue policy (spec §7.1.1);
	// the zero value uses DefaultOutboundPolicy. OutboundObserver is
	// the no-op-by-default observation seam (spec §7.1.12).
	Outbound         OutboundPolicy
	OutboundObserver OutboundObserver
	Traffic          TrafficObserver

	// Liveness is the optional T5b2 transport-liveness composition
	// (spec §7.4.7): 30 s stale sweep, per-connection heartbeat ping
	// loops, and the reaper-aware disconnect teardown. nil keeps the
	// gateway world-free for frame/auth/ACK tests: no ping loop, no
	// sweep goroutine, and plain registry teardown on disconnect.
	Liveness *TransportLiveness

	Handler MessageHandler
}

// Server is the WebSocket edge: it accepts connections, registers one
// session per connection, validates access JWTs, provisions accounts,
// enforces the lifecycle permission gate plus the hard authorization
// deadline, and routes allowed messages to the handler seam. Construct
// with NewServer; tests instantiate it directly over httptest (no
// cmd/serve wiring in T2).
type Server struct {
	drain       *serverDrain
	authLimiter *authLimiter
	Registry    *session.Registry
	validator   auth.Validator
	accounts    AccountProvisioner
	loginReady  func() bool
	admin       admin.Service
	welcome     WelcomeFunc
	tick        TickFunc
	now         NowFunc
	schedule    ScheduleFunc
	outbound    OutboundPolicy
	observer    OutboundObserver
	traffic     TrafficObserver
	liveness    *TransportLiveness
	handler     MessageHandler
}

// NewServer builds a gateway from deps. When Liveness is configured it
// also starts the 30 s stale-sweep goroutine; pair with Close in that
// case.
func NewServer(deps ServerDeps) *Server {
	s := &Server{
		drain:       newServerDrain(),
		authLimiter: newAuthLimiter(deps.TrustedProxies),
		Registry:    deps.Registry,
		validator:   deps.Validator,
		accounts:    deps.Accounts,
		loginReady:  deps.LoginReady,
		admin:       deps.Admin,
		welcome:     deps.Welcome,
		tick:        deps.Tick,
		now:         deps.Now,
		schedule:    deps.Schedule,
		outbound:    deps.Outbound,
		observer:    deps.OutboundObserver,
		traffic:     deps.Traffic,
		liveness:    deps.Liveness,
		handler:     deps.Handler,
	}
	// Per-field policy defaulting (spec §7.1.1): every unset bound
	// independently receives its default, so a policy overriding only
	// the ACK window never discards its other valid overrides.
	s.outbound = s.outbound.orDefaults()
	if s.observer == nil {
		s.observer = noopOutboundObserver{}
	}
	if s.validator == nil {
		s.validator = auth.ValidatorFunc(func(context.Context, string) (auth.Identity, error) {
			return auth.Identity{}, errors.New("gateway: validator not configured")
		})
	}
	if s.loginReady == nil {
		s.loginReady = func() bool { return true }
	}
	if s.accounts == nil {
		s.accounts = AccountProvisionerFunc(func(context.Context, string, *string) (int64, error) {
			return 0, errors.New("gateway: account provisioner not configured")
		})
	}
	if s.welcome == nil {
		s.welcome = func(context.Context) proto.Welcome { return proto.Welcome{} }
	}
	if s.tick == nil {
		s.tick = func() uint32 { return 0 }
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.schedule == nil {
		s.schedule = prodSchedule
	}
	if s.liveness != nil {
		s.liveness.Start()
	}
	return s
}

// Close stops the transport-liveness sweep goroutine and waits for its
// exit (spec §7.4.7). Idempotent; it touches no session or
// connection. Servers built without Liveness close trivially.
func (s *Server) Close() {
	if s.liveness != nil {
		s.liveness.Close()
	}
}

// prodSchedule is the production ScheduleFunc.
func prodSchedule(at time.Time, fn func()) CancelFunc {
	d := time.Until(at)
	if d < 0 {
		d = 0
	}
	t := time.AfterFunc(d, fn)
	return func() { t.Stop() }
}

// connAuth is the per-connection authorization-deadline controller. It
// carries a reader-owned validation budget plus the timer generation, cancellation, and the
// done flag. Application-write serialization lives on the connection
// adapter, never here. The scheduled callback only ever terminates the
// connection whose generation and TokenExp it still matches: a
// successful reauth supersedes the old timer, and a late-firing stale
// callback can never disconnect the reauthenticated session.
type connAuth struct {
	operators         tokenBucket
	allowVerification func(time.Time) bool
	mu                sync.Mutex
	cancel            CancelFunc
	gen               uint64
	deadline          time.Time
	done              bool
}

// ServeHTTP accepts one WebSocket connection and serves it until it
// terminates, then stops its outbound queue (failing any pending
// synchronous waiters and ending the writer pump), cancels its deadline
// timer, stops its heartbeat ping loop, and tears the session down
// through the reaper-aware path (spec §7.4.7): with Liveness
// configured an IN_WORLD session gets flush-first world cleanup before
// registry removal; otherwise removal is direct as before.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.drain.admit(true) {
		http.Error(w, "server draining", http.StatusServiceUnavailable)
		return
	}
	defer s.drain.sockets.Done()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.drain.work.Done()
		slog.Warn("gateway: websocket accept failed", "err", err)
		return
	}
	wsConn := newWSConnection(conn)
	wsConn.traffic = s.traffic
	if s.traffic != nil {
		s.traffic.Socket(true)
		defer s.traffic.Socket(false)
	}
	// T5a (spec §7.1): every session's normal traffic flows through its
	// bounded two-lane outbound queue; the low-level wsConnection gate
	// stays the one physical serialization for queued AND terminal
	// (kicked / deadline) writes.
	out := newOutboundConn(OutboundDeps{
		Conn:     wsConn,
		Registry: s.Registry,
		Tick:     s.tick,
		Policy:   s.outbound,
		Observer: s.observer,
	})
	ctx, cancel := context.WithCancel(r.Context())
	aborted := make(chan struct{})
	stopAbort := context.AfterFunc(s.drain.transport, func() {
		cancel()
		_ = wsConn.CloseNow()
		close(aborted)
	})
	defer func() {
		if stopAbort() {
			_ = wsConn.Close("closing")
		} else {
			<-aborted
		}
		cancel()
		<-out.q.pumpDone
	}()
	// Bounded-memory transport rule (spec v0.3.8 §6): the application
	// frame ceiling is exactly 64 KiB. Oversized messages are terminated
	// by the transport with status 1009 and never parsed.
	conn.SetReadLimit(proto.MaxFrameSize)

	sid := s.Registry.Create(out)
	now := s.now()
	ca := &connAuth{allowVerification: s.authLimiter.connection(r, now), operators: newTokenBucket(4, now)}
	// T5b2 (spec §7.4.7): at most ONE heartbeat ping goroutine per
	// accepted WebSocket, stopped with the connection lifetime (the
	// read loop unblocks on CloseNow — including a forced takeover —
	// into this teardown).
	var stopPing func()
	if s.liveness != nil {
		stopPing = s.liveness.StartPinger(sid, wsConn)
	}
	defer func() {
		out.StopOutbound("client disconnected")
		s.cancelDeadline(ca)
		if stopPing != nil {
			stopPing()
		}
		if s.liveness == nil {
			s.teardownSession(sid)
		} else if s.drain.admit(false) {
			defer s.drain.work.Done()
			s.teardownSession(sid)
		}
	}()
	s.drain.work.Done()

	for {
		msgType, data, err := conn.Read(ctx)
		if err != nil {
			// Oversized messages die here by transport rule (status
			// 1009, already applied by the library): never parsed,
			// never answered with a 202.
			if errors.Is(err, websocket.ErrMessageTooBig) {
				slog.Warn("gateway: message too big, closing",
					"session", uint64(sid),
					"status", int(websocket.CloseStatus(err)))
			}
			return
		}
		if !s.drain.admit(false) {
			// Do not process a late frame or close an idle socket before the
			// supervisor has finished retiring the world.
			<-ctx.Done()
			return
		}
		if msgType == websocket.MessageBinary {
			err = s.handleBinary(ctx, ca, sid, data)
		} else {
			if s.traffic != nil {
				s.traffic.Frame(false, 0, len(data), 0)
			}
			err = s.sendError(ctx, sid, proto.ErrorCodeProtocol, "text websocket messages are not supported")
		}
		s.drain.work.Done()
		if err != nil {
			return
		}
	}
}

// teardownSession is the reaper-aware connection teardown (spec
// §7.4.7): outbound and deadline are already stopped by the caller.
// With Liveness configured, an IN_WORLD session gets flush-first
// world cleanup (sim entity, fanout, Presence) before its registry
// removal; a failed cleanup retains the registry entry as
// world-cleanup-pending for the next sweep or a same-account takeover
// rather than orphaning world state. Without Liveness the gateway
// stays world-free and removes directly as before.
func (s *Server) teardownSession(sid session.ID) {
	if s.liveness == nil {
		s.Registry.Remove(sid)
		return
	}
	if err := s.liveness.reaper.Reap(sid, "disconnect"); err != nil {
		slog.Warn("gateway: disconnect world cleanup retained for retry",
			"session", uint64(sid), "err", err)
	}
}

// handleBinary routes one binary message that passed the transport read
// limit. A non-nil return ends the connection; handled protocol
// violations reply 202 and return nil to keep the session alive.
func (s *Server) handleBinary(
	ctx context.Context,
	ca *connAuth,
	sid session.ID,
	data []byte,
) error {
	header, payload, err := proto.DecodeFrame(data)
	if s.traffic != nil {
		s.traffic.Frame(false, header.Opcode, len(data), 0)
	}
	if err != nil {
		msg := "malformed binary frame"
		if errors.Is(err, proto.ErrTruncated) {
			msg = "binary frame is shorter than protocol header"
		} else if errors.Is(err, proto.ErrFrameTooLarge) {
			msg = "binary frame exceeds the 64 KiB ceiling"
		}
		return s.replyError(ctx, sid, proto.ErrorCodeProtocol, msg)
	}
	// Unknown opcodes and client-sent S→C opcodes are protocol errors,
	// never bad_state, and never disconnect on the first offense.
	if !session.IsClientOpcode(header.Opcode) {
		return s.replyError(ctx, sid,
			proto.ErrorCodeProtocol,
			fmt.Sprintf("unsupported client opcode %d", header.Opcode))
	}
	snap, ok := s.Registry.Get(sid)
	if !ok {
		return errors.New("gateway: session vanished mid-connection")
	}
	// Incoming C→S seq/tick are opaque: no ordering, wrap, or
	// future-tick enforcement here (M3-T5/M4 own those).
	if !session.Allowed(snap.State, header.Opcode) {
		return s.replyError(ctx, sid,
			proto.ErrorCodeBadState,
			fmt.Sprintf("opcode %d is not allowed in %s", header.Opcode, snap.State))
	}
	// Hard authorization deadline, enforced synchronously before any
	// dispatch — handler, gameplay, or reauth. A CONNECTED session has
	// no established token and is exempt. The 202 goes out through the
	// DIRECT low-level writer on the same bounded budget the scheduled
	// deadline callback uses (spec §7.1.9): terminal control never
	// waits behind a saturated outbound queue and never inherits an
	// effectively unbounded request context.
	if snap.State != session.StateConnected &&
		!s.now().Before(snap.TokenExp.Add(ReauthGrace)) {
		s.terminateAuthDeadline(sid)
		return errAuthDeadline
	}
	switch header.Opcode {
	case proto.OpcodeHello:
		return s.finishStep(ctx, sid, s.handleHello(ctx, ca, sid, payload))
	case proto.OpcodeReauth:
		return s.finishStep(ctx, sid, s.handleReauth(ctx, ca, sid, snap, payload))
	case proto.OpcodeAdminCommand:
		return s.finishStep(ctx, sid, s.handleAdmin(ctx, ca, snap, header.Seq, payload))
	case proto.OpcodeAck:
		// Opcode 125 is gateway transport/flow-control behavior owned by
		// the Server itself (spec §7.1.11): it never reaches the handler
		// seam (CharacterHandler, EnterWorldHandler, or a future
		// gameplay handler).
		return s.finishStep(ctx, sid, s.handleAck(sid, payload))
	default:
		return s.dispatch(ctx, sid, header, payload)
	}
}

// replyError sends a 202 and keeps the session alive; a failed write
// ends the connection.
func (s *Server) replyError(
	ctx context.Context,
	sid session.ID,
	code uint16,
	msg string,
) error {
	if err := s.sendError(ctx, sid, code, msg); err != nil {
		return err
	}
	return nil
}

// finishStep maps a hello/reauth step result onto the wire: nil means
// the step already replied, a *ClientError becomes a 202, anything else
// is an internal failure that ends the connection.
func (s *Server) finishStep(
	ctx context.Context,
	sid session.ID,
	err error,
) error {
	if err == nil {
		return nil
	}
	var cerr *ClientError
	if errors.As(err, &cerr) {
		return s.replyError(ctx, sid, cerr.Code, cerr.Message)
	}
	return err
}

// handleHello serves opcode 100: decode, validate the access JWT,
// auto-provision the account, atomically establish identity
// (CONNECTED → AUTHENTICATED), arm the authorization deadline, and
// reply 200. JWT failure yields session_expired; provisioning failure
// yields retry; both leave the session CONNECTED with no partial
// authentication. Every reply uses MessageVersion1 and the next S→C
// session sequence.
func (s *Server) handleHello(
	ctx context.Context,
	ca *connAuth,
	sid session.ID,
	payload *proto.Decoder,
) error {
	hello, err := proto.DecodeHello(payload)
	if err != nil {
		return &ClientError{Code: proto.ErrorCodeProtocol, Message: "malformed hello payload"}
	}
	id, err := s.verifyAccess(ctx, ca, hello.AccessToken)
	if err != nil {
		return err
	}
	if !s.loginReady() {
		return &ClientError{Code: proto.ErrorCodeRetry, Message: "login unavailable, retry"}
	}
	var email *string
	if id.HasEmail {
		email = &id.Email
	}
	accountID, err := s.accounts.EnsureAccount(ctx, id.Sub, email)
	if err != nil {
		return &ClientError{Code: proto.ErrorCodeRetry, Message: "account provisioning unavailable"}
	}
	if err := s.publishLogin(ctx, sid, accountID, id); err != nil {
		if errors.Is(err, session.ErrBadState) || errors.Is(err, session.ErrNotFound) {
			return &ClientError{
				Code:    proto.ErrorCodeBadState,
				Message: "hello is not allowed in current session state",
			}
		}
		return err
	}
	s.armDeadline(ca, sid, id.ExpiresAt)
	welcome := s.welcome(ctx)
	return s.send(ctx, sid, proto.OpcodeWelcome, proto.MessageVersion1, func(e *proto.Encoder) error {
		welcome.Encode(e)
		return nil
	})
}

// Publish under the same guard as operator bans. A racing ban either
// precedes the check or observes this session when it enumerates sockets.
// Never wait for the welcome write under the account guard.
func (s *Server) publishLogin(ctx context.Context, sid session.ID, accountID int64, id auth.Identity) error {
	if checks, ok := s.accounts.(LoginSanctions); ok {
		unlock, err := s.Registry.LockAccountContext(ctx, accountID)
		if err != nil {
			return err
		}
		defer unlock()
		if !s.loginReady() {
			return &ClientError{Code: proto.ErrorCodeRetry, Message: "login unavailable, retry"}
		}
		banned, err := checks.Banned(ctx, accountID, s.now())
		if err != nil {
			return &ClientError{Code: proto.ErrorCodeRetry, Message: "access check unavailable"}
		}
		if banned {
			return &ClientError{Code: proto.ErrorCodeKicked, Message: "access suspended"}
		}
	}
	if !s.now().Before(id.ExpiresAt) {
		return &ClientError{Code: proto.ErrorCodeSessionExpired, Message: "authorization expired"}
	}
	if !s.loginReady() {
		return &ClientError{Code: proto.ErrorCodeRetry, Message: "login unavailable, retry"}
	}
	return s.Registry.AuthenticateWithAccess(sid, id.Sub, accountID, session.Access{ExpiresAt: id.ExpiresAt, Admin: id.Admin})
}

// handleReauth serves opcode 101 over an established session: decode,
// validate the new JWT (it must be currently valid — grace never
// extends token validity), require identical identity against the
// existing session, replace token expiry and role, reset the authorization
// deadline, and reply 201. The provisioner is never consulted: reauth
// keeps working during a PG outage. Any failure leaves identity,
// TokenExp, and remaining grace intact.
func (s *Server) handleReauth(
	ctx context.Context,
	ca *connAuth,
	sid session.ID,
	snap session.Snapshot,
	payload *proto.Decoder,
) error {
	reauth, err := proto.DecodeReauth(payload)
	if err != nil {
		return &ClientError{Code: proto.ErrorCodeProtocol, Message: "malformed reauth payload"}
	}
	id, err := s.verifyAccess(ctx, ca, reauth.AccessToken)
	if err != nil {
		return err
	}
	if err := s.Registry.ReauthenticateWithAccess(sid, id.Sub, snap.AccountID, session.Access{ExpiresAt: id.ExpiresAt, Admin: id.Admin}); err != nil {
		if errors.Is(err, session.ErrIdentityMismatch) ||
			errors.Is(err, session.ErrBadState) ||
			errors.Is(err, session.ErrNotFound) {
			return &ClientError{Code: proto.ErrorCodeSessionExpired, Message: "reauth identity mismatch"}
		}
		return err
	}
	s.armDeadline(ca, sid, id.ExpiresAt)
	return s.send(ctx, sid, proto.OpcodeReauthOK, proto.MessageVersion1, func(e *proto.Encoder) error {
		proto.ReauthOK{}.Encode(e)
		return nil
	})
}

// handleAck serves opcode 125 (spec §7.1.11) — cumulative ACK flow
// control, owned by the Server itself. The lifecycle permission gate
// already ran: only CHARACTER_SELECTED and IN_WORLD ACKs reach here
// (e.g. AUTHENTICATED + 125 became 202 bad_state earlier). A malformed
// payload is 202 protocol_error with the connection alive. A
// structurally valid ACK in CHARACTER_SELECTED — before the flow epoch
// exists — is a no-op with no reply and no flow mutation. In IN_WORLD
// the registry classifies advanced/duplicate/stale (no reply, current
// lag observed) and future/invalid (202 protocol_error; the 202 itself
// is ordinary NORMAL IN_WORLD traffic and consumes one flow sequence).
// No success reply is ever sent for a valid, stale, or duplicate ACK.
func (s *Server) handleAck(
	sid session.ID,
	payload *proto.Decoder,
) error {
	ack, err := proto.DecodeAck(payload)
	if err != nil {
		return &ClientError{Code: proto.ErrorCodeProtocol, Message: "malformed ack"}
	}
	snap, ok := s.Registry.Get(sid)
	if !ok {
		return fmt.Errorf("gateway: ack for vanished session %d", uint64(sid))
	}
	if snap.State == session.StateCharacterSelected {
		return nil
	}
	_, lag, err := s.Registry.ApplyAck(sid, ack.AckSeq)
	if err != nil {
		if errors.Is(err, session.ErrFutureAck) {
			return &ClientError{Code: proto.ErrorCodeProtocol, Message: "ack ahead of sent flow"}
		}
		// ErrBadState / ErrInvariant / ErrNotFound: internal failure —
		// the gate established IN_WORLD and an active epoch moments ago.
		return err
	}
	// Observed after ApplyAck returned: no observer callback ever runs
	// inside the registry lock (spec §7.1.12).
	s.observer.AckLag(lag)
	return nil
}

// dispatch passes an allowed non-connect opcode to the handler seam with
// a responder that always allocates framing. A *ClientError becomes a
// 202 with the connection alive; an unexpected internal error is logged
// and ends the connection.
func (s *Server) dispatch(
	ctx context.Context,
	sid session.ID,
	header proto.Header,
	payload *proto.Decoder,
) error {
	if s.handler == nil {
		return nil
	}
	send := func(opcode uint16, msgVersion uint16, encode func(*proto.Encoder) error) error {
		return s.send(ctx, sid, opcode, msgVersion, encode)
	}
	if err := s.handler.Handle(ctx, sid, header, payload, send); err != nil {
		var cerr *ClientError
		if errors.As(err, &cerr) {
			return s.replyError(ctx, sid, cerr.Code, cerr.Message)
		}
		slog.Error("gateway: handler internal failure", "session", uint64(sid),
			"opcode", header.Opcode, "err", err)
		return err
	}
	return nil
}

// armDeadline schedules TokenExp + ReauthGrace for this connection,
// cancelling/superseding any previous timer. The callback only fires
// for its own generation and TokenExp, so a stale timer can never
// disconnect a reauthenticated session.
func (s *Server) armDeadline(ca *connAuth, sid session.ID, tokenExp time.Time) {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if ca.cancel != nil {
		ca.cancel()
		ca.cancel = nil
	}
	if ca.done {
		return
	}
	ca.gen++
	gen := ca.gen
	dl := tokenExp.Add(ReauthGrace)
	ca.deadline = dl
	ca.cancel = s.schedule(dl, func() { s.onDeadline(ca, sid, gen, dl) })
}

// cancelDeadline releases the connection's timer at teardown so no
// timer retains the connection/session.
func (s *Server) cancelDeadline(ca *connAuth) {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	ca.done = true
	if ca.cancel != nil {
		ca.cancel()
		ca.cancel = nil
	}
}

// deadlineWriteBudget bounds the best-effort DIRECT session_expired
// write (spec §7.1.9): a saturated outbound queue or a busy physical
// writer must never stall the deadline callback behind normal traffic.
// Like the T4b kick budget it is an M3 control-write budget, not a wire
// contract.
var deadlineWriteBudget = 2 * time.Second

// terminateAuthDeadline performs the bounded best-effort DIRECT 202
// session_expired terminal write shared by BOTH hard-expiry paths —
// the synchronous on-message gate and the scheduled idle deadline
// callback (spec §7.1.9): context.Background() plus deadlineWriteBudget,
// never a caller request context.
func (s *Server) terminateAuthDeadline(sid session.ID) {
	ctx, cancel := context.WithTimeout(context.Background(), deadlineWriteBudget)
	defer cancel()
	_ = s.sendDirectError(ctx, sid, proto.ErrorCodeSessionExpired, "reauth deadline exceeded")
}

// onDeadline terminates a connection whose hard deadline passed, even
// when idle: best-effort 202 session_expired on a bounded context, then
// close (which unblocks the read loop into cleanup). Stale callbacks —
// superseded generation, changed TokenExp, vanished session, or an
// early fire — return without effect.
func (s *Server) onDeadline(ca *connAuth, sid session.ID, gen uint64, dl time.Time) {
	if !s.drain.admit(false) {
		return
	}
	defer s.drain.work.Done()
	ca.mu.Lock()
	stale := ca.done || gen != ca.gen || !dl.Equal(ca.deadline)
	ca.mu.Unlock()
	if stale {
		return
	}
	snap, ok := s.Registry.Get(sid)
	if !ok {
		return
	}
	if !snap.TokenExp.Add(ReauthGrace).Equal(dl) {
		return
	}
	if s.now().Before(dl) {
		return
	}
	s.terminateAuthDeadline(sid)
	// Close asynchronously: the close handshake waits for the peer's
	// response, which must never block this timer callback (an idle or
	// dead peer would stall it up to the library's handshake timeout).
	// The goroutine is bounded by that same timeout, not a leak, and a
	// concurrent deferred Close elsewhere is a harmless no-op.
	conn := snap.Conn
	if conn == nil {
		return
	}
	go func() {
		_ = conn.Close("reauth deadline exceeded")
	}()
}

// sendError writes one 202 error frame: MessageVersion1, the next S→C
// session sequence, the injected tick, and the numeric code plus a
// diagnostic message clients must not parse for control flow. Ordinary
// 202s are critical queued traffic (spec §7.1.3).
func (s *Server) sendError(
	ctx context.Context,
	sid session.ID,
	code uint16,
	msg string,
) error {
	return s.send(ctx, sid, proto.OpcodeError, proto.MessageVersion1, func(e *proto.Encoder) error {
		proto.ErrorMessage{Code: code, Message: msg}.Encode(e)
		return nil
	})
}

// sendDirectError writes one 202 through the DIRECT low-level writer:
// terminal control traffic (the hard authorization deadline, spec
// §7.1.9) never enters — never waits behind — the normal outbound
// queue. Best-effort; the connection closes right after.
func (s *Server) sendDirectError(
	ctx context.Context,
	sid session.ID,
	code uint16,
	msg string,
) error {
	return sendDirectSessionFrame(ctx, s.Registry, s.tick, sid, proto.OpcodeError, proto.MessageVersion1,
		func(e *proto.Encoder) error {
			proto.ErrorMessage{Code: code, Message: msg}.Encode(e)
			return nil
		})
}

// send writes one frame through the shared session-frame path: the
// ONLY way the gateway puts a normal application binary message on the
// wire.
func (s *Server) send(
	ctx context.Context,
	sid session.ID,
	opcode uint16,
	msgVersion uint16,
	encode func(*proto.Encoder) error,
) error {
	return sendSessionFrame(ctx, s.Registry, s.tick, sid, opcode, msgVersion, encode)
}

// connForSend resolves the live connection for one send target.
func connForSend(registry *session.Registry, sid session.ID) (session.Connection, error) {
	snap, ok := registry.Get(sid)
	if !ok {
		return nil, fmt.Errorf("gateway: send for vanished session %d", uint64(sid))
	}
	if snap.Conn == nil {
		return nil, fmt.Errorf("gateway: session %d has no connection", uint64(sid))
	}
	return snap.Conn, nil
}

// sendSessionFrame is the one NORMAL frame-writing path shared by
// current-session replies and queued traffic: it resolves the session's
// connection and, when that connection is queue-capable, admits the
// frame as synchronous CRITICAL traffic whose return means a physical
// write (spec §7.1.5). Non-queue connections (test doubles) keep the
// direct writer-slot path unchanged.
func sendSessionFrame(
	ctx context.Context,
	registry *session.Registry,
	tick TickFunc,
	sid session.ID,
	opcode uint16,
	msgVersion uint16,
	encode func(*proto.Encoder) error,
) error {
	conn, err := connForSend(registry, sid)
	if err != nil {
		return err
	}
	if producer, ok := conn.(OutboundProducer); ok {
		return producer.SendCritical(ctx, sid, opcode, msgVersion, encode)
	}
	return conn.WriteBinary(ctx, buildSessionFrame(registry, tick, sid, opcode, msgVersion, encode))
}

// sendDirectSessionFrame bypasses the outbound queue entirely and is
// used ONLY by terminal control traffic (spec §7.1.9): it acquires the
// connection's writer serialization, and only then allocates the S→C
// sequence and encodes the frame. Because allocation happens inside the
// writer slot, the order frames are physically written is exactly the
// order their sequence numbers are allocated — never N+1 before N.
func sendDirectSessionFrame(
	ctx context.Context,
	registry *session.Registry,
	tick TickFunc,
	sid session.ID,
	opcode uint16,
	msgVersion uint16,
	encode func(*proto.Encoder) error,
) error {
	conn, err := connForSend(registry, sid)
	if err != nil {
		return err
	}
	return conn.WriteBinary(ctx, buildSessionFrame(registry, tick, sid, opcode, msgVersion, encode))
}

// buildSessionFrame returns the BinaryFrameBuilder for one frame: it
// allocates the session's next S→C sequence and encodes the frame. It
// must only ever run inside the connection's writer slot (its caller
// holds serialization), which is what keeps sequence order and wire
// order identical.
func buildSessionFrame(
	registry *session.Registry,
	tick TickFunc,
	sid session.ID,
	opcode uint16,
	msgVersion uint16,
	encode func(*proto.Encoder) error,
) session.BinaryFrameBuilder {
	return func() ([]byte, error) {
		seq, err := registry.NextServerSeq(sid)
		if err != nil {
			return nil, err
		}
		return proto.EncodeFrame(proto.Header{
			Opcode:     opcode,
			MsgVersion: msgVersion,
			Seq:        seq,
			Tick:       tick(),
		}, encode)
	}
}
