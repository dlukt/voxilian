package sim

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sync/atomic"
	"time"

	"github.com/dlukt/voxilian/internal/world"
)

// HistoryHorizonSeconds is the position-history horizon in simulated
// seconds (spec §5.2.6). Per-entity ring capacity is therefore
// 2 * tickHz samples (40 at the default 20 Hz).
const HistoryHorizonSeconds = 2

// tickHz bounds mirror config validation (1..120); the sim receives
// TickHz as a plain value and MUST NOT import the config package.
const (
	minTickHz = 1
	maxTickHz = 120
)

// RNG is the injected randomness dependency (spec §5.2.7). The seam is
// deliberately narrow: M4-T1 needs no random gameplay behavior, and
// future tasks expand internal helpers only when bounded rolls are
// actually required. Production seeding/wiring belongs to
// executable/bootstrap work, not T1.
type RNG interface {
	Uint64() uint64
}

// EngineConfig carries the fixed-step rate. The engine uses it as a
// FIXED simulation step (dtSeconds = 1.0/tickHz); wall-clock scheduling
// decides WHEN a step runs, never how much simulated time it
// represents.
type EngineConfig struct {
	TickHz int
}

// EngineDeps carries the engine's external seams. Clock, RNG,
// Collision, and RunGate are REQUIRED and fail fast when missing;
// Movement, Anomaly, Vitals, and Death MAY be nil, which selects an
// internal no-op (output observers must never stall the sim owner).
type EngineDeps struct {
	Loop LoopObserver
	// Policy samples readiness, movement permission and the outage
	// generation together. A standalone engine is always active.
	Policy      func() (ready, movement bool, generation uint64)
	TravelSites []world.TravelSite
	// Notice is an owner-only nonblocking private system message.
	Notice func(EntityID, string)

	// AutomaticChanges uses the same bounded admission and terminal
	// receipt rule for single-character changes, including paid shots.
	AutomaticChanges func(PlayerChange) bool

	// AutomaticTransfers admits a detached server-originated item action.
	// A true result promises one terminal receipt without blocking the owner.
	AutomaticTransfers func(Transfer) bool

	Commerce     Commerce
	TradeEvents  func(TradeEvent)
	Container    func(int32) bool
	OperationIDs *OpIDGenerator
	MobKills     MobKillReserve
	Progression  Progression
	Refresh      func(PlayerView)
	WorldEvents  WorldObserver
	DeathRuntime DeathRuntime
	CombatEvents CombatObserver
	Spells       SpellResolver
	ItemSpell    ItemSpellResolver
	PotionRecipe PotionResolver
	Equipment    EquipmentResolver
	Clock        Clock
	RNG          RNG
	Collision    CollisionWorld
	RunGate      RunGate
	Movement     MovementSink
	Anomaly      MovementObserver
	// Vitals is the optional player-vitals dirty/event observer
	// (spec §9.4b.6): immutable before/after values, non-blocking,
	// no persistence ownership.
	Vitals PlayerVitalsObserver
	// Death is the optional death-presentation sink (spec
	// §9.5.1l L1): already-authoritative death-begin and
	// death-completion facts for wire presentation,
	// non-blocking, no persistence ownership.
	Death DeathPresentationSink
	Food  FoodResolver
}

