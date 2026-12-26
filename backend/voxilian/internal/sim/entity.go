package sim

import (
	"github.com/dlukt/voxilian/internal/world"
)

// EntityID is the opaque internal sim entity identity (spec §5.2.5).
//
//   - 0 is invalid/reserved and never issued.
//   - The first allocated ID is 1; allocation is monotonic and never
//     reused during one engine lifetime (natural uint64 space).
//
// This ID is NOT a PostgreSQL durable ID, NOT a session-local
// NetEntityID, and NOT sent on the wire. Later systems may associate
// durable character/item identity and per-session NetEntityIDs with it
// without overloading those domains.
type EntityID uint64

// InvalidEntityID is the reserved zero value; it never names an entity.
const InvalidEntityID EntityID = 0

// CharacterID is the durable player-character identity bound to a
// live player entity (spec §9.5.1d, M5-T5c3a).
//
//   - InvalidCharacterID (0) marks generic/non-player entities and is
//     never bound to a player.
//   - Every player entity carries a CharacterID > 0.
//
// This is NOT EntityID, NOT session.ID, NOT accountID, and NOT a
// session-local NetEntityID: none of those domains is overloaded.
type CharacterID int64

// InvalidCharacterID is the reserved zero value: generic entities
// carry it, and player creation/attach rejects it.
const InvalidCharacterID CharacterID = 0

// EntitySnapshot is the immutable inspection copy of a live entity
// (spec §5.2.5/§5.3.7). Returning a snapshot MUST NOT allow mutation
// of live sim state: it carries values only, no pointers into the
// registry. Movement-owned authoritative state (yaw, speed, volume
// flags, reconciliation anchor) is exposed for later M4-T5/baseline
// inspection; pending-control internals stay private. IsPlayer is the
// M5-T4b1 classification flag (spec §9.4b.2): false for every generic
// M4 entity. The vitals VALUE itself is inspected separately
// (PlayerVitalsOf) so a valid player with zero-valued vitals fields is
// never confused with a non-player. CharacterID is the durable
// player-character identity (spec §9.5.1d): InvalidCharacterID for
// every generic entity, the bound durable ID for every player.
type EntitySnapshot struct {
	ID                    EntityID
	CharacterID           CharacterID
	Position              world.Vec3
	Cell                  world.CellCoord
	Yaw                   uint16
	Speed                 uint8
	VolumeFlags           world.VolumeFlags
	LastProcessedInputSeq uint32
	// OwnershipGeneration is the current {cell,generation} epoch's
	// generation (spec §5.4.1): 1 at creation, +1 per handoff.
	OwnershipGeneration uint64
	// IsPlayer reports the player-entity classification (spec §9.4b.2).
	IsPlayer bool
}