// Engine is the M4-T1 deterministic sim skeleton (spec §5.2): one
// in-process simulation loop owns mutation of ALL cells, so each cell
// has exactly one writer. There are no per-cell goroutines, no
// cell/entity locks, and no worker pools.
//
// Ownership: Step and Run own mutable sim execution. AddEntity,
// RemoveEntity, and SubmitMove are owner-local synchronous
// primitives: safe only when the caller owns simulation execution
// (inside Run/Step on the owner goroutine, or in tests driving Step
// directly) and MUST NOT run concurrently with Engine.Run.
// Concurrent gateway callers use EnqueueAddEntity,
// EnqueueRemoveEntity, and EnqueueMove (spec §5.2.10), which route
// through the bounded owner mailbox instead of adding
// synchronization here.
//
// Construction via NewEngine is pure: it starts no goroutine and no
// background ticker. The owner explicitly drives simulation with Run
// (production) or Step (tests); both execute the SAME step core.
type Engine struct {
	loop             LoopObserver
	policy           func() (bool, bool, uint64)
	observed         ownerPolicy
	quiescent        bool
	hunts            []*hunt
	lastMurderer     CharacterID
	rifts            riftNetwork
	rituals          map[EntityID]*ritual
	travelSites      []world.TravelSite
	notice           func(EntityID, string)
	manaNodes        map[EntityID]ManaNode
	automaticChanges func(PlayerChange) bool

	automaticTransfers func(Transfer) bool

	commerce      Commerce
	tradeEvents   func(TradeEvent)
	trades        map[EntityID]*exchange
	tradeRevision uint64
	transfers     map[OpID]*pendingTransfer
	container     func(int32) bool
	elapsedTicks  uint64
	walkTicks     uint32
	operations    *OpIDGenerator
	mobKills      MobKillReserve
	population    *population
	progression   Progression
	deferredGains map[EntityID]PlayerChange
	refresh       func(PlayerView)
	worldEvents   WorldObserver
	ground        groundState
	walls         map[EntityID][]wallElement
	areas         areaIndex
	deathRuntime  DeathRuntime
	combatEvents  CombatObserver
	spells        SpellResolver
	itemSpell     ItemSpellResolver
	potionRecipe  PotionResolver
	equipment     EquipmentResolver
	tickHz        int
	tickDur       time.Duration
	dt            float64
	clock         Clock
	rng           RNG
	collision     CollisionWorld
	runGate       RunGate
	movement      MovementSink
	anomaly       MovementObserver
	vitalsObs     PlayerVitalsObserver
	death         DeathPresentationSink
	food          FoodResolver
	tick          atomic.Uint32
	registry      *registry
	// ingress is the bounded owner-command mailbox (spec §5.2.10):
	// exactly SimIngressCapacity slots, built once in NewEngine
	// (never nil, never rebuilt). runState tracks Run ownership;
	// it coordinates admission vs shutdown only and never guards
	// entity state.
	ingress  chan ingressCommand
	runState ingressState
}

// NewEngine validates config/deps and builds a tick-0 engine with an
// empty registry. It starts nothing.
func NewEngine(cfg EngineConfig, deps EngineDeps) (*Engine, error) {
	if cfg.TickHz < minTickHz || cfg.TickHz > maxTickHz {
		return nil, fmt.Errorf("%w: tick_hz %d out of range %d..%d",
			ErrInvalidConfig, cfg.TickHz, minTickHz, maxTickHz)
	}
	if deps.Clock == nil {
		return nil, fmt.Errorf("%w: nil clock", ErrInvalidConfig)
	}
	if deps.RNG == nil {
		return nil, fmt.Errorf("%w: nil rng", ErrInvalidConfig)
	}
	if deps.Collision == nil {
		return nil, fmt.Errorf("%w: nil collision world", ErrInvalidConfig)
	}
	if deps.RunGate == nil {
		return nil, fmt.Errorf("%w: nil run gate", ErrInvalidConfig)
	}
	if !world.ValidTravelSites(deps.TravelSites) {
		return nil, fmt.Errorf("%w: invalid travel sites", ErrInvalidConfig)
	}
	return &Engine{
		loop: deps.Loop, policy: deps.Policy, observed: ownerPolicy{mode: stepActive},
		travelSites: slices.Clone(deps.TravelSites), notice: deps.Notice,
		automaticChanges: deps.AutomaticChanges,

		automaticTransfers: deps.AutomaticTransfers,

		commerce: deps.Commerce, tradeEvents: deps.TradeEvents,
		container:    deps.Container,
		operations:   deps.OperationIDs,
		mobKills:     deps.MobKills,
		progression:  deps.Progression,
		refresh:      deps.Refresh,
		worldEvents:  deps.WorldEvents,
		ground:       newGroundState(),
		deathRuntime: deps.DeathRuntime,
		combatEvents: deps.CombatEvents,
		spells:       deps.Spells,
		itemSpell:    deps.ItemSpell,
		potionRecipe: deps.PotionRecipe,
		equipment:    deps.Equipment,
		tickHz:       cfg.TickHz,
		tickDur:      time.Second / time.Duration(cfg.TickHz),
		dt:           1.0 / float64(cfg.TickHz),
		clock:        deps.Clock,
		rng:          deps.RNG,
		collision:    deps.Collision,
		runGate:      deps.RunGate,
		movement:     deps.Movement,
		anomaly:      deps.Anomaly,
		vitalsObs:    deps.Vitals,
		death:        deps.Death,
		food:         deps.Food,
		registry:     newRegistry(HistoryHorizonSeconds * cfg.TickHz),
		ingress:      make(chan ingressCommand, SimIngressCapacity),
	}, nil
}

// CurrentTick returns the last executed tick (0 before the first
// step). It is safe for concurrent observation, e.g. later gateway
// TickFunc wiring. There is no writable tick.
func (e *Engine) CurrentTick() uint32 { return e.tick.Load() }

// gameTick is owner-only. Subtraction is in the same uint32
// serial domain as deadlines. Both counters may wrap independently.
// Absolute wall time is reserved for explicitly durable timestamps.
func (e *Engine) gameTick() uint32 { return e.tick.Load() - e.walkTicks }

func (e *Engine) advanceTick(walking bool) (frame, game uint32) {
	if walking {
		e.walkTicks++
	} else {
		e.elapsedTicks++
	}
	frame = e.tick.Add(1)
	return frame, frame - e.walkTicks
}

// TickHz returns the configured fixed-step rate.
func (e *Engine) TickHz() int { return e.tickHz }

// TickDuration returns the wall-clock ticker period for the configured
// rate (50 ms at 20 Hz). It schedules WHEN steps run; it never scales
// simulation state.
func (e *Engine) TickDuration() time.Duration { return e.tickDur }

// DTSeconds returns the fixed simulated seconds per step
// (1.0/tickHz; 0.05 at 20 Hz). Future movement/combat rates scale by
// this dt; actual elapsed wall time is never used.
func (e *Engine) DTSeconds() float64 { return e.dt }

// HistoryCapacity returns the per-entity ring capacity
// (2 * tickHz samples).
func (e *Engine) HistoryCapacity() int { return e.registry.historyCapacity }

// RandUint64 draws one value through the engine's injected RNG. T1
// gameplay uses no randomness; this seam exists so tests prove the
// dependency is genuinely wired (same seed -> same trace).
func (e *Engine) RandUint64() uint64 { return e.rng.Uint64() }

// Step samples the current admission policy once. During a hold it
// advances neither clock. During movement grace it only runs the
// walking and presentation phases (§10.2). Otherwise it executes
// exactly one fixed simulation step (spec
// §5.2.8/§5.3.7/§5.4.3 + §9.4b.17 v0.3.31 phase order):
//
//  1. allocate/increment tick (0 -> 1 for the first step; u32 wrap is normal)
//  2. capture the tick-start resident ownership worklist in canonical
//     CellCoord/EntityID order with expected generations
//  3. per work item (at most once per entity per tick): verify still
//     resident under the expected epoch, else skip
//  4. consume newest pending movement input into active yaw/control/anchor
//  5. integrate horizontal movement (walk/run via RunGate)
//  6. resolve collision substeps across the path, then hand off on a
//     cross-cell final position (or hold on generation exhaustion)
//  7. sample final volume flags
//  8. emit MovementUpdate through the sink when applicable
//  9. process the T4b2 player vitals runtime for THIS SAME entity:
//     health due, then mana due, then rest due (fixed slot order)
//
// 10. append each processed entity's post-step position-history sample
//
// Movement output therefore happens before any vitals event of the
// same Step (the frozen movement-before-vitals ordering, §9.4b.17),
// and an accepted pending player input marks actedSinceEntry when it
// is consumed in step 4 — before the same Step's due processing.
//
// A migrated-in entity is absent from the tick-start worklist, so it
// can never be processed twice in one tick; it becomes eligible on
// the NEXT tick. Because handoff (not removal) is the only
// membership change, iteration needs no copy-on-write. Future
// systems insert their phase BEFORE history sampling; gameplay MUST
// NOT run after the same tick's historical sample.
func (e *Engine) Step() {
	switch e.syncPolicy() {
	case stepHeld:
		return
	case stepWalking:
		e.walk()
		return
	}
	frame, tick := e.advanceTick(false)
	e.expireGround()
	e.expireRifts()
	e.stepAreas(tick)
	e.stepSpawns(tick)
	for _, item := range e.registry.residentWorklist() {
		ent := e.registry.verifyResident(item)
		if ent == nil {
			continue
		}
		if ent.mob != nil {
			if e.summonExpired(ent) {
				_ = e.RemoveEntity(ent.id)
				continue
			}
			e.stepMob(ent, tick)
			ent.history.Append(PositionSample{Tick: frame, Position: ent.position})
			continue
		}
		if ent.penaltyAttempt != nil && ent.penaltyAttempt.exit {
			e.retryLeaveHold(ent)
		}
		if len(e.deferredGains) != 0 && ent.penaltyAttempt == nil {
			e.retryGain(ent)
		}
		if ent.changeError() != nil || ent.isPlayer && ent.lifeState == PlayerLifeDeathPenaltyPersisting {
			// A penalty-quiesced player performs NO gameplay
			// progression (spec §9.5.1k, M5-T5c3d3a): no
			// movement translation (hence no handoff), no
			// health/mana/rest timer mutation. Deadline
			// slots, runtime inputs, movement input state,
			// and the stomach anchor are preserved, not
			// disarmed or re-anchored. History sampling
			// below still continues at the unchanged
			// position.
			ent.history.Append(PositionSample{Tick: frame, Position: ent.position})
			continue
		}
		if ent.isPlayer && ent.lifeState == PlayerLifeAlive && e.expireEquipment(ent) {
			ent.history.Append(PositionSample{Tick: frame, Position: ent.position})
			continue
		}
		if ent.isPlayer && ent.lifeState == PlayerLifeAlive && ent.durable != nil && (ent.haunt.pending != 0 || ent.durable.Flags&deathPenaltyFlagHaunted != 0) {
			e.stepHaunt(ent)
		}
		if ent.linkReward.spell != 0 {
			e.applyLinkGains(ent)
		}
		if len(ent.conditions) > 0 && ent.lifeState == PlayerLifeAlive {
			e.expireConditions(ent, tick)
		}
		prev := ent.position
		if update, emit := e.stepEntity(ent, tick); emit && (update.Remapped || !e.crossRift(ent, prev)) && e.movement != nil {
			e.movement.OnMovement(update)
		}
		if ent.isPlayer && ent.pendingDeath != nil && ent.lifeState == PlayerLifeAlive {
			e.stepLeaveHold(ent)
		}
		if ent.isPlayer && ent.lifeState == PlayerLifeAlive {
			e.stepWeather(ent)
		}
		if ent.isPlayer && ent.lifeState != PlayerLifeDeathPersisting && ent.lifeState != PlayerLifeDeathPenaltyPersisting {
			// A DeathPersisting player has no armed deadlines
			// (begin canceled them) and MUST remain quiescent:
			// skip the vitals runtime while history sampling
			// below still continues at the unchanged position
			// (spec §9.5.1f). AwaitingRespawn players keep the
			// normal internal health/mana runtime.
			if ent.lifeState == PlayerLifeAlive && (ent.listener.area != nil || len(e.areas.cells[ent.cell]) > 0) {
				e.updateListener(ent)
			}
			e.stepPlayerVitalsRuntime(ent, tick)
			e.stepSpellEffects(ent, tick)
			e.stepRescue(ent)
			if ent.trance != nil {
				e.stepTrance(ent, tick)
			}
			e.stepAdvancement(ent, tick)
			e.updatePerception(ent)
		}
		ent.history.Append(PositionSample{Tick: frame, Position: ent.position})
	}
	if len(e.walls) > 0 {
		e.stepWalls(tick)
	}
	e.stepTrades()
	if len(e.hunts) > 0 {
		e.stepHunts()
	}
	e.finishMovement(frame)
}