// entity is the M4-T1 base entity (identity, authoritative position,
// current cell, position history) extended with ONLY movement-owned
// state (spec §5.3.7), player-owned vitals state (spec §9.4b.2), and
// the durable player CharacterID (spec §9.5.1d).
// No combat, inventory, velocity, or other gameplay fields before their
// owning tasks. Only the single sim writer mutates it: no per-entity
// lock.
type entity struct {
	equipmentTimer equipmentTimer
	weather        weatherState
	flashUntil     uint64
	perception     Perception
	recheckLight   bool
	appearance     Appearance
	followers      []EntityID
	acceptsGifts   bool
	mob            *liveMob
	forget         *forgetState
	potionWarning  int64
	trainer        *trainerRoster
	aggressorUntil uint64
	rescueDue      uint64
	killTarget     EntityID
	killCredits    []KillCredit
	contributors   []creditRecipient
	linkAtDeath    deathLink
	linkReward     linkGains
	haunt          haunting
	hauntOnDeath   hauntRecipient
	murderedBy     CharacterID
	seance         falseReading

	listener   songListener
	conditions map[string]*timedSpell
	hold       *timedSpell
	touch      *timedSpell
	illusions  []timedSpell
	hasCast    bool
	lastCast   uint32
	trance     *pendingCast
	hasSwung   bool
	lastSwing  uint32
	id         EntityID
	position   world.Vec3
	cell       world.CellCoord
	history    *positionHistory

	// generation is the ownership epoch generation (spec §5.4.1):
	// reserved 0 is never stored on a live entity.
	generation uint64

	yaw           uint16
	speed         uint8
	volumeFlags   world.VolumeFlags
	naturalCombat CombatAttributes
	combat        CombatAttributes

	moveCost       movementCost
	activeHeldDirs uint8
	activeRun      bool

	hasAccepted     bool
	lastAcceptedSeq uint32
	pending         MoveIntent
	hasPending      bool

	hasProcessed     bool
	lastProcessedSeq uint32

	// isPlayer marks a player entity carrying authoritative vitals
	// (spec §9.4b.2); vitals is meaningful only when isPlayer holds.
	// The value copy rules of §9.4b.3 apply: attach stores a copy and
	// inspection returns copies, so no caller can alias live state.
	// characterID is the durable player identity (spec §9.5.1d):
	// InvalidCharacterID while generic, the bound durable ID while
	// a player. It rides this SAME entity object through cell
	// handoff — never removed, recreated, or rebound.
	isPlayer         bool
	characterID      CharacterID
	name, spokenName string
	vitals           PlayerVitals

	// durable is the complete store-independent durable shadow
	// (spec §9.5.1g, M5-T5c3c2): the mutable gameplay content not
	// already authoritatively owned by the live entity (karma,
	// advancement, flags, complete spells/skills, complete
	// inventory). Nil for legacy minimal players predating c3c2
	// and for every generic entity. A non-nil shadow is always a
	// deep-frozen private copy: installation freezes the caller's
	// value and inspection/capture return independent copies, so
	// no caller can alias live state. It rides this SAME entity
	// object through cell handoff and is discarded with the
	// entity on removal. Never persisted, never sent on the wire,
	// never a Store type.
	durable  *PlayerDurableState
	contents []ContainedItem

	// Owner-only transaction hold and uncertain-commit fence (§9.6.1).
	changeEpoch      uint64
	change           *heldChange
	recoveryRequired bool

	// Player life state + death attempt epoch (spec §9.5.1f,
	// M5-T5c3c1): the owner-local immediate-death lifecycle gate.
	// lifeState is PlayerLifeAlive for every successfully
	// created/attached player; generic entities carry the zero
	// value, which is meaningless for them (PlayerLifeStateOf
	// reports them as non-players). deathEpoch counts
	// successfully begun real-death persistence attempts for this
	// entity (0 until the first begin); it rides this SAME entity
	// object and disappears with it on removal — EntityIDs are
	// never reused, so epochs never leak across entities. Neither
	// field is persisted or sent on the wire.
	lifeState  PlayerLifeState
	deathEpoch uint64

	// Portal attempt epoch + in-flight state (spec
	// §9.5.1k, M5-T5c3d2a): the owner-local ephemeral
	// Portal-of-Life lifecycle, independent of the
	// immediate-death deathEpoch (a reconnect/hydrated
	// player may already carry pendingDeath while its
	// fresh live entity has deathEpoch == 0).
	// portalEpoch counts successfully begun Portal
	// attempts for this entity (0 until the first
	// begin); portalInFlight reports one outstanding
	// attempt; portalAttempt is the private immutable
	// correlation meaningful only while in flight. All
	// three ride this SAME entity object through cell
	// handoff (the migration record owns the same
	// object), are discarded with the entity on
	// removal, and restart at zero on a fresh entity
	// (fresh re-add starts epoch 0 with no attempt).
	// Neither field is persisted or sent on the wire.
	portalEpoch    uint64
	portalInFlight bool
	portalAttempt  portalAttemptState

	// Penalty attempt epoch + private attempt (spec
	// §9.5.1k, M5-T5c3d3a): the owner-local ephemeral
	// Underworld-exit penalty lifecycle, independent of
	// the immediate-death deathEpoch and the Portal
	// portalEpoch. penaltyEpoch counts successfully
	// begun penalty attempts for this entity (0 until
	// the first begin); penaltyAttempt is the private
	// frozen capture plus its persistence-active flag,
	// non-nil only while lifeState is
	// PlayerLifeDeathPenaltyPersisting. Both ride this
	// SAME entity object through cell handoff (the
	// migration record owns the same object), are
	// discarded with the entity on removal, and restart
	// at zero/nil on a fresh entity (fresh re-add
	// starts epoch 0 with no attempt). Neither field is
	// persisted or sent on the wire.
	penaltyEpoch   uint64
	penaltyAttempt *penaltyAttemptState
	// Earliest simulation tick for a capacity or frozen exit retry.
	leaveRetryAt uint64

	// pendingDeath is the authoritative owner-local
	// pending-death runtime state (spec §9.5.1k,
	// M5-T5c3d1): character-aggregate child runtime
	// metadata installed only by the immediate-death
	// completion (Underworld-bound deaths) or by the
	// authoritative recovery/hydration seam. Nil means
	// no pending death outstanding — the only absence
	// encoding (no Active boolean). Nil for every
	// generic entity and for every new player unless
	// hydration installs one. A non-nil value is always
	// a private deep-frozen copy: installation freezes
	// the caller's value (including the optional
	// CorpseID pointer) and inspection returns
	// independent copies. It rides this SAME entity
	// object through cell handoff, is discarded with
	// the entity on removal, and restarts at nil on a
	// fresh entity. Never persisted, never sent on the
	// wire, never a Store type, and NOT part of
	// PlayerDurableState.
	pendingDeath *PendingDeathRuntime

	// lastDeathSeconds is the ephemeral whole-second timestamp of
	// the last non-blocked death orchestration for this player
	// entity (spec §9.5.1j, M5-T5c3c3c2): the Voxilian image of
	// the pinned source `piLastDeathTime`. Zero-initialized,
	// matching the source property initialization. Ephemeral
	// only: not PlayerDurableState, not Store, never persisted,
	// never sent on the wire. It rides this SAME entity object
	// through cell handoff (the migration record owns the same
	// object), is discarded with the entity on removal, and
	// restarts at 0 on a fresh entity. Only the zero-HP
	// orchestration mutates it: blocked attempts leave it
	// unchanged, Avoided/Cheap/Normal stamp it to the resolved
	// NowSeconds.
	lastDeathSeconds int64

	// Player-owned ephemeral vitals runtime metadata (spec §9.4b.10,
	// v0.3.31): installed atomically with the vitals at attach/add
	// (§9.4b.3a), never persisted (§9.4b.9), and riding this SAME
	// entity object through cell handoff (§9.4b.8). runtimeInputs is
	// the authoritative current resolved regen-input snapshot
	// (§9.4b.14a). Each deadline slot is an explicit armed bit plus a
	// u32 due tick: due 0 is a VALID wrapped deadline, so absence is
	// NEVER encoded as due == 0. restArmed IS the resting state — no
	// redundant independent resting boolean exists. No time.Time, no
	// timer handle, no goroutine.
	runtimeInputs     PlayerVitalsRuntimeInputs
	healthArmed       bool
	healthDue         uint32
	manaArmed         bool
	manaDue           uint32
	restArmed         bool
	restDue           uint32
	actedSinceEntry   bool
	stomachAnchorTick uint32
	windTicks         int // elapsed fraction of this Second Wind second

	// recentOps is the bounded cross-cell dedupe cache
	// (spec §5.5.15): the most recent RecentOpIDCapacity
	// SUCCESSFULLY APPLIED OpIDs for this entity. Nil until the
	// first successful cross-cell apply (lazy: entities that
	// never receive cross-cell operations allocate nothing).
	// The cache travels with this same entity object across
	// handoff — it is never reset or copied — and is discarded
	// with the entity on removal. No snapshot, wire, or DB
	// representation: ephemeral bounded dedupe only.
	recentOps *recentOpIDs
}

// snapshot copies the entity's observable state.
func (e *entity) snapshot() EntitySnapshot {
	return EntitySnapshot{
		ID:                    e.id,
		CharacterID:           e.characterID,
		Position:              e.position,
		Cell:                  e.cell,
		Yaw:                   e.yaw,
		Speed:                 e.speed,
		VolumeFlags:           e.volumeFlags,
		LastProcessedInputSeq: e.lastProcessedSeq,
		OwnershipGeneration:   e.generation,
		IsPlayer:              e.isPlayer,
	}
}

func (p *entity) condition(key string, tick uint32) *timedSpell {
	c := p.conditions[key]
	if c != nil && c.duration != 0 && tick-c.start >= c.duration {
		return nil
	}
	return c
}