func (e *Engine) finishMovement(frame uint32) {
	if sink, ok := e.movement.(MovementTickSink); ok {
		sink.OnMovementTick(frame)
	}
}

// stepEntity runs one entity's movement phase and reports its
// MovementUpdate plus whether the sink should receive it. Position
// history is appended by the Step caller AFTER this returns, so the
// sample always sees the final authoritative position of the tick.
func (e *Engine) stepEntity(ent *entity, tick uint32) (MovementUpdate, bool) {
	walking := e.observed.mode == stepWalking
	if walking && e.graceMoveError(ent, tick) != nil {
		e.clearMotion(ent, ent.position)
		return MovementUpdate{}, false
	}
	if !walking && ent.hold != nil && !ent.heldAt(tick) {
		ent.hold = nil
	}
	processedNew := false
	if ent.hasPending {
		// Consume the newest pending control: yaw updates even for a
		// zero/stopped control, and the anchor advances to the
		// processed sequence.
		ent.activeHeldDirs = ent.pending.HeldDirs & MoveDirKnownMask
		ent.activeRun = !walking && ent.pending.RunFlag != 0
		ent.yaw = ent.pending.Yaw
		ent.lastProcessedSeq = ent.pending.InputSeq
		ent.hasProcessed = true
		ent.hasPending = false
		processedNew = true
		// An ACCEPTED processed player input is the first-action
		// trigger (spec §9.4b.16): marked here, at consumption and
		// BEFORE held-direction translation is resolved, so a
		// zero-translation/turn-like accepted input still counts as
		// the first action and the same Step's due processing sees
		// actedSinceEntry == true. Generic entities carry no such
		// flag; merely submitted-but-unprocessed inputs never mark.
		if ent.isPlayer {
			ent.actedSinceEntry = true
		}
	}

	dx, dz, active := heldDirectionVector(ent.activeHeldDirs, ent.yaw)
	if !walking && (active || processedNew) && (ent.trance != nil || len(ent.conditions) > 0 || e.channel(ent.id) != nil) {
		e.disruptAction(ent)
	}
	if !active {
		// Stationary: no translation, no gate/collision queries.
		// An idle entity (nothing newly processed) emits nothing and
		// performs no world queries at all. A newly processed
		// zero-direction control finalizes normally so its update
		// carries freshly sampled volume flags.
		if !processedNew {
			ent.speed = 0
			return MovementUpdate{
				Tick:                  tick + e.walkTicks,
				EntityID:              ent.id,
				Position:              ent.position,
				Yaw:                   ent.yaw,
				Speed:                 0,
				LastProcessedInputSeq: ent.lastProcessedSeq,
				VolumeFlags:           ent.volumeFlags,
			}, false
		}
		return e.finalize(ent, tick, 0, false, false), true
	}

	// Select walk/run. The run gate is consulted only for genuinely
	// moving controls, never for stationary ones. Players resolve
	// through their authoritative Vigor (>= VigorRunThreshold,
	// spec §9.4b.7/§9.4b.18); generic entities delegate to the
	// injected M4 RunGate unchanged.
	speedMPS := WalkSpeedMetersPerSecond
	wireSpeed := uint8(WalkSpeedWire)
	if ent.activeRun && e.entityCanRun(ent) {
		speedMPS = RunSpeedMetersPerSecond
		wireSpeed = uint8(RunSpeedWire)
	}
	distance := speedMPS * e.dt
	intended := world.Vec3{
		X: ent.position.X + dx*distance,
		Y: ent.position.Y,
		Z: ent.position.Z + dz*distance,
	}

	// Defensive tripwire: the computed candidate must remain finite
	// and within selectedSpeed*dt + epsilon (spec §5.3.8). A client
	// cannot submit positions (102 is intent-only), so a violation
	// means an internal invariant broke, never normal play.
	if ok, observed := checkDisplacement(ent.position, intended, distance); !ok {
		kind := AnomalyExcessDisplacement
		if math.IsNaN(observed) || math.IsInf(observed, 0) ||
			math.IsNaN(intended.X) || math.IsNaN(intended.Z) ||
			math.IsInf(intended.X, 0) || math.IsInf(intended.Z, 0) {
			kind = AnomalyNonFiniteCandidate
		}
		e.observe(MovementAnomaly{
			EntityID:            ent.id,
			Tick:                tick + e.walkTicks,
			Kind:                kind,
			ExpectedMaxDistance: distance,
			ObservedDistance:    observed,
		})
		return e.finalize(ent, tick, 0, false, false), true
	}

	// Deterministic collision substeps across the full displacement.
	// Candidates may cross a cell boundary: collision data is world
	// query data, and routing happens on the ACTUAL final
	// authoritative position (spec §5.4.4). This supersedes the
	// temporary T2 handoff-before-collision staging.
	final := ent.position
	blocked := false
	substeps := int(math.Ceil(distance / MaxCollisionStepMeters))
	if substeps < 1 {
		substeps = 1
	}
	stepX := (intended.X - ent.position.X) / float64(substeps)
	stepZ := (intended.Z - ent.position.Z) / float64(substeps)
	for i := 0; i < substeps; i++ {
		candidate := world.Vec3{
			X: final.X + stepX,
			Y: ent.position.Y,
			Z: final.Z + stepZ,
		}
		if e.collision.SolidAt(candidate) || walking && e.entersTransport(final, candidate) {
			blocked = true
			break
		}
		if !walking {
			if landing, ok := e.enteredGate(ent, final, candidate); ok {
				return e.crossGate(ent, landing, wireSpeed, tick), true
			}
		}
		final = candidate
	}
	dest, err := world.CellForPosition(final)
	if err != nil {
		e.observe(MovementAnomaly{
			EntityID:            ent.id,
			Tick:                tick + e.walkTicks,
			Kind:                AnomalyInvalidCandidate,
			ExpectedMaxDistance: distance,
			ObservedDistance:    distance,
		})
		return e.finalize(ent, tick, 0, false, false), true
	}
	if dest == ent.cell {
		moved := ent.position != final
		ent.position = final
		if moved && !walking {
			e.chargeMovement(ent, wireSpeed, tick)
		}
		if blocked {
			// Partial progress is retained, but the entity ends the step
			// stopped against the obstruction.
			return e.finalize(ent, tick, 0, true, false), true
		}
		return e.finalize(ent, tick, wireSpeed, false, false), true
	}
	// Cross-cell final: real ownership handoff (spec §5.4.4/§5.4.5).
	// All source gameplay calculation is complete; begin quiesces the
	// source (capturing the exact pre-transfer position for lossless
	// rollback) and commit installs the destination in the same Step.
	from := OwnerRef{Cell: ent.cell, Generation: ent.generation}
	tok, err := e.registry.beginHandoff(ent.id, from, dest, final)
	if err != nil {
		// Generation exhaustion (or unexpected mismatch): hold the
		// source position with zero transfer. Yaw/anchor were
		// already consumed above and still advance.
		return e.finalize(ent, tick, 0, false, true), true
	}
	speed := wireSpeed
	if blocked {
		speed = 0
	}
	if _, err := e.registry.commitHandoff(tok); err != nil {
		// Practically unreachable locally (the token was just
		// issued): roll back rather than strand the entity
		// mid-migration, then hold as above. Abort itself is the
		// complete rollback primitive — source ownership, exact
		// source position, and queued controls are restored with
		// no caller-side position repair.
		e.registry.abortHandoff(ent.id)
		return e.finalize(ent, tick, 0, false, true), true
	}
	if !walking {
		e.chargeMovement(ent, wireSpeed, tick)
	}
	return e.finalize(ent, tick, speed, blocked, false), true
}

// finalize is the single movement finalization path (spec §5.3.6):
// every movement-emitting outcome passes through here. It sets the
// final speed, samples VolumeFlagsAt at the final authoritative
// position (even when translation was held, staged, or defensively
// corrected), updates entity volume flags, and builds the
// MovementUpdate. A never-controlled idle entity never reaches this
// path, so it performs no world queries merely for volume flags.
func (e *Engine) finalize(ent *entity, tick uint32, speed uint8, blocked, handoff bool) MovementUpdate {
	ent.speed = speed
	ent.volumeFlags = e.collision.VolumeFlagsAt(ent.position)
	if a := e.channel(ent.id); a != nil && (ent.volumeFlags&world.NoMagic != 0 || distanceSquared(a.center, ent.position) > float64(a.radius*a.radius)) {
		e.endArea(a)
	}
	return e.update(ent, tick, speed, blocked, handoff)
}

// update builds the MovementUpdate for the entity's current
// authoritative state.
func (e *Engine) update(ent *entity, tick uint32, speed uint8, blocked, handoff bool) MovementUpdate {
	return MovementUpdate{
		Tick:                  tick + e.walkTicks,
		EntityID:              ent.id,
		Position:              ent.position,
		Yaw:                   ent.yaw,
		Speed:                 speed,
		LastProcessedInputSeq: ent.lastProcessedSeq,
		Blocked:               blocked,
		HandoffRequired:       handoff,
		VolumeFlags:           ent.volumeFlags,
	}
}

// observe reports an anomaly unless no observer is configured.
func (e *Engine) observe(a MovementAnomaly) {
	if e.anomaly != nil {
		e.anomaly.MovementAnomaly(a)
	}
}

// SubmitMove queues/replaces authoritative movement CONTROL state for
// an entity (spec §5.3.4/§5.4.7). When RESIDENT it does NOT
// immediately integrate position; positions change only on Step.
// While MIGRATING, valid newer intents route into the entity's
// bounded migration queue without touching active control, the
// processed anchor, or the quiesced source. Validation (entity
// existence, yaw validity, sample-tick sanity, serial InputSeq
// classification) is deterministic, and a rejected intent mutates
// nothing: no pending input, active control, accepted/processed
// sequence, position, yaw, queue content, or routing frontier change.
// In particular a rejected future-tick intent does NOT consume its
// InputSeq.
//
// Owner-local: call only from the sim owner goroutine (Run/Step) or
// in Step-driven tests. Concurrent gateway callers use EnqueueMove.
func (e *Engine) SubmitMove(id EntityID, intent MoveIntent) (MoveDisposition, error) {
	e.syncPolicy()
	return e.submitMove(id, intent)
}

// Mailbox execution already sampled the policy for this command.
func (e *Engine) submitMove(id EntityID, intent MoveIntent) (MoveDisposition, error) {
	mode := e.observed.mode
	if mode == stepHeld {
		return MoveAccepted, ErrPersistenceUnavailable
	}
	if rec, ok := e.registry.migrations[id]; ok {
		if mode == stepWalking {
			return MoveAccepted, ErrPersistenceUnavailable
		}
		// A locked migrating player rejects before any queue
		// mutation or frontier advance (spec §9.5.1f).
		if rec.entity.isPlayer && rec.entity.lifeState != PlayerLifeAlive {
			return MoveAccepted, fmt.Errorf("%w: id %d migrating life %d", ErrPlayerNotAlive, uint64(id), uint8(rec.entity.lifeState))
		}
		if rec.entity.mob != nil {
			return MoveAccepted, ErrActionDenied
		}
		return e.submitMigrating(rec, rec.entity.movementControl(intent, e.gameTick()))
	}
	ent, err := e.registry.lookup(id)
	if err != nil {
		return MoveAccepted, err
	}
	if mode == stepWalking {
		if err := e.graceMoveError(ent, e.gameTick()); err != nil {
			return MoveAccepted, err
		}
	}
	if ent.mob != nil {
		return MoveAccepted, ErrActionDenied
	}
	// A locked resident player rejects before consuming the new
	// movement InputSeq or mutating any gameplay state: sequence
	// anchors are neither cleared nor advanced (spec §9.5.1f).
	// Generic entities are unaffected.
	if err := ent.changeError(); err != nil {
		return MoveAccepted, err
	}
	if ent.isPlayer && ent.lifeState != PlayerLifeAlive {
		return MoveAccepted, fmt.Errorf("%w: id %d life %d", ErrPlayerNotAlive, uint64(id), uint8(ent.lifeState))
	}
	if intent.Yaw > MaxYaw {
		return MoveAccepted, fmt.Errorf("%w: yaw %d", ErrInvalidMoveYaw, intent.Yaw)
	}
	if err := classifySampleTick(intent.SampleTick, e.tick.Load(), e.tickHz); err != nil {
		return MoveAccepted, err
	}
	d, err := classifyMoveIntent(ent.hasAccepted, ent.lastAcceptedSeq, intent.InputSeq)
	if err != nil || d != MoveAccepted {
		// Duplicate/stale are no-ops (a client cannot rewrite
		// control under a seen sequence); ambiguity errors out.
		return d, err
	}
	ent.hasAccepted = true
	ent.lastAcceptedSeq = intent.InputSeq
	ent.pending = ent.movementControl(intent, e.gameTick())
	ent.hasPending = true
	return MoveAccepted, nil
}

// submitMigrating routes one intent into a quiesced migration's
// bounded FIFO (spec §5.4.7). Stateless validation runs before queue
// capacity is touched; sequencing uses the route's private frontier
// (seeded from the entity's accepted state at begin); only newer
// accepted intents append, advancing the frontier — never entity
// control state. A full queue rejects with ErrMigrationQueueFull and
// zero mutation, leaving the InputSeq retryable.
func (e *Engine) submitMigrating(rec *migrationRecord, intent MoveIntent) (MoveDisposition, error) {
	if intent.Yaw > MaxYaw {
		return MoveAccepted, fmt.Errorf("%w: yaw %d", ErrInvalidMoveYaw, intent.Yaw)
	}
	if err := classifySampleTick(intent.SampleTick, e.tick.Load(), e.tickHz); err != nil {
		return MoveAccepted, err
	}
	d, err := classifyMoveIntent(rec.hasFrontier, rec.frontier, intent.InputSeq)
	if err != nil || d != MoveAccepted {
		return d, err
	}
	if len(rec.queued) >= MigrationMoveQueueCapacity {
		return MoveAccepted, fmt.Errorf("%w: id %d len %d",
			ErrMigrationQueueFull, uint64(rec.id), len(rec.queued))
	}
	rec.queued = append(rec.queued, intent)
	rec.hasFrontier = true
	rec.frontier = intent.InputSeq
	return MoveAccepted, nil
}

// Run drives the fixed-step loop off the injected clock: one active
// ticker pulse executes exactly one Step (spec §5.2.3/§5.2.1). Pulse
// timestamps are ignored and MUST NOT affect simulation dt; no burst
// catch-up ticks are ever executed from elapsed wall time, so an
// overloaded process falls behind wall time instead of spiraling.
//
// Run makes the calling goroutine the single sim owner (spec
// §5.2.10): a second concurrent Run reports ErrEngineAlreadyRunning.
// While owned, the loop also executes admitted ingress commands one
// at a time on this same goroutine, but a ready tick always wins
// before another queued command (no command backlog starves ticks).
// On exit Run marks the engine non-running and fails every
// queued-but-not-executed command with ErrEngineStopped; a later
// sequential Run may become owner of the emptied mailbox.
//
// Run creates exactly one ticker, stops it on exit, and returns when
// ctx is cancelled (returning nil). Cancellation executes no extra
// final tick and performs no persistence/shutdown work.
func (e *Engine) Run(ctx context.Context) error {
	return e.RunReady(ctx, nil)
}

// RunReady closes ready once the owner has claimed the mailbox and
// installed its ticker. Each invocation needs a fresh channel.
func (e *Engine) RunReady(ctx context.Context, ready chan<- struct{}) error {
	if err := e.runState.claimRun(); err != nil {
		return err
	}
	defer e.releaseRun()
	ticker := e.clock.NewTicker(e.tickDur)
	defer ticker.Stop()
	e.quiescent = false
	if ready != nil {
		close(ready)
	}
	for {
		if e.runIngressStep(ctx, ticker) {
			return nil
		}
	}
}

// AddEntity inserts a skeleton entity (see registry.AddEntity) and
// samples VolumeFlagsAt at the initial position (spec §5.3.6). History
// remains initially empty.
//
// Owner-local: call only from the sim owner goroutine (Run/Step) or
// in Step-driven tests. Concurrent gateway callers use
// EnqueueAddEntity.
func (e *Engine) AddEntity(pos world.Vec3) (EntitySnapshot, error) {
	snap, err := e.registry.AddEntity(pos)
	if err != nil {
		return EntitySnapshot{}, err
	}
	ent, err := e.registry.lookup(snap.ID)
	if err != nil {
		return EntitySnapshot{}, fmt.Errorf("sim: entity %d vanished after add: %w", uint64(snap.ID), err)
	}
	ent.volumeFlags = e.collision.VolumeFlagsAt(pos)
	return ent.snapshot(), nil
}

// RemoveEntity deletes an entity, discards its history, and frees its
// CharacterID identity binding when the entity is a player
// (spec §9.5.1d) so the same CharacterID may be added/attached again
// under a fresh EntityID.
//
// Owner-local: call only from the sim owner goroutine (Run/Step) or
// in Step-driven tests. Concurrent gateway callers use
// EnqueueRemoveEntity.
func (e *Engine) RemoveEntity(id EntityID) error {
	ent, _ := e.registry.lookup(id)
	if rec := e.registry.migrations[id]; rec != nil {
		ent = rec.entity
	}
	if ent != nil {
		if ent.change != nil || ent.mob != nil && ent.mob.defeat != nil {
			return ErrPlayerBusy
		}
		e.breakTrance(ent)
	}
	err := e.registry.RemoveEntity(id)
	if err == nil {
		if n, ok := e.manaNodes[id]; ok {
			delete(e.manaNodes, id)
			e.nodeEvent(id, n, true)
		}
		e.cancelTrade(id)
		if ent != nil {
			e.dismissSummons(ent)
		}
		e.endWalls(id)
		e.endAreas(id)
		if ent != nil && ent.mob != nil {
			e.retireMob(ent)
		}
	}
	return err
}

// SetPosition updates an entity's position within its cell, or returns
// ErrCellHandoffRequired with zero mutation across cells. A locked
// (DeathPersisting/AwaitingRespawn) player rejects with
// ErrPlayerNotAlive before any mutation (spec §9.5.1f); generic
// entities and Alive players keep the existing behavior.
func (e *Engine) SetPosition(id EntityID, pos world.Vec3) error {
	if _, ok := e.manaNodes[id]; ok {
		return ErrActionDenied
	}
	if _, migrating := e.registry.migrations[id]; !migrating {
		if ent, err := e.registry.lookup(id); err == nil {
			if ent.mob != nil && ent.mob.defeat != nil {
				return ErrPlayerBusy
			}
			if err := ent.changeError(); err != nil {
				return err
			}
			if ent.isPlayer && ent.lifeState != PlayerLifeAlive {
				return fmt.Errorf("%w: id %d life %d", ErrPlayerNotAlive, uint64(id), uint8(ent.lifeState))
			}
		}
	}
	err := e.registry.SetPosition(id, pos)
	if err == nil {
		e.validateTrade(id)
	}
	return err
}

// Entity returns an immutable snapshot copy.
func (e *Engine) Entity(id EntityID) (EntitySnapshot, error) {
	return e.registry.Entity(id)
}

// EntitiesInCell lists one cell's entities in EntityID ascending order.
func (e *Engine) EntitiesInCell(coord world.CellCoord) []EntitySnapshot {
	return e.registry.EntitiesInCell(coord)
}

// CellCoords lists active cells in canonical X/Z order.
func (e *Engine) CellCoords() []world.CellCoord {
	return e.registry.CellCoords()
}

// History returns an entity's retained samples, oldest -> newest.
func (e *Engine) History(id EntityID) ([]PositionSample, error) {
	return e.registry.History(id)
}

// EntityCount reports the number of live entities.
func (e *Engine) EntityCount() int { return e.registry.EntityCount() }

// CellCount reports the number of active cells.
func (e *Engine) CellCount() int { return e.registry.CellCount() }
