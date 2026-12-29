# Voxilian Backend SPEC (v0.4.92)

> Living backend contract. See [the implementation plan](implementation-plan.md)
> for verified work, dependencies and release gates. Requirements describe
> target behavior. A frozen interface alone does not establish that the
> executable uses it. Earlier per-task exclusions apply to that task only.
> [Mechanics reference](meridian59.md) supplies the source formulas.
> Later numbered corrections take precedence over historical staging notes.

## 0. Locked decisions

| # | Decision | Value |
|---|---|---|
| D1 | World model | **Seamless + embedded interiors**: one continuous overworld; dungeons / Underworld / guildhalls are embedded regions/interiors in the same coordinate space (separate coordinate bands or y-layered volumes), NOT boxed instances |
| D2 | Transport | **WebSocket + hand-packed binary codec, M59-style** ([Godot 4.8 client](client-roadmap.md)). Opcode envelope, versioned messages, zero codec deps both sides. JSON reserved for admin/debug surfaces only |
| D3 | Topology | **Single world process** for MVP. Sessions, presence, and rate limits are in-process memory. No Redis, no external bus. Spatial workers are a later scale-out, designed for but not built |
| D4 | Persistence | **Snapshot + write-through**: PG is authoritative; sim keeps hot state in memory, snapshots every N sec + write-through on critical events (death, trade, logout, guild/faction change) |
| D5 | DB stack | **PostgreSQL 18 + pgx + sqlc + goose**. No other datastore. Current pinned versions in §2 |
| D6 | Auth | **External Keycloak IdP (OIDC)**. Godot client uses Authorization Code + PKCE via system browser; backend validates access JWTs via cached JWKS and never sees passwords (DECISION §13.4) |
| D7 | Persistence rule | **PG materialized state = recovery source of truth; ledger = audit trail, NOT event sourcing.** Critical ops update state + ledger atomically in one PG txn; aggregate-root `revision`s (character, item, bank) guard child rows so async snapshots can never overwrite newer critical writes (§8.1) |

## 1. Goals / non-goals

Goals (MVP backend):
- G1: Authoritative sim for a seamless overworld: movement, AOI streaming,
  combat (M59 hit/damage formulas), vitals/regen, mobs + AI, loot, trade/bank,
  death + corpse + Underworld-region respawn.
- G2: M59 progression port: 6 stats (creation point-buy), spells/skills 1–99%
  use-based improvement, HP-as-level advancement, learn-points gate.
- G3: Sessions/presence/rate-limits in process memory; durable ledger in
  PG 18; clean `sim` vs `store` separation so spatial sharding can be added
  without rewriting game logic.
- G4: Operable locally via compose; observable (logs/metrics/health); admin
  console parity with M59 basics (create account/character, save, kick).

Non-goals (MVP): guilds wars/rent, factions/territory, Justicar justice,
Assassin Game, Jala hinder matrix, housing/rentables, weather/hour cycle,
multi-process sharding, client prediction reconciliation beyond baseline
server-reconcile, browser/web export specifics.

## 2. Tech stack (pinned, Sept 2026)

| Component | Version | Notes |
|---|---|---|
| Go | 1.27 (repo already `go 1.27.0`) | |
| PostgreSQL | 18.x (local 18.6) | Source of truth |
| pgx | `github.com/jackc/pgx/v5` **v5.10.0** | Driver + pool; supports PG14+, Go 1.25+ |
| sqlc | **v1.31.1** | Generate typed queries from SQL; config `sqlc.yaml`, `pgx/v5` emit |
| goose | `github.com/pressly/goose/v3` **v3.28.0** | `migrations/*.sql`, embed + `voxilian migrate` cobra subcommand |
| CLI | cobra (already `v1.10.2` in `go.mod`) | `voxilian serve / migrate / admin / seed` |
| WS | `github.com/coder/websocket` **v1.8.15** | Pick over archived gorilla; single maintained dep |
| OIDC/JWT | `github.com/lestrrat-go/jwx/v4` **v4.4.0** + `github.com/jwx-go/jwkfetch/v4` **v4.0.4** | Access-token validation against Keycloak JWKS (D6); Go 1.27 stdlib `encoding/json/v2`, no `GOEXPERIMENT=jsonv2` |
| Logging | `log/slog` (stdlib) | Structured JSON with sensitive fields redacted |
| Metrics | Prometheus client v1.24.1 + `/metrics` | Counters/histograms per §10 |
| Testing | stdlib + `testcontainers-go` v0.44.0 for PG integration | Unit sim with fake clock/store |

## 3. Process architecture (single world process)

```text
              +------------------- voxilian (one process) -------------------+
Godot clients <--WS--> gateway (auth, sessions, AOI fanout) <-> sim (cells, |
                         combat, AI, regen, advancement) <-> store (sqlc→PG) |
                                                                            |
  sessions/presence/rate-limits: in-memory registries (gateway-owned)        |
              +--------------------------------------------------------------+
PG 18 (durable) · memory (ephemeral; rebuilt on restart) · /metrics /healthz
```

- MUST: exactly one goroutine-group owns each map cell's mutable sim state
  (single-writer per cell; cross-cell actions via sim message queue, never
  shared maps). This is what later allows moving a cell to another worker.
- MUST: gateway never applies game rules; it authenticates, rate-limits,
  routes intents to sim, and fans out AOI-filtered deltas.
- MUST: store is the only production pgx/sqlc owner: it is the only
  package importing pgx/sqlc output. Sim depends on a
  `Store` interface (fake-able in tests).
- MUST (dependency direction, frozen v0.3.43): `internal/persist` is
  the Store <-> Saver/recovery composition layer and may import
  `sim` + `store`. `internal/sim` MUST NOT import `store`,
  `persist`, pgx, or generated sqlc. `gateway` MUST NOT implement
  death gameplay or call Store transactions as a substitute for the
  sim owner. Where future live death runtime requires persistence:
  the sim owner emits/submits typed immutable work to a
  non-blocking seam, the off-owner persistence composition
  executes T5c2 adapters/recovery, a typed sim completion command
  returns the result to the single sim owner, and the sim owner
  performs all live-state mutation. No blocking PostgreSQL call
  may execute on the sim-owner goroutine; no persistence goroutine
  may directly mutate an entity. `sim -> persist` would create an
  import cycle and is forbidden.
- Repository layout:
  `cmd/ (serve,migrate,admin,seed)` · `internal/{config,gateway,sim,store,session,auth,admin,observe,world}` ·
  `migrations/` · `queries/` · `sqlc.yaml` · `compose.yaml`.

## 4. Seamless world model

- D1 consequence: **no room teleport graph as the primary space**. M59's 265
  rooms become *authored content bands* placed in world coordinates
  (starter town footprint, dungeons as walled complexes / y-separated volumes,
  Underworld as a distant region). M59 `ROOM_*` flags become **volume flags**
  (safe-death, no-PK, no-combat, sanctuary ×2/×3 heal, hometown, kill-zone).
- Coordinates: world units in meters, float64 server-side; **voxel chunk
  16³**, origin and constants defined by `internal/world` and shared with
  the Godot client (single source: `world.toml` or generated constants —
  DECISION §13.1). 1 M59 square ≈ 1 m for range ports (validate in
  playtest). World content comes from the configured `WorldSource`
  (DECISION §13.5): `classic` authored data or `procedural` deterministic
  generation.
- Spatial index: uniform grid cells of **32 m** (2×2 chunks) → each cell has
  an owner worker (MVP: all local). Neighbor lookup for melee/AoE/AOI.
- AOI/interest: per-session subscription = cells within **96 m** (3-cell
  radius; tunable to 128 m if min-spec testing shows headroom — DECISION
  §13.1) + interior volume override. Gateway sends: full snapshot on
  cell-enter, then deltas at tick; entity despawn on cell-exit. MUST
  throttle: movement states ≤ 10 Hz per entity in AOI; combat/vital events
  immediate. Procedural mode: client generates terrain from seed, AOI
  bandwidth is entities-only; classic mode streams chunk data (hence the
  conservative 96 m default).
- Embedded interiors: dungeons/Underworld/guildhall volumes flagged
  `INTERIOR`; entry by walking through portal volumes. Wording precision:
  a portal to a distant coordinate band IS a server-side coordinate
  remap under the hood — the "seamless" guarantee is no loading screen,
  no session break, uninterrupted input (optionally masked by a short
  fade), followed by a cell-snapshot swap. Death-respawn, explicit movement spells (§9.7.4 and §9.7.25) and
  admin summons use remaps outside portals (logged).
- Portals/doors/locks (M59 shatter-lock, guildhall keys) are volume
  edge-rules evaluated by sim.

### 4.1 Shared world contract (M10-T1)

Use `backend/voxilian/world.toml` as the shared manifest. Keep its
sections, keys, decimal integers, one-line strings and integer arrays
readable with Godot ConfigFile as well as a strict TOML decoder.
Use separate named sections such as `[portal.west_gate]` in the
authored atlas under `seed/world`. Both sides must pass the shared
fixtures in `testdata/world`. A headless format check leaves actual
client rendering, hardware and UX validation to the client project.

* Start with v1. The welcome descriptor uses classic mode 0, seed 0,
  or procedural mode 1, all 64 seed bits. Version 1 pins the published
  layout, materials, movement geometry and procedural rules. Increment
  the version before changing any shipped mapping. Accept `world.mode`
  (default `classic`) and `world.seed` (default 0, unsigned decimal)
  from config, with `VOX_WORLD_MODE` and `VOX_WORLD_SEED` overrides.
  Keep the existing constants-path and seed-directory settings.
  Validate configuration and every shared constant at startup. Fail
  closed on missing, conflicting, unsupported or malformed data.
* `internal/world.WorldSource` is read-only after construction. Expose
  the descriptor, cell chunks, `SolidAt`, `VolumeFlagsAt`, `InteriorAt`,
  `PortalAt`, `IslandAt`, home and Underworld placements, travel sites
  and mana nodes. No disk, network or database access on the owner.
  Detach mutable results. Keep §5.3's exact XZ movement, point samples
  and negative-coordinate floor semantics. All authored points are
  in whole metres with Y up, X east, −Z north. The collision surface
  for walking is Y = 0. Unit voxels are half-open. Air is material 0.
  Nonzero voxels are solid, including deep water at foot height. Do
  not place passes under solid walls or walk across the world edge.
* An axis-aligned box consists of `min` and `max`, each a three-element
  [x,y,z] array. Include min and exclude max. Every extent is positive.
  A portal additionally has `destination`, a safe [x,0,z] outside all
  triggers. The named source must include the walking surface. Reject
  intersecting triggers, invalid bounds and blocked destinations.
  Remaps are directed. A return trip needs a second trigger. Interiors
  occupy distinct whole XZ cells. Use district 0 for the surface and
  stable positive district IDs for separated interiors. Restrict the
  §7.2.6 neighborhood to the observer's district. Combine all matching
  volume flags with OR. Metadata, encounter footprints and protected
  travel corridors are identical in both modes.
* Each 32 m cell holds four 16³ chunks. For local horizontal chunk
  coordinates (u,v) in 0..1, `chunkIdx = u + 2v`, origin
  (32cx + 16u, −1, 32cz + 16v). The lowest layer is the floor.
  Within a chunk the index is x + 16z + 256y in local voxel units.
  The manifest fixes the material and flag numbers. A classic 218
  carries one entire chunk, fragIdx 0, fragCount 1. Its bytes start
  with format byte 1 followed by maximal equal-material runs in index
  order. Each run is a little-endian u16 count followed by a u8
  material. Require exactly 4096 voxels with known materials, reject
  zero runs, adjacent identical runs, overflow and trailing data.
  Worst case is 12289 bytes. Keep the existing outer message length
  and extension behavior. Procedural sessions receive no 218 frames.

### 4.2 Authored atlas and protected routes (M10-T2a)

Store the v1 atlas in `seed/world/atlas.toml`, alongside its named
terrain layers. Read the manifest at the configured constants path.
Validate the atlas before publishing it. Use only lowercase ASCII
names with digits or underscores after a leading letter, at most
48 characters, for layout keys and layer basenames. Read each named
layer once, in atlas order. Reject path components, duplicate names,
unknown fields, inconsistent geometry and files over 1 MiB.

* `[atlas]` supplies version, cell-aligned half-open min/max bounds,
  a non-air floor material, ordered `layers`, `home` site key and
  `underworld` point. Cover Y from −1 inclusive to 15 exclusive and
  at most 1024 cells. Fill the exterior with impassable rock. Each
  layer uses named `[brush.<key>]` sections ordered by ASCII key,
  each with a material and a list of six-integer boxes (min triple,
  max triple). Later boxes replace earlier voxels. Air can carve
  above the floor. Bound total painting work before iteration.
* In the atlas, `[volume.<key>]` gives a box and a list of volume
  flag names. `[district.<key>]` supplies a cell-aligned, full-height
  box and unique positive u16 ID. Disjoint districts imply Interior
  on the whole cell. `[island.<key>]` marks the island predicate.
  Use the portal rules in §4.1. Interior boundaries require a
  physical barrier. A character can cross districts only by remap.
* `[site.<key>]` has a display name and position. `[node.<key>]`
  has a single-bit ID, position and optional alignment (§9.7).
  Use §4.1 coordinates. Reject invalid, blocked, coincident or
  portal-covered points. Real releases require all 12 non-guest
  nodes, six travel sites and a clear spawn at Saltwind [0,0,0].
  Use the same positions and settlement layouts in both modes.
* Check authored encounter discs, shops and landmarks against
  the actual terrain. Establish traversable routes to services,
  hunting areas, nodes and portals. Use directed portal edges for
  connectivity tests. Keep the Underworld separate from ordinary
  surface travel. Cover the Saltwind core with NoCombat, NoPK and
  Hometown. Give the starter hunting area NewbieArea and NoPK.
  Keep hostile spawns outside the protected core. At a rest pulse
  use the live location to resolve TripleHeal ×3, Sanctuary ×2,
  otherwise ×1, in that order. Never multiply both bonuses.

### 4.3 Underworld and durable release (M10-T2b)

* Install both death placements from the validated atlas before
  gameplay starts. The newbie-area route lands at home without
  pending death. Other real deaths land at the Underworld spawn
  in a sealed district with Underworld, Interior, NoCombat, NoPK
  and NoMagic throughout. Keep the path from spawn to the marked
  gate walkable. Its sole destination is the home site. Exclude
  the Underworld from all ordinary portals and travel spells.
* At live entry require a pending death exactly in the Underworld.
  Check the stored Y = 0 position against the active map. If §9.5
  millimetre rounding placed the player inside a solid, try one
  millimetre toward −X, −Z, then both, only on the integer planes
  crossed by rounding. Require the same district and pending state.
  Reject other invalid placements before publishing the player.
  A recovered character on the gate remains subject to LeaveHold.
* The owner recognizes LeaveHold by an Alive character with pending
  death occupying the marked exit after movement or on recovery.
  No client message directly invokes it. Keep 120, Portal of Life
  and ordinary movement semantics in §9.5. Each event resolves the
  configured default cost and current frenzy state (off in v1).
  While a Portal of Life result or a character write is outstanding,
  defer exit. If capacity is unavailable before reservation, spend
  no RNG and retry only while still on the pad. Limit retries to
  one per simulated second per player. Use the same cadence for
  frozen attempts after definitive pre-Store failures.
* For this event only, freeze the gate destination as the position
  of the complete character image in §9.5.11a. Keep the live actor
  in the Underworld until success. The position, ability losses,
  vitals, flags and pending deletion must all commit together.
  Reuse §9.5's token, lock, single penalty roll, ordered Saver
  reservation, retry and lost-ack proof. Preserve the existing
  in-place owner operation for non-remapping callers. Never replay
  a Store-crossed attempt on an unproven outcome. Fence it from
  ordinary saves and disconnect for authoritative recovery.
* Apply the matching completion once. For the gate, finish with an
  owner handoff to the frozen destination, a stopped movement
  sample, cleared position history and refreshed personal state.
  Preserve identity, session, input sequence and the §9.5 penalty
  reconciliation rules. A reconnect sees either the prior pending
  Underworld image or the complete returned image. A retry or late
  completion may never move a second player or grant a second exit.

### 4.4 The Western Vaults and walking portals (M10-T2c)

* Connect the western road from Saltwind to district 1, an authored
  dungeon with a separate outward gate back to that road. Keep the
  27 underground encounter sites, trainer and three underground
  nodes accessible from the entrance. Verify their routes in both
  modes through the same §4.1 controls and collision geometry.
* Only translating Alive players can use an ordinary gate. Resolve
  the first open collision substep that enters its half-open volume
  from outside. Give it priority over temporary rifts. Exclude both
  ends of §4.3's special release path from ordinary remaps. Landing
  consumes the rest of the tick's translation. Use a single ownership
  transfer to the landing point, charge movement once, and publish
  only the landing sample for that tick. Abort safely on failed
  handoff. Never walk or remap a creature through an exit.
* Keep the same player, session, yaw, held directions, run state and
  accepted input anchor across the transfer. Permit the next tick to
  continue with held input. Clear old position history, interrupt
  trances, end out-of-range trades, recompute flags, and apply the
  §9.4b.16 entry reset to unsafe arrivals. Technical cell transfers
  alone never trigger these rules.
* Filter the sorted §7.2.6 cell set by the center's district before
  indexing subscribers, preparing snapshots or streaming chunks.
  Remove departed entities and introduce the destination population
  on the same connection. Keep the controlled handle stable. Keep
  spatial targeting and local speech within the same district.
  §6.3's entry barrier occurs once per actual world entry. A gate
  crossing updates cell coverage without another handshake or 219.
  Test the authoritative trace here and the emitted stream in M10-T4.
  Client display and fade timing remain client-side tests.

### 4.5 Procedural terrain v1 (M10-T3)

Load the same authored atlas in either mode. A procedural descriptor
sets mode 1, the requested unsigned 64-bit seed and version 1. Reject
unknown modes or versions and nonzero classic seeds. Clients bundle
the matching layout and generator data with the build. No procedural
chunks travel over the network.

* In procedural mode read `seed/world/growth.toml`, with a [growth]
  section, integer version 1 and a list of protected surface encounter
  discs [x,z,radius] in `encounters`. Require unique integer triples
  inside the atlas with radius 0..64. Verify the list against the
  actual catalog. Never generate in a tile touching the closed
  bounding square of a disc.
* Partition each surface chunk into four aligned 8×8 tiles. Only
  generate if all 64 columns have grass floor, air above it and zero
  volume flags at Y = 0, with no portal or landmark. Interior cells,
  roads, structures, protected volumes and all other tiles stay
  authored. Each feature leaves the tile perimeter open. This keeps
  every pre-existing path across a tile connected for every seed.
* All hash operations use unsigned 32-bit words. Mix a word by
  twice applying `x = ((x xor (x >> 16)) * 0x045d9f3b) mod 2^32`,
  then return `x xor (x >> 16)`. With low and high seed words L and H,
  use `base = mix(mix(L xor 0x9e3779b9) xor H)` and
  `draw(x,z,s) = mix(mix(base xor s xor x) xor z)`. Use two's
  complement for negative coordinates. No global RNG or generation
  order dependency. Signed 64-bit clients can mask each product.
* Use `draw(cx,cz,0x243f6a88) & 3` on 32 m cells to select the
  region's accent floor (moss, soil, gravel or sand in order).
  Use `r = draw(x,z,0)` at the tile's minimum XZ corner in metres. The center is at local
  `(3 + bit3(r), 3 + bit4(r))` with bit zero least significant.
  Paint a 5×5 accent floor centered there, omitting four corners.
  Set h = 4 + bits 5..6 of r. Use the low three bits for features.
  Offsets below are relative to that center. All Y ranges are
  half-open in absolute metres.

| Value | Feature |
|---|---|
| 0..2 | Open ground |
| 3..4 | One timber trunk [0,h), 5×5 leaves [h−2,h) around the trunk with four corners omitted, then 3×3 leaves [h,h+2) |
| 5 | A 3×3 slate base [0,1), one limestone pillar [1,h) and a copper cap [h,h+1) |
| 6 | A 3×3 stone block [0,2), topped by a 2×2 block at offsets 0..1 in XZ [2,h−1) |
| 7 | A 3×3 spring of water [−1,1) |

Compare full material arrays, including signed cell boundaries, zero
seed and seeds with bit 63 set. Require every spawn, service and
portal route in §4.2–4.4 to remain viable.

### 4.6 Streaming and entry cutover (M10-T4)

Preserve §7.3.5's physical ordering and account guard. On servers with
a real world, stage a fully validated, detached player before the
successful 217. Hold the character binding and a never-reused entity
ID. Exclude it from resident cells, ordinary commands, AI, gate
triggers, timers, public presentation and saves during loading.
Abort releases the reservation and registered revisions. Start fresh
gameplay deadlines when admitting the player after physical 219 and
CompleteEnterWorld. Teardown must also handle a failed partial commit.

* Use one consistent read of the public presentation index for the
  current district-filtered cells, including static world objects.
  Add the reserved player's presentation. Prepare an unpublished
  epoch with own handle 1. Issue other handles in ascending entity
  ID order, sharing §7.2's allocator for later inventory and deltas.
  Limit one cell snapshot to a valid §6 frame. Reject overflow before
  publishing partial state. Use only public wire fields and local IDs.
* Send 203 for every covered cell, even empty ones, in canonical
  cell order with entries sorted by entity ID. Send matching 220 for
  each listed service after its introduction. In classic mode send
  the four §4.1 fragments of every cell in chunk index order. Wait
  for physical write of every baseline message through the normal
  reliable writer. Only then write 219. No live visibility,
  dispatchable handles or gameplay before that barrier.
* Activate those exact handles and compare with current presentations.
  Retire missing entities with 206, send 204 for newcomers, reconcile
  movement and apply viewer-dependent visual stats. Keep §9.7's
  appearance projection and always send the private HUD, inventory
  and learned abilities. A baseline entry already introduces that
  handle, so never send a redundant create or shop listing. Preserve
  ordering with concurrent movement, public spawns and removals.
* In play, a center-cell change diffs subscriptions. For every newly
  entered cell send a full 203, retaining matching issued handles.
  Introduce new entities in that snapshot before dependent deltas.
  Send 206 only for departures and keep 204 for new entities in
  existing coverage. Send 220 on first visibility. Clients discard
  departed cells and ignore terrain outside their current coverage.
  Apply the same rules to portals, spells and respawn. A client
  invalidates the entire prior epoch on leave or connection loss.
* Pace reliable 218 per session across entry and live streaming.
  Admit at most 8 fragments per simulation tick and 6144 complete
  Voxilian frame bytes per 50 ms window. Do not accumulate idle
  credit. A larger single fragment consumes a window alone and
  charges enough successive windows to cover its full size.
  This sets a server-side design target of 983040 bit/s sustained
  terrain traffic, excluding transport overhead. Measure separately
  from entity traffic and client decoding or rendering. Real hardware
  measurements remain a release check. Other reliable and state
  traffic keeps §7.1's rules. Procedural mode emits no 218.
* Never block the simulation or shared fanout loop on network I/O or
  pacing. Keep at most one live terrain sender per session with
  bounded work for current coverage only. Replace obsolete work,
  preserve progress for retained cells and stop on exit. Reconnect
  always starts a fresh, complete baseline. Retain the slow-client
  and cancellation rules of §7.1.

## 5. Sim loop & tick rates (ported from M59, adapted)

| Loop | Rate | Notes |
|---|---|---|
| Movement integration + cell handoff | 20 Hz | Server-authoritative; `102 move {inputSeq, heldDirs, runFlag, yaw}` ≤ 10 Hz, never positions; header tick = sampling tick; server echoes `lastProcessedInputSeq` in `205`; client rewinds+reapplies on error > 0.5 m (§6.3); walk ~3.5 m/s, run ~7 m/s w/ M59 vigor gate (DECISION §13.2) |
| Mob AI (chase/move/attack decision) | chase 6–7 Hz equivalent, move/attack 1 Hz (M59: 150 ms / 1500 ms / 1000 ms) | Per-mob staggered timers, not global lockstep |
| Melee/ranged attacks | max 1 swing/s per attacker (M59 `IsOkayAttackTime`) | Hit `(Off*55)/Def` 10–95%; server-side range check at processing time, no rewind for MVP; position-history ring kept for future lag comp (§13.2) |
| Spell casts | per-spell `cast_time` + 2 s post-cast | Mana/vigor/reagent/karma gates per spec |
| HP/mana/vigor regen | event-driven timers per entity (M59 `CalculateHealthTime/ManaTime`) | Same formulas; sanctuary ×2/×3; faction regen phase 2 |
| Advancement/HP-gain rolls | on kill events | Same highmark math; write-through to PG on +1 HP / +1% milestone |
| Snapshot saver | every 60 s dirty-entities + on critical events | Revision-guarded conditional writes only (§8.1); write-through: death, trade accept, logout, char create/delete, guild/faction change (phase 2) |

- MUST: sim uses injectable clock + RNG for deterministic tests.
- MUST: all damage/rolls happen server-side; client-sent damage values are
  rejected (anti-cheat carries M59's buffed-Max halving, PK loot tags, reagent
  checks).

### 5.1 Cell ownership and handoff (single-writer seam for future sharding)

MVP runs all cells in one process, but the ownership rules below are
normative NOW so sharding later is a transport change, not a rewrite:

- An entity has exactly one authoritative cell owner at any tick.
- Handoff carries an ownership epoch (cell + `u64` generation bumped per
  transfer). Source cell stops mutating the entity after hand-over;
  destination installs it before/at a well-defined tick and only then
  accepts its intents.
- Intents arriving mid-migration are queued at the gateway and routed to
  the destination owner — never processed twice, never dropped silently
  (sender gets `202 error{retry}` only if the queue itself is saturated,
  §7).
- Cross-cell actions split by kind — a coordinator cell NEVER mutates a
  neighbor directly:
  - Combat: attacker owner validates (range/LOS/cooldowns against a
    committed neighbor snapshot) → emits `DamageIntent{opID u64, ...}`
    to the target owner → target owner applies damage **exactly once**
    (dedupes by `opID`; receivers are idempotent, retries safe).
  - Atomic multi-party ops (trade accept, give): coordinator validates
    both sides against current revisions → ONE PG transaction commits
    durable ownership (§8.1) → commit messages carrying the same `opID`
    update each owning cell; cells apply only the `opID` they haven't
    seen.
  - Every cross-cell operation carries an `opID` (`u64` snowflake-ish:
    time + worker + counter); all receivers idempotent. This preserves
    the single-writer invariant while actually allowing HP and
    inventories to change across boundaries.
  - Post-commit delivery failure: if the PG transaction committed but an
    in-memory commit notification never reaches/applies on an owning
    cell, that aggregate MUST be reloaded/reconciled from PG before it
    accepts further mutating intents. PG is authoritative — recovery is
    reload, never "make the notification transactional".
  - `opID` dedupe is bounded, not infinite: per-entity/cell recent-`opID`
    cache covering at least the maximum internal retry/handoff window;
    entity handoff carries the recent dedupe state so a retry across a
    handoff cannot double-apply.

### 5.2 Deterministic sim skeleton (frozen, v0.3.14)

This section freezes the M4-T1 sim skeleton only: fixed-step tick loop,
XZ cell grid, in-process entity registry, injectable clock/RNG, and the
post-tick position-history ring. It adds no movement, handoff, AOI,
saver, collision, or world-content behavior.

#### 5.2.1 Fixed-step tick semantics

- `config.tick_hz`: default `20`, valid range `1..120` (existing config
  validation is unchanged), MVP production target `20 Hz`.
- The engine uses the configured tick rate as a FIXED simulation step:

```text
dtSeconds = 1.0 / tickHz
```

- Future movement/combat systems express rates per second and scale by
  this fixed `dt`. Physics `dt` is NEVER derived from actual
  wall-clock elapsed time.
- At the default 20 Hz the tick period is `50 ms`.
- The simulation is fixed-step. Production wall-clock scheduling
  decides WHEN a step runs; it does NOT decide the amount of simulated
  time represented by a step.
- While gameplay is running, one delivered ticker pulse executes
  exactly one simulation step. See §5.2.3 for operational holds. M4
  deliberately does NOT execute burst catch-up ticks based on elapsed
  wall time. If the process is overloaded and ticker delivery is
  delayed/coalesced, the simulation falls behind wall time rather than
  entering an unbounded catch-up spiral. No adaptive timestep behavior.

#### 5.2.2 Tick numbering

- Initial tick is `0`; the first executed simulation step is tick `1`.
- Each executed step increments the tick exactly once.
- Tick type is `uint32`. Wraparound is normal (`MaxUint32 -> 0`) using
  the same conceptual modulo-2³² serial domain as the protocol header
  tick. There is no "tick 0 means invalid" rule.

#### 5.2.3 Clock seam and Run semantics

- The engine depends on a minimal injectable ticker/clock seam,
  conceptually equivalent to:

```go
type Ticker interface {
    C() <-chan time.Time
    Stop()
}

type Clock interface {
    NewTicker(time.Duration) Ticker
}
```

- Exact Go names may differ. Production wraps `time.NewTicker`;
  tests use a manual ticker. No sleeps are required for tick-loop
  correctness tests.
- The engine also exposes (or internally provides) a synchronous
  fixed-step operation usable by unit tests without wall time,
  conceptually `Step()`. `Run` MUST call the SAME step core; there are
  no separate test and production simulation paths.
- `Run(ctx)` creates exactly one ticker, waits for pulses, executes
  one `Step` per active pulse, stops the ticker on exit, and returns when
  `ctx` is cancelled. No ticker/goroutine leak. Cancellation does NOT
  execute an extra final tick. Graceful persistence/shutdown belongs
  to M4-T4, not here.

- A service hold (§10) is the explicit exception to advancement.
  Check the nonblocking runtime policy at the owner scheduling
  boundary. On hold, consume pulses without changing tick, gameplay,
  timer anchors or history. Keep serving the bounded mailbox so
  admitted writes and lifecycle operations can complete. Never
  replay skipped pulses. An acknowledged shutdown quiesce holds
  for the remainder of this Run. A temporary outage hold can resume.
  A restart creates a fresh run and ticker. Readiness is signalled
  only after acquiring ownership and creating the ticker.
- Wall time used to measure a step must never affect its inputs.
  A service heartbeat follows each finished step or held pulse.
  A gap of five seconds with no heartbeat fails both operational
  health and readiness until the next pulse. Keep this check
  independent of PG probes. Report work duration only for executed
  steps, overrun against the configured period, held pulses,
  ingress outcomes and observed queue depth.

#### 5.2.4 Server geometry (`internal/world`)

- Server-side world vector (authoritative positions remain float64
  meters):

```go
type Vec3 struct {
    X float64
    Y float64
    Z float64
}
```

- Server code MUST NOT reuse protocol `Position` (fixed-point
  millimeters) for simulation: `proto.Position` is wire millimeters,
  `world.Vec3` is simulation meters. Protocol conversion belongs to
  later gateway/sim integration.
- Canonical server geometry constants owned by `internal/world`:

```text
ChunkEdgeVoxels        = 16
CellSizeMeters         = 32
DefaultAOIRadiusMeters = 96
```

- M4-T1 establishes the server canonical geometry API only. It does
  NOT create or parse `world.toml`, does NOT modify the Godot client,
  and the existing `WorldConstantsPath` remains staged for later
  world/content loading.
- Cell coordinates are 2D XZ:

```go
type CellCoord struct {
    X int32
    Z int32
}
```

- Y does NOT select the cell (matching the wire cell shape `i32 cx +
  i32 cz`). Embedded interiors may use Y/volume semantics later
  without changing the base XZ grid.
- Position-to-cell conversion uses mathematical floor, NOT Go integer
  truncation:

```text
cx = floor(position.X / 32)
cz = floor(position.Z / 32)
```

- Required boundaries (same for Z):

```text
X =   0.0      -> cell  0
X =  31.999    -> cell  0
X =  32.0      -> cell  1

X =  -0.001    -> cell -1
X = -32.0      -> cell -1
X = -32.001    -> cell -2
```

- Invalid simulation positions: any component `NaN`, `+Inf`, or
  `-Inf` is rejected; X/Z whose floored cell result cannot fit `int32`
  is rejected; Y must also be finite even though it does not select
  the cell. Rejection uses a stable world-domain error — never panic
  and never silent clamp.
- Canonical cell iteration is `X` ascending, then `Z` ascending. Any
  engine operation whose result can affect simulation state MUST NEVER
  depend on Go map iteration order; this ordering is part of the
  determinism contract.

#### 5.2.5 Entities and registry (M4-T1 skeleton)

- Internal sim entity identity is an opaque domain:

```go
type EntityID uint64
```

- Rules: `0` is invalid/reserved; the first allocated ID is `1`;
  allocation is monotonic and never reused during one engine lifetime
  (natural `uint64` space). This ID is NOT a PostgreSQL durable ID,
  NOT a session-local NetEntityID, and NOT sent on the wire. Later
  systems may associate durable/session identities with it without
  overloading those domains.
- The M4-T1 base entity contains only skeleton state: internal
  `EntityID`, authoritative `Vec3` position, current `CellCoord`, and
  position history. It MUST NOT add HP/mana/vigor/stats, combat state,
  character DB IDs, mob protos, inventory, velocity, or movement
  input before their owning tasks.
- Each active sim cell owns its entity collection, conceptually
  `CellCoord -> Cell -> EntityID -> mutable entity`. A global locator
  maps `EntityID -> CellCoord` for lookup. No global mutable entity
  pointer is handed to callers; inspection APIs return immutable
  snapshots/copies containing at least `EntityID`, `Position`, and
  `CellCoord`. Cell entity listings are deterministic in `EntityID`
  ascending order.
- Single-writer rule for M4-T1: ONE engine simulation loop owns
  mutation of ALL cells, so each cell has exactly one writer. M4-T1
  creates no per-cell goroutine, per-entity/per-cell mutex, worker
  pool, actor framework, or external bus. The layout keeps cell
  mutation encapsulated so M4-T3 can later split ownership/handoff
  without rewriting gameplay state.
- No cross-cell handoff in T1 (M4-T3a owns it): a position-mutation
  operation whose new position belongs to another cell MUST return a
  stable "handoff required" / cell-boundary error and leave the entity
  unchanged, never silently move it between cell maps.
- Add is all-or-nothing: validate position, compute cell, allocate a
  fresh `EntityID`, lazily create the active cell if needed, insert
  under that cell, update the global locator. An invalid position
  allocates NO ID and mutates nothing.
- Remove deletes the entity from its owning cell, deletes the global
  locator entry, and discards its history. Unknown IDs return a
  stable not-found error. Empty active cells are removed (M4-T1 cells
  represent active sim ownership, not terrain storage; world terrain
  cells arrive later from `WorldSource`).

#### 5.2.6 Position history

- History duration is `2` simulated seconds, so capacity is
  `2 * tickHz` samples (`40` samples at the default 20 Hz; changing
  dev/test `tickHz` preserves the 2-second simulated horizon).
- Sample type (simulation-time data, no wall-clock timestamp):

```go
type PositionSample struct {
    Tick     uint32
    Position world.Vec3
}
```

- Sampling phase: at the END of every successfully executed simulation
  tick, exactly one sample is appended for every live entity,
  representing that tick's final authoritative position. An entity
  added before tick 1 has an initially empty history; after tick 1 it
  holds one sample at tick 1. Future gameplay phases insert BEFORE
  history sampling; gameplay MUST NOT run after the same tick's
  historical sample.
- The ring has fixed capacity; the oldest entry is overwritten when
  full; steady state performs no allocations; inspection returns
  oldest -> newest copies. At 20 Hz after 45 ticks an entity present
  throughout holds 40 samples for ticks `6..45`. Wrapped tick numbers
  are NOT sorted numerically — ring order itself is chronological.
- Removing the entity removes its history. A recreated entity gets a
  new `EntityID` and a new empty history (no ABA via ID reuse).

#### 5.2.7 RNG seam

- Sim receives an injected RNG dependency over a deliberately narrow
  interface, conceptually:

```go
type RNG interface {
    Uint64() uint64
}
```

- M4-T1 needs no random gameplay behavior; future tasks expand/adapt
  internal random helpers only when they require bounded
  integer/floating-point rolls. No custom PRNG algorithm is
  introduced; tests may use deterministic stdlib `math/rand/v2`;
  production seeding/wiring belongs to executable/bootstrap work.
- Package-global randomness is forbidden in sim production code
  (`global rand` calls, time-based seeding, hidden `crypto/rand`
  inside gameplay). All gameplay randomness MUST eventually descend
  from the injected engine RNG.

#### 5.2.8 Deterministic step ordering and contract

- Each tick executes skeleton bookkeeping in this order:

```text
1. allocate/increment tick
2. process active cells in canonical CellCoord order
3. within a cell inspect/process entities in EntityID ascending order
4. append each live entity's post-step position-history sample
```

- T1 has no gameplay systems, so steps 2/3 perform only skeleton
  bookkeeping.
- Determinism contract: given the same initial world, the same
  sequence of submitted mutations, the same tick pulses, the same RNG
  seed, and the same config, the observable trace MUST be
  byte/logically identical independent of Go map iteration. The test
  trace includes tick, ordered cells, ordered entity snapshots,
  ordered history tails, and a deterministic RNG sample sequence when
  the test draws through the injected RNG.

#### 5.2.9 Explicit non-scope for M4-T1

- No gateway integration: no `102 move`, no `205 entity_move`, no
  gateway `TickFunc`, no session lifecycle, no AOI outbound producer.
  M3 gateway remains untouched.
- No `Store` dependency: sim/world production code imports stdlib
  plus `internal/world` as needed — no `store`, `pgx`, `sqlc/gen`,
  `gateway`, `session`, or `proto`. Architecture direction remains
  `gateway -> sim -> Store interface`; T1 needs no `Store` interface.
- No `WorldSource`: no classic loader, procedural generator,
  `world.toml` parser, volumes, portals, collision, or terrain. M10
  owns world content; M4-T2 owns the minimal `CollisionWorld` seam.
- No M4-T2 behavior: no movement integration, walk/run speeds,
  `inputSeq`, yaw, velocity, collision, `205 entity_move`,
  reconciliation, or speed anomaly detection.
- No M4-T3 behavior: no ownership generations, handoff queues,
  migration, cross-cell `opID`, dedupe, or retry routing.

#### 5.2.10 Runtime command ingress (frozen, v0.3.22)

Once `Engine.Run(ctx)` is active, mutable Engine state may be changed
ONLY by the Run goroutine itself — including movement submission,
entity add, and entity remove. External goroutines (gateway handlers)
never call the direct mutation methods concurrently with Run. The
existing `AddEntity` / `RemoveEntity` / `SubmitMove` / `Step`
signatures do NOT change: they remain owner-local synchronous
primitives, documented as safe only when the caller owns simulation
execution. The concurrent gateway-facing APIs below are separate.

Ingress mailbox: exactly one bounded channel per Engine, capacity
`SimIngressCapacity = 256` commands, constructed in `NewEngine` (no
lazy nil-channel path). No per-entity or per-command-type capacity.
The mailbox carries exactly four typed command kinds — generic add,
player add (T5c3a, frozen v0.3.43 in §9.5.1d), remove, move.
Gateway MUST NOT gain a generic `func(*Engine)` callback
command: arbitrary sim mutations can never be injected. Future M5+
typed gameplay commands may extend the internal command union.

Conceptual concurrent API (exact Go names may differ):

```go
EnqueueAddEntity(ctx context.Context, pos world.Vec3) (EntitySnapshot, error)
EnqueueAddPlayerEntity(ctx context.Context, characterID CharacterID, pos world.Vec3, vitals PlayerVitals, runtimeInputs PlayerVitalsRuntimeInputs) (EntitySnapshot, error)
EnqueueRemoveEntity(ctx context.Context, id EntityID) error
EnqueueMove(ctx context.Context, id EntityID, intent MoveIntent) (MoveDisposition, error)
```

`CurrentTick() uint32` remains direct concurrent observation and is
NOT routed through the mailbox.

Stable `errors.Is` errors (separate conditions, no string parsing):
`ErrSimIngressFull` (mailbox full at admission),
`ErrEngineNotRunning` (no Run owns the engine),
`ErrEngineAlreadyRunning` (second concurrent Run),
`ErrEngineStopped` (Run exited with the command still queued).

Run-state semantics: before Run owns the engine, `Enqueue*` returns
`ErrEngineNotRunning` with zero mutation. While one Run is active, a
second concurrent Run returns `ErrEngineAlreadyRunning` (no second
ticker owner). After Run exits, `Enqueue*` returns
`ErrEngineNotRunning`. A later sequential Run MAY start after the
previous one fully exited; no queued command survives into the new
generation.

Admission is immediate and bounded: a free slot publishes exactly one
command; a full mailbox returns `ErrSimIngressFull` immediately with
no command published, no sim mutation, and no `inputSeq` consumption.
If `ctx.Err() != nil` before publication, the call returns the
context error and publishes/mutates nothing — a cancelled caller is
never randomly admitted; the cancellation check before publication is
explicit and deterministic. Once admitted, the command is
authoritative: later caller cancellation does NOT retract it, and the
caller waits for that exact command's definitive result (mirroring
the outbound critical principle: abandon before publication,
complete-or-teardown after).

Each command owns exactly one buffered result channel of capacity 1
(or an equivalent bounded completion primitive): no goroutine per
command, no shared global waiter map, and the sim owner never blocks
because a caller stopped reading. When Run exits it marks the engine
non-running and fails every queued-but-not-executed command with
`ErrEngineStopped` — no waiter stays parked. Already-executing
owner-local work completes normally before Run exits that iteration.

Tick priority: ingress MUST NOT starve fixed-step ticks. Before
blocking for another command, Run checks whether a ticker pulse is
already ready; a ready tick wins before another queued command (e.g.
`select` ticker-ready first, then `select` ctx/ticker/command). When
a tick is already ready, the loop cannot drain an arbitrary backlog
of commands first. No command-burst catch-up replaces ticks. Run
executes one command to completion on the sim owner goroutine, then
returns to scheduling — no internal command worker, no parallel
execution.

Execution delegates to the SAME existing semantics: move commands
call `SubmitMove`, generic add commands call `AddEntity`,
player-add commands call `AddPlayerEntity`, remove commands
call `RemoveEntity`. No duplicate movement/registry implementation
lives in ingress code. `EnqueueMove` only updates pending control;
positions still change only during `Step`. T5b1 adds no Prometheus
metric for command depth.

Only command admission/run-state coordination may lock across
goroutines (a short ingress/run-state mutex is allowed). That lock
MUST NOT become a broad mutex around `Step`/`SubmitMove`/entity
state: mutable sim remains single-owner.

### 5.3 Authoritative movement semantics (frozen, v0.3.15)

M4-T2 owns `102` movement SEMANTICS: movement intent ordering,
fixed-step integration, walk/run selection, yaw/held-direction
interpretation, collision resolution, reconciliation anchor generation,
the movement anomaly tripwire, and 205-COMPATIBLE sim movement output.

M4-T2 does NOT yet own real gateway → Engine wiring, character DB ID
→ EntityID binding, session-local NetEntityID allocation, `205`
binary transmission, AOI subscription/fanout, movement outbound
throttling, per-character inbound rate limiting, or presence. Those
runtime gateway-facing concerns belong to M4-T5b1 (owner-mailbox
ingress, 102 routing, rate enforcement, staged lifecycle) and M4-T5b2
(AOI fanout, heartbeat runtime): M4-T2 owns authoritative move
semantics; M4-T5b1 wires decoded gateway intents into sim; M4-T5b2
fans `205` updates to session-local NetEntityIDs/AOI.

#### 5.3.1 Wire independence and the neutral serial32 home

- `internal/sim` MUST NOT use `proto.Move`, `proto.EntityMove`, or
  `proto.Position` as runtime domain types. The gateway layer later
  translates `proto.Move → sim.MoveIntent` and
  `sim.MovementUpdate → proto.EntityMove`. This preserves
  `sim EntityID != session NetEntityID` and
  `world.Vec3 meters != proto.Position millimeters`.
- M4 needs the exact already-frozen modulo-2³² serial ordering
  (RFC 1982 style) without sim importing the wire protocol package
  merely to compare serials. The ONE canonical implementation lives
  in the neutral package `internal/serial32`:

```go
After(a, b uint32) bool
Before(a, b uint32) bool
```

  with `After(a,b)` true iff `(a - b) mod 2^32` is nonzero and
  `< 2^31`, and `Before(a,b) = After(b,a)`. Equality is false in
  both directions; the exact half-range (`2^31` apart) is false in
  both directions. `proto.Serial32After` / `proto.Serial32Before`
  remain source-compatible thin delegates to `serial32` with
  unchanged names and behavior. Sim MUST NOT implement a rival
  comparator. No protocol behavior changes.

#### 5.3.2 Held directions and yaw

- `heldDirs` lower four bits (matching the `102` bitmask):

```text
bit 0 = Forward
bit 1 = Backward
bit 2 = Left / strafe-left
bit 3 = Right / strafe-right
```

- Bits `4..7` are reserved for additive future use. M4-T2 ignores
  those reserved bits for movement semantics; it does NOT reject the
  whole intent merely because a reserved high bit is set.
- Opposing directions cancel: Forward + Backward cancels the
  longitudinal component; Left + Right cancels the lateral
  component. `Forward|Backward` yields no forward/back motion,
  `Left|Right` yields no lateral motion, all four yield a zero
  movement vector. Yaw still updates.
- Diagonal normalization: when exactly one longitudinal and one
  lateral component remain, the local XZ vector is normalized to
  length 1, so `forward+right` does NOT move at `sqrt(2) × speed`.
  Maximum horizontal speed is invariant in every direction.
- Yaw uses the 12-bit domain `0..4095` (`4096` units = one full
  turn) with the Godot-friendly XZ convention:

```text
yaw 0       -> forward -Z
yaw 1024    -> forward +X
yaw 2048    -> forward +Z
yaw 3072    -> forward -X
```

- Positive yaw turns clockwise when viewed from +Y. Mathematically:

```text
theta = yaw * 2π / 4096

forward = { X = sin(theta), Z = -cos(theta) }
right   = { X = cos(theta), Z = sin(theta)  }
```

- Y never changes from walking/running.
- Every newly processed movement input updates authoritative yaw
  even when `heldDirs` resolves to zero, collision prevents
  translation, run is denied, or handoff is required. Facing and
  translation are independent.
- The binary codec already enforces the wire angle range, but the
  sim-domain API MUST reject `Yaw > 4095` when invoked directly,
  returning a stable movement-domain error rather than silently
  modulo-wrapping arbitrary values.

#### 5.3.3 Walk/run speeds and the run gate

- Wire `runFlag` remains raw `u8`. Movement semantics: `0` means
  walk requested, nonzero means run requested (tolerating additive
  future flag bits without a protocol break).
- Exact horizontal target speeds: walk `3.5 m/s`, run `7.0 m/s`.
  At 20 Hz that is `0.175 m` / `0.350 m` per tick; at another
  configured TickHz, `distance = speedMetersPerSecond * fixed
  dtSeconds` — never wall-clock elapsed time.
- The existing `205` `u8 speed` wire semantic is frozen as
  decimeters per second: `0` = stopped/blocked, `35` = 3.5 m/s
  walk, `70` = 7.0 m/s run. This is a semantic clarification only:
  the `205` wire layout does NOT change and no `msg_version` bump
  occurs. M4-T2's internal movement update uses the same `u8`
  scale so M4-T5 does not invent a second conversion.
- M4-T2 does NOT implement the full vigor system. It introduces a
  narrow sim dependency, conceptually:

```go
type RunGate interface {
    CanRun(EntityID) bool
}
```

- Rules: `runFlag == 0` walks; `runFlag != 0` with `CanRun ==
  true` runs; `runFlag != 0` with `CanRun == false` falls back to
  WALK. The move is not rejected, movement is not stopped, and no
  vigor is mutated. The existing normative condition (run requires
  vigor ≥ 10) stands; a later vitals task supplies that real
  decision behind the gate. No HP/mana/vigor fields are added
  merely to implement movement.

#### 5.3.4 MoveIntent, sequencing, and sample-tick sanity

- Sim-domain movement control, conceptually:

```go
type MoveIntent struct {
    InputSeq   uint32
    HeldDirs   uint8
    RunFlag    uint8
    Yaw        uint16
    SampleTick uint32
}
```

  `SampleTick` comes from the C→S protocol header tick; the
  protocol Header itself never enters sim.
- The sim-owner API, conceptually
  `SubmitMove(entityID, intent) (MoveDisposition, error)`,
  queues/replaces authoritative movement CONTROL state. It does
  NOT immediately integrate position; positions change only on
  `Step`. The disposition is at least
  accepted/duplicate/stale; duplicate/stale are ordinary no-op
  results, not errors.
- First input: for an entity with no previously accepted movement
  input, ANY `u32` inputSeq is accepted, including `0` and
  `MaxUint32`. Zero is not a "no input ever" sentinel; an
  explicit boolean tracks that state.
- Subsequent inputs use only canonical `serial32` arithmetic
  against the newest ACCEPTED sequence: same value is duplicate,
  serially-before is stale, serially-after is accepted. Two
  unequal values exactly `2^31` apart are serially ambiguous and
  rejected with a stable movement-domain error — never randomly
  classified as stale.
- Movement inputs describe current held control state, not
  incremental deltas, so multiple accepted inputs before the next
  sim tick coalesce: `10 → 11 → 12` accepted in sequence leaves
  pending control `12` only; the next Step processes control `12`
  and `lastProcessedInputSeq` becomes `12`, letting the client
  discard/reconcile everything through 12 without replaying
  intermediate held-state snapshots that never reached a tick.
  Ordering of a later Submit compares against the newest accepted
  value even before Step processes it.
- Active control persists: once processed, `heldDirs`, run
  request, and yaw remain the entity's active movement control
  until a newer accepted input is processed — so one `102` input
  (capped at ≤10 Hz) can drive multiple 20 Hz sim ticks.
- A newly processed input whose direction mask resolves to zero
  stops translation, sets speed 0, updates yaw, and advances
  `lastProcessedInputSeq`; that step still emits a reconciliation
  movement update because the processed anchor/control changed.
- `lastProcessedInputSeq` is updated when the sim Step actually
  consumes the pending newest input, NOT when SubmitMove merely
  accepts it, and stays unchanged across later ticks that
  continue the same held control. Because `inputSeq = 0` is
  legal, `hasProcessedInput` is tracked separately; a first
  processed input of sequence 0 yields the wire-valid anchor 0
  without reserving sequence zero.
- C→S sample-tick sanity (the framing spec's "more than 5 seconds
  in the future" rule) is implemented here in the movement
  domain. At TickHz H, `maxFutureTicks = 5 * H`:
  `sampleTick == currentTick + maxFutureTicks` is accepted, while
  a sample tick serially after current by more is rejected with
  `ErrFutureInputTick` (exact name flexible). `uint32` wrap is
  handled; past sample ticks stay acceptable for MVP (no
  lag-compensation rewind — the 2-second history ring is retained
  for later use); a sample tick exactly `2^31` away is ambiguous
  and rejected as invalid.
- Validation (entity existence, yaw validity, sample-tick sanity,
  serial InputSeq classification) is deterministic: a
  malformed/future-tick request mutates nothing — no pending
  input, active control, accepted/processed sequence, position,
  or yaw change.

#### 5.3.5 CollisionWorld seam and volume flags

- M4-T2 owns the minimal consumer-defined interface,
  conceptually:

```go
type CollisionWorld interface {
    SolidAt(world.Vec3) bool
    VolumeFlagsAt(world.Vec3) world.VolumeFlags
}
```

  No richer terrain API, no world loader. The richer future
  `WorldSource` MUST implement/embed/satisfy this minimal
  collision/volume query seam; M10 MUST NOT replace movement
  with a second collision abstraction.
- `internal/world` gains the opaque base type
  `type VolumeFlags uint32` with `const VolumeNone VolumeFlags =
  0`. T2 assigns no gameplay flag bit numbers (safe-zone, no-PK,
  sanctuary, interior semantics belong to later content/gameplay
  work); T2 merely preserves/samples the opaque bitset.
- `SolidAt` / `VolumeFlagsAt` are hot-path in-memory simulation
  queries: no network/PG I/O, no transient persistence errors.
  World loading failures happen before the sim is made ready.
- Normal walking/running computes X/Z translation only; Y is
  unchanged exactly. No gravity, jump, stairs, step-up, falling,
  or flying in T2.

#### 5.3.6 Integration, collision substeps, and cell staging

- Point-sampling tunneling is prevented by the fixed ceiling
  `MaxCollisionStepMeters = 0.25`. For intended displacement
  distance D: `substeps = max(1, ceil(D / 0.25))`,
  `subDelta = intendedDelta / substeps`, each substep testing
  the next candidate with `CollisionWorld.SolidAt`.
- From the authoritative position, each substep computes
  `candidate = current + subDelta`; on solid, movement stops,
  keeps the last non-solid position, marks blocked, sets final
  speed 0, and tests no later substeps. No sliding, no
  axis-separated resolution, no capsule sweep, no step-up, no
  bounce — intentionally minimal. Partial progress is retained:
  the final update carries the actual final authoritative
  position with `speed = 0`, `blocked = true`.
- M4-T3a still owns cell handoff. Before applying an intended
  movement step, if its intended final position belongs to
  another cell: do NOT transfer, do NOT partially creep toward
  the boundary in T2, leave X/Y/Z unchanged for that tick, mark
  the movement outcome HandoffRequired with `speed = 0`. Yaw and
  `lastProcessedInputSeq` still update normally. Per-tick
  ordering: compute the intended final position; if the
  destination cell differs, apply handoff-required staging with
  no collision traversal into the destination; else perform
  collision substeps within the current cell. While active
  controls point across a boundary, every tick holds position
  with `speed 0`, `handoffRequired true` — no silent teleport,
  no fake cross-cell ownership.
- Volume flags are sampled at entity insertion and after every
  movement-processing tick at the final authoritative position,
  stored as sim state. No gameplay behavior depends on them yet.

#### 5.3.7 Movement state, output, and Step order

- M4-T2 may extend the internal entity with ONLY movement-owned
  state such as yaw, speed, volumeFlags, active heldDirs/run
  request, hasAcceptedInput/lastAcceptedInputSeq, pending latest
  intent, and hasProcessedInput/lastProcessedInputSeq. No
  combat/vitals/inventory fields.
- `EntitySnapshot` may expose movement-owned authoritative
  `Yaw`, `Speed`, `VolumeFlags`, and `LastProcessedInputSeq`
  for later M4-T5/baseline inspection; pending-control
  internals stay private.
- The internal sim output (NOT `proto.EntityMove`),
  conceptually:

```go
type MovementUpdate struct {
    Tick                  uint32
    EntityID              EntityID
    Position              world.Vec3
    Yaw                   uint16
    Speed                 uint8
    LastProcessedInputSeq uint32
    Blocked               bool
    HandoffRequired       bool
    VolumeFlags           world.VolumeFlags
}
```

- Updates in one Step use canonical engine ordering (CellCoord
  X/Z, then EntityID ascending). An update emits when at least
  one holds: nonzero active movement vector, a new movement
  input processed this tick, authoritative position changed,
  collision blocked, or handoff required. A never-controlled
  stationary entity needs no 20 Hz movement update (its T1
  history sample still applies). Held movement may therefore
  emit at 20 Hz; M4-T5 later owns ≤10 Hz per-entity AOI fanout
  and state-lane coalescing — the authoritative simulation is
  never throttled to 10 Hz.
- With movement, one Step runs: tick++ → canonical cells →
  EntityID-sorted entities → consume newest pending movement
  input → update active yaw/control/processed anchor →
  integrate horizontal movement → collision / cross-cell staging
  → sample final volume flags → emit MovementUpdate if
  applicable → append final position-history sample. No gameplay
  runs after the history append.

#### 5.3.8 Sink, deps, and the anomaly tripwire

- The narrow non-blocking future-fanout seam, conceptually
  `MovementSink{ OnMovement(MovementUpdate) }` (or a function
  adapter), receives already-authoritative results: it cannot
  change position, approve run, resolve collision, or alter the
  anchor. Implementations MUST be non-blocking/bounded (M4-T5
  satisfies this via the existing non-blocking outbound state
  path); T2 tests use a synchronous bounded recorder, never
  per-session queues.
- `EngineDeps` extends with at least `Collision` and `RunGate`
  as required decisions (fail fast when missing); movement and
  anomaly observers MAY default to no-ops. `NewEngine` remains
  pure with no background movement goroutine.
- The narrow hook `MovementObserver{ MovementAnomaly(...) }`
  carries low-cardinality domain data (entity, tick, kind,
  expected/observed distance); no Prometheus, gateway, or
  session objects here.
- Anti-teleport clarification: opcode `102` carries NO client
  position, so direct client teleporting is impossible by
  protocol construction. The "speed/teleport anomaly"
  responsibility is a defensive authoritative-integration
  tripwire: the computed candidate must remain finite and its
  horizontal displacement may not exceed
  `selectedSpeed * fixedDT + epsilon` (epsilon `1e-9` m for
  floating arithmetic only — NOT 0.5 m gameplay slack). On
  violation the engine corrects to the pre-step position with
  `speed = 0` and reports through the observer. Ordinary
  collision blocks, handoff staging, and run-gate denials are
  authoritative corrections, never anomaly events. The 0.5 m
  rule stays client-side: the client compares its prediction
  against `205` and rewinds/reapplies; the server only supplies
  authoritative position/yaw/speed/`lastProcessedInputSeq`.
- Internal movement output carries `EntityID uint64`, never a
  session-local `NetEntityID u32` (no truncation/cast); M4-T5
  maps per-session handles and zeroes the anchor for non-owner
  viewers while the owner's `205` carries the real anchor.

### 5.4 Cell ownership and entity handoff (frozen, v0.3.16)

This section refines §5.1 for M4-T3a: per-entity cell ownership
generations, deterministic movement-triggered handoff, and bounded
migration-intent routing. It adds no cross-cell operations, no PG
work, and no gateway wiring.

M4-T3a owns ONLY: per-entity cell ownership generation, resident vs
migrating ownership state, movement-triggered cross-cell handoff,
deterministic handoff tick semantics, source quiescence, destination
installation, bounded movement-intent queue during migration,
generation validation/idempotent handoff delivery, and
handoff race/determinism tests.

M4-T3a does NOT own: cross-cell opID generation, cross-cell
damage/trade operations, generic opID dedupe caches, post-commit PG
reconciliation, the snapshot saver, gateway opcode-102 production
wiring, NetEntityID mapping, AOI, presence, outbound 204/205/206
fanout, or inbound token buckets. Ownership remains: M4-T3b →
opID/dedupe/retry infrastructure; M4-T3c → post-commit durable
reconciliation; M4-T4 → saver; M4-T5 → real gateway/AOI/rate-limit
integration.

At M4-T3a the only implemented sim gameplay intent is `MoveIntent`,
so T3a implements migration queue/routing semantics for movement;
future gameplay tasks MUST reuse the same ownership/migration
concept rather than inventing a second handoff mechanism. No fake
Attack/Trade implementations exist merely to make the queue
"generic". M4-T3a does NOT send wire `202` itself: §5.1's "sender
receives `202 error{retry}` on migration-queue saturation" becomes
the domain result `ErrMigrationQueueFull`, which M4-T5 later maps to
`proto.ErrorCodeRetry`. T3a imports neither `internal/proto` nor
`internal/gateway` for this.

#### 5.4.1 Ownership identity

Every resident entity carries an ownership reference,
conceptually:

```go
type OwnerRef struct {
    Cell       world.CellCoord
    Generation uint64
}
```

Rules: Generation 0 is reserved/invalid; a new entity starts at
Generation 1; each successful cell handoff increments Generation
exactly once; the EntityID never changes; generation never
decreases and never wraps to 0. The pair `{Cell, Generation}` is
the ownership epoch. The immutable inspection snapshot exposes the
current ownership generation alongside the existing `Cell`; no
mutable ownership pointer escapes.

If an entity at `Generation == math.MaxUint64` would need another
handoff: do NOT wrap, transfer, change cell, or create destination
membership. A stable internal `ErrOwnershipGenerationExhausted`
(or equivalent) results; for movement processing, yaw and a newly
processed reconciliation anchor may advance while translation
holds at the source position with `speed = 0` and
`HandoffRequired = true`. This practically-unreachable internal
exhaustion is NOT migration queue saturation and MUST NOT become
`202 retry`.

#### 5.4.2 Resident vs migrating states

A live entity is conceptually `RESIDENT` or `MIGRATING`. At normal
tick boundaries in the local MVP all healthy live entities are
`RESIDENT`. `MIGRATING` is the explicit handoff state between
source quiescence and destination installation: the old source
`OwnerRef` remains the logical authoritative owner but is QUIESCED
and performs no further gameplay mutation; the destination accepts
no entity gameplay yet; new movement intents go to the bounded
migration queue. There is never a moment where both source and
destination mutate the entity.

Because all cells live in one process, begin-migration and
destination install normally occur within the same simulation Step
— but they MUST be distinct internal operations/state so tests
can prove source quiescence, mid-migration intent routing,
generation validation, queue saturation behavior, and destination
install. Migration MUST NOT be faked by merely assigning
`entity.cell = dest` inside movement.

#### 5.4.3 Tick-start worklist and at-most-once processing

At the start of every Step, after incrementing the tick, the
engine captures the resident entity worklist in canonical order
(CellCoord X ascending, then Z ascending, then EntityID
ascending), each item retaining enough ownership identity to
prove it still names the same resident epoch when processed
(conceptually EntityID + source CellCoord + source Generation).
The worklist is ownership identity/order only, never copied
entity state.

An entity in the tick-start worklist is processed AT MOST ONCE
per tick: migrating into a later-sorting (or earlier-sorting)
cell grants no second processing; a newly installed destination
entity becomes eligible for normal cell processing on the NEXT
tick only. Before processing an item the engine verifies it is
still resident under the expected cell and generation; a
legitimately removed/migrated item is skipped, never resurrected.

#### 5.4.4 Collision-aware handoff flow

v0.3.15's handoff-before-collision staging was temporary and is
superseded: T3a computes the intended displacement, performs the
normal deterministic `0.25 m` collision substeps ACROSS the path
(the source owner MAY query `CollisionWorld` for candidates past
the boundary — world query data, not mutable neighbor-entity
state — but MUST NOT mutate the destination's entity collection
except through handoff install), obtains the ACTUAL final
authoritative position, and routes on
`CellForPosition(actualFinal)`: same cell stays resident with no
generation change; a different cell hands off to that computed
cell (never a hard-coded ±1 neighbor, so diagonal corner
crossings into `X±1, Z±1` and future portal/admin remaps work).

Collision before the boundary yields the normal blocked result
with no migration and unchanged generation. Collision after
crossing retains the last-free position and, when that position
is destination-side, hands off with `speed = 0`, `Blocked =
true`. Collision never forces rollback to the source merely
because blocking happened after crossing.

Begin-handoff preconditions (entity resident, resident cell and
generation match the expected source, destination differs,
destination position valid, next generation representable and
nonzero) mutate nothing on failure. All source-owned gameplay
calculation for the tick (pending-input consumption,
yaw/control/anchor update, run-gate decision,
movement/collision/final-position calculation) completes BEFORE
the handover point; afterwards only destination-owned
installation/finalization mutates the entity.

#### 5.4.5 Handoff record, install, and idempotence

The internal handoff/migration record carries at minimum the
`EntityID`, the From/To `OwnerRef`s, and the migrating
entity/state — never database IDs, NetEntityIDs, session IDs, or
proto messages. Handoff preserves EntityID,
position-history ring (transferred, never recreated: no gap, no
loss, no ABA), yaw, speed, volume flags, active heldDirs/run
request, accepted/processed sequence state, any pending
intent, and the recent-opID dedupe cache (§5.5). Nothing resets
merely because a cell changed.

Destination installation atomically, under the one sim writer:
remove source resident membership / quiesced migration
ownership, lazily create the destination active cell, install the
same EntityID exactly once, set destination Cell and Generation
`G+1` (exactly one increment per successful handoff; one
authoritative increment site, never begin+install double bumps),
update locator/route, preserve all gameplay state, restore the
resident route, drop the migration record, and remove an emptied
source cell. EntityCount is unchanged; the same EntityID is never
resident in both cell maps at once.

Installation validates the ownership token (From `G` → To
`G+1` against the same migration; wrong source/destination,
wrong EntityID, or generation gap is a stable `errors.Is`
ownership invariant error, never a silent repair). A duplicate
delivery of an already-installed transfer inserts nothing,
bumps nothing, resets nothing, and replays no queue (ownership
generation suffices — no T3b opID). A stale (older-generation)
delivery mutates nothing and never rolls ownership backwards; a
future-generation gap is an invariant error.

#### 5.4.6 Healthy movement output and history

A successful cross-cell transfer reports the final destination
position, the actual final movement speed (or 0 when collision
blocked), the actual collision outcome, and
`HandoffRequired = false` — that marker now means only a
handoff that could NOT be performed (e.g. generation
exhaustion/internal inability), and stays an internal field,
never a wire field. Destination volume state is
`VolumeFlagsAt(final destination position)`; snapshot, update,
and history-final state agree on the same final position/flags.

Tick-N crossing appends exactly ONE `PositionSample` for tick N
holding the final destination position — never the source
position, the boundary point, or two samples. Held movement
continues without pause: tick N crosses one full normal
distance, tick N+1 moves another full normal distance in the
destination (no pause ticks, no same-tick double movement).

The manual `SetPosition` API stays same-cell-only:
cross-cell `SetPosition` still returns
`ErrCellHandoffRequired` with zero mutation. Movement handoff
uses its dedicated ownership path; portal/admin remaps belong
later.

#### 5.4.7 Bounded migration MoveIntent queue

Each migrating entity owns a true bounded FIFO movement queue
with `MigrationMoveQueueCapacity = 64` — generous against the
≤10 Hz input rate and the normally sub-tick local window, with
no unbounded growth, no external broker, no goroutine.

Resident `SubmitMove` behavior is byte-for-byte v0.3.15
(yaw/sample-tick validation, first-seq-any, dup/stale, RFC1982
ambiguity, newest-accepted tracking, pending coalescing).
While migrating, intents do NOT touch active control, the
processed anchor, or the quiesced source; they route into the
migration queue after stateless validation (`Yaw <= 4095`,
sample-tick sanity vs the current sim tick — invalid movement
never consumes queue capacity). Migration routing keeps its own
sequence frontier seeded from the entity's existing accepted
state: duplicates return `MoveDuplicate`, stale return
`MoveStale`, half-range gaps return `ErrAmbiguousInputSeq`,
and only newer accepted intents queue — without yet mutating
`lastAcceptedInputSeq`, pending, active controls, or the
processed anchor.

A valid/newer intent arriving at a full 64-entry queue returns
`ErrMigrationQueueFull` with ZERO mutation (no append, no
frontier advance, no InputSeq consumption, queued content
untouched), so the same InputSeq stays retryable once capacity
frees or the handoff completes. Only this saturation maps (in
M4-T5) to `202 error{retry}` — never mere migrating status,
generation changes, or completed handoffs.

After destination installation the queue drains FIFO through
the SAME resident sequencing/coalescing semantics (never a
manual final-payload copy): queued `10, 11, 12` leaves
`lastAcceptedInputSeq == 12` with pending `12` while the
processed anchor stays at the crossing tick's value; the queued
newest control is processed on the NEXT simulation tick, never
as same-tick second movement. Queueing/draining alone never
touches position history.

T3a adds no generic opID dedupe, no PG involvement, no
per-cell goroutines/actors/buses, and no mutex-protected
concurrent `Step`/`SubmitMove` claims: the single-sim-writer
model stands, and M4-T5 owns real ingress serialization. The
ownership seam is shaped so future transport can replace local
delivery without changing gameplay rules.

### 5.5 Cross-cell operation delivery and deduplication (frozen, v0.3.17)

This section freezes M4-T3b cross-cell operation infrastructure:
the opaque `OpID` domain, its deterministic Snowflake-style
generator, owner-addressed routing metadata, the retry-safe
delivery contract, receiver-side apply-once semantics, the bounded
recent-`OpID` cache, handoff preservation of dedupe state, and a
test-only synthetic aggregate proof.

M4-T3b owns ONLY: the opaque `OpID` domain, the
deterministic/testable `OpID` generator, target ownership routing
metadata, the retry-safe delivery contract, the receiver-side
exactly-once application guard, the bounded recent-`OpID` cache,
handoff preservation of dedupe state, and the synthetic aggregate
proof.

M4-T3b does NOT own: real damage, combat formulas, trade, give,
inventory transfer, the PG transaction, post-commit reload,
gateway behavior, wire messages, AOI, presence, or the saver.
Ownership remains: M4-T3c → post-commit durable reconciliation;
M4-T4 → saver; M4-T5 → real gateway/AOI/rate-limit integration;
M5 → combat; M8 → real trade.

Synthetic means synthetic: T3b MUST NOT implement fake
production trade/combat semantics. Tests prove delivery with a
test-only synthetic aggregate (for example a deterministic
integer/counter mutation: one op, multiple deliveries, exactly
one mutation). Production infrastructure stays domain-neutral.

#### 5.5.1 OpID domain

The cross-cell operation identity is an opaque domain,
conceptually:

```go
type OpID uint64
```

Rules: `0` is invalid/reserved; one generator never reuses an
ID; an `OpID` is NOT a PostgreSQL ID, NOT an `EntityID`, NOT a
session-local NetEntityID, and NOT a protocol sequence. There is
no numeric relationship between those domains.

#### 5.5.2 Exact Snowflake-style layout

The 64-bit layout is frozen as:

```text
[ 41-bit timestamp-ms delta ][ 10-bit worker ][ 12-bit sequence ]
```

The high bit remains zero. Constants: timestamp bits `41`,
worker bits `10`, sequence bits `12`; max worker `1023`; max
sequence `4095`. Packing is:

```text
id = (timestampDelta << 22) | (workerID << 12) | sequence
```

#### 5.5.3 Custom epoch

The custom epoch is frozen as `2026-01-01T00:00:00.000Z`. The
timestamp portion is `unixMillis(now) - unixMillis(epoch)`. The
usable 41-bit window is roughly 69 years.

#### 5.5.4 Worker IDs

Worker `0` is reserved/invalid; valid workers are `1..1023`.
This guarantees generated `OpID` 0 is impossible even at the
exact epoch with sequence zero. No random worker ID, no hostname
hashing. Later executable/deployment configuration chooses a
worker ID; the T3b constructor receives it explicitly.

#### 5.5.5 Generator clock seam

The generator uses an injected millisecond clock, conceptually:

```go
type OpIDNow func() int64
```

returning Unix milliseconds (exact type may differ). No hidden
`time.Now()` in generator tests. A production helper may wrap
`time.Now().UnixMilli()`, but no `cmd/serve` wiring happens yet.

#### 5.5.6 Sequence behavior and exhaustion

For a new millisecond `sequence = 0`; each additional ID in the
SAME millisecond increments the sequence, up to `4095` — thus up
to 4096 IDs per worker per millisecond. The 4097th requested ID
in the same millisecond returns a stable
`ErrOpIDSequenceExhausted` error with zero generator-state
corruption. The generator does NOT sleep, busy-spin, wait for
the clock, wrap the sequence, or borrow a future timestamp; the
caller may retry once time advances. This keeps tests and sim
ownership deterministic.

#### 5.5.7 Clock regression

If observed milliseconds move backward below the last emitted
timestamp, generation returns a stable
`ErrOpIDClockRegression` error: no ID is emitted, no state rolls
back. Once the clock catches up to the last timestamp or
advances, generation may resume safely.

#### 5.5.8 Timestamp validity

Before the custom epoch the generator returns a stable
`ErrOpIDTimeBeforeEpoch` error; beyond the 41-bit representable
delta it returns a stable `ErrOpIDTimestampExhausted` error. No
truncation, no wrap.

#### 5.5.9 Generator concurrency model

T3b keeps the current sim architecture: one owning writer per
generator. No generator mutex is required. One generator
instance is NOT claimed safe for arbitrary concurrent callers;
future workers each use their own worker ID/generator.

#### 5.5.10 OpID ordering

Generated IDs are roughly sortable by timestamp, worker, and
sequence, but gameplay correctness MUST NOT depend on numeric
`OpID` ordering. `OpID` means identity/idempotence, not causal
order.

#### 5.5.11 Cross-cell envelope

The minimal routing metadata is frozen conceptually as:

```go
type CrossCellOp struct {
    ID          OpID
    Target      EntityID
    TargetOwner OwnerRef
}
```

No production payload or operation kind is required yet; the
synthetic test supplies its apply behavior separately. A sender
makes its routing decision against a committed ownership
snapshot, so the envelope names both the target `EntityID` and
its expected `TargetOwner {Cell, Generation}`. A receiver MUST
NOT mutate an entity merely because the `EntityID` still exists
if ownership no longer matches.

#### 5.5.12 Delivery ownership gate

Before apply, the target must be RESIDENT and its current
`OwnerRef` must exactly equal the envelope's `TargetOwner`;
otherwise no mutation occurs:

- Target currently MIGRATING and op not already known-applied: a
  stable retryable `ErrCrossCellTargetMigrating` domain error
  (or equivalent). No apply, no dedupe insertion. The caller
  retries the SAME `OpID` later. No wire `202`.
- Target resident but current owner differs from the envelope's
  `TargetOwner`: a stable `ErrCrossCellStaleRoute` domain error
  (or equivalent). No mutation. The caller refreshes the current
  `OwnerRef` and retries the SAME `OpID`; it does NOT allocate a
  replacement `OpID`.
- Unknown/removed `EntityID`: `ErrEntityNotFound`. No dedupe
  record. This is not silently converted into route-stale.
- Invalid `OpID` (`OpID(0)`): a stable `ErrInvalidOpID` error.
  No mutation, no cache insertion.

#### 5.5.13 Receiver-side exactly-once primitive

Production sim exposes one internal apply-once primitive,
conceptually:

```go
deliverCrossCellOp(
    op CrossCellOp,
    apply func(*entity) error,
) (OpDisposition, error)
```

Exact signature/name may differ; it remains internal to sim if
appropriate. For an ownership-matching resident target the
ordering is binding:

```text
1. validate OpID
2. check recent-op cache
3. if seen -> duplicate, apply not called
4. invoke apply
5. only after successful apply -> record OpID
6. return applied
```

If `apply` returns an error, the `OpID` MUST NOT enter the
dedupe cache; a retry with the SAME envelope/`OpID` may invoke
apply again, and the infrastructure does not invent a new ID.
Because T3b is in-memory infrastructure, the supplied apply
function must obey: on error, no partial authoritative mutation
— future real sim operations validate first and make an
in-memory mutation that cannot subsequently fail. T3c separately
handles durable PG commit/reconciliation; T3b does not roll back
arbitrary partially-mutating callbacks.

Lost acknowledgement: if apply succeeds, dedupe records the
`OpID`, and the sender fails to observe success and retries the
same envelope, the retry is a duplicate and apply is not called
again. This is the core exactly-once receiver property.

Dispositions are at least `Applied` and `Duplicate`; a normal
duplicate is not an error. Route/migrating/invalid/apply
failures remain errors.

#### 5.5.14 No automatic background retry scheduler

T3b's `retry` contract means retry by resubmitting the exact same
`CrossCellOp` with the same `OpID` after a transient apply
failure, target migration completion, route refresh, or
transport/lost-ack uncertainty. T3b does NOT add a retry
goroutine, timer wheel, exponential backoff, external bus, or
persistent outbox. Future sharding transport may schedule
retries while preserving this exact identity contract.

#### 5.5.15 Bounded recent-op cache

Each entity that receives cross-cell operations owns a bounded
recent-op cache with `RecentOpIDCapacity = 256`. No unbounded
set. The cache tracks the most recent 256 SUCCESSFULLY APPLIED
distinct `OpID`s for that entity. Duplicate delivery does not
reorder the cache and does not insert a second entry; failed
applies do not enter it. Implementation uses O(1) membership
with bounded FIFO/ring eviction (no full linear scan per
cross-cell operation); lazy initialization is preferred so
entities that never receive cross-cell operations do not
allocate a 256-entry structure, and steady-state operation does
not grow without bound after initialization/fill.

This bounded cache covers the internal retry, lost
acknowledgement, handoff, and short transport redelivery window
only — not permanent event sourcing. Once an `OpID` has aged out
of the bounded recent cache, T3b no longer promises indefinite
replay suppression, and internal transports MUST NOT retain
retry deliveries indefinitely. The ledger remains audit/durable
facts but is NOT an event-sourced replay log; cross-cell op
dedupe is ephemeral sim safety, and a restart restores
materialized PG state rather than rebuilding an infinite
cross-cell op history.

#### 5.5.16 Handoff interplay

The entity's recent-op cache is part of handoff-owned state.
Because T3a transfers the same entity object locally, the cache
transfers automatically with that entity — it is not reset, and
the handoff contract (§5.4.5) lists recent op dedupe state among
preserved state. When T3a's local handoff is someday serialized
across workers, the recent-op cache (or semantically equivalent
dedupe state) MUST travel in the handoff payload, preserving
duplicate suppression across ownership transfer.

Required semantics:

```text
op X applied in cell A
entity hands off A -> B
same op X redelivered with stale owner A
    -> route stale, no apply
sender refreshes owner B, retries SAME OpID X
    -> Duplicate, no second mutation
```

If op X has NOT yet applied and the target is MIGRATING, the
delivery fails with the migrating error (no apply, no cache
insert); after handoff completes the sender refreshes the owner
and retries the SAME `OpID`, which applies exactly once.

The synthetic aggregate operation targets an entity, so T3b
instantiates the bounded cache per entity; the cache type should
be reusable by future cell-scoped receivers, but no unused
per-cell cache is created before a real cell-scoped operation
exists. Ownership-generation duplicate handoff delivery and
cross-cell `OpID` duplicate operation delivery stay distinct:
T3a handoff idempotence remains generation-based; T3b operation
idempotence is `OpID`-based.

#### 5.5.17 Synthetic aggregate proof

Tests use a synthetic mutable aggregate (for example `value
int64` plus an apply-call count) associated with the target
`EntityID`; a synthetic operation conceptually performs `value
+= delta`. Production entities gain NO fake synthetic-value
field, and no production `SyntheticDamage` / `SyntheticTrade` /
`SyntheticCounter` types are necessary unless they live
exclusively in `_test.go`. Production infrastructure remains
reusable; because no real cross-cell gameplay operation exists
yet, T3b invents no operation-kind registry (`OpKindDamage`,
`OpKindTrade`, and the like arrive with their owning tasks).

The synthetic sender/coordinator obtains the target `OwnerRef`
and a fresh `OpID`, then creates a `CrossCellOp`; it never
obtains a mutable neighbor entity pointer, and the receiver-owned
delivery primitive performs the authoritative mutation. This
preserves: the coordinator cell NEVER mutates the neighbor
directly. No API such as `GetMutableEntityInOtherCell(...)` is
added, and `*entity` is not exported; all mutation goes through
the owner-side apply primitive. The infrastructure need not
artificially reject an operation whose source and target happen
to resolve to the same process/cell — T3b proves receiver
idempotence, while later coordinator rules decide when a
cross-cell envelope is necessary.

#### 5.5.18 Removal, history, and timing

Removing an entity discards its recent-op cache with the entity;
a newly allocated `EntityID` begins with an empty cache, and
`EntityID` is never reused, so no ABA collision with old `OpID`s
occurs. Cross-cell dedupe operations that do not alter position
do not append position history by themselves — history remains
Step-owned. A synthetic operation may be delivered synchronously
between Steps in tests; T3b invents no separate operation tick
queue, and the exactly-once primitive itself is independent of
that scheduling decision (future gameplay systems may route
intents into their owner-step phase as needed).

#### 5.5.19 Generator properties

Receiver dedupe treats `OpID` as opaque equality identity: it
does not rely on unpacking timestamp/worker/sequence from an
`OpID`. `serial32` arithmetic is NOT used for `OpID` (no wrap
semantics; generator exhaustion/error is explicit), and clock
regression or sequence exhaustion must never cause duplicate
IDs — after an error and valid forward time, generation resumes
from safe state. Same timestamp and sequence on different
workers must produce different IDs (no collision). A test-only
or production inspection helper may unpack `OpID` fields for
tests, but gameplay never depends on unpacked
timestamp/worker/sequence. The generator uses time plus the
explicit worker plus a counter only: no RNG (it does not consume
engine RNG), no sleeps, no busy waits, no goroutines. Two
generators with the same worker and the same explicit time
script produce byte-for-byte identical ID sequences; a different
worker produces different IDs.

### 5.6 Post-commit durable reconciliation (frozen, v0.3.18)

This section freezes M4-T3c post-commit reconciliation: the
fencing that marks in-memory aggregates stale after their PG
transaction commits but before their in-memory commit
notifications are confirmed, the persisted-revision tracking
that detects dropped notifications, and the mandatory staged
PG reload before the aggregate's next mutation.

M4-T3c owns ONLY: post-PG-commit reconciliation fencing,
per-in-memory-aggregate persisted revision tracking,
commit-notification application ordering, dropped-notification
detection state, mandatory PG reload before the next mutation,
reload failure behavior, revision-gap handling, integration with
T3b same-OpID delivery semantics, the synthetic unit proof, and
the real PG18 reconciliation proof.

M4-T3c does NOT own: real trade, give, bank gameplay,
inventory transfer gameplay, combat, death, new persistence
schema, the snapshot saver, dirty queues, periodic saves,
gateway, AOI, presence, rate limits, wire messages, background
retry, or an external bus. Ownership remains: M4-T4 → snapshot
saver / periodic persistence; M4-T5 → gateway/AOI/runtime
ingress; M8 → real trade/bank/vault gameplay transactions.

#### 5.6.1 PG remains authoritative

D7 / §8.1 stand sharpened: PG materialized state is the
recovery source of truth; the ledger is audit only.
Post-commit reconciliation MUST reload materialized aggregate
rows from PG, and MUST NOT replay ledger rows, replay old
operation notifications as an event log, guess the missing
mutation, or reverse the PG commit.

A critical operation executes validate, then a PG transaction
commit, then in-memory commit notification delivery — and step
2 and step 3 cannot be one atomic distributed operation. A PG
commit success combined with a missing/dropped/failed
notification must therefore leave an explicit in-memory
condition saying the aggregate may be stale relative to PG, and
the owning sim state MUST NOT accept another mutation for that
aggregate until it has reconciled. There is no
PG-transaction-plus-in-memory-notification pseudo-transaction:
the PG transaction is never held open while waiting for a cell
callback, channel delivery, or future acknowledgement. Correct
recovery is commit PG, mark the reconciliation requirement,
attempt notifications, and reload PG when required.

#### 5.6.2 Reconciliation state

The sim-domain reconciliation state is small and reusable,
conceptually:

```go
type ReconcileState struct {
    knownRevision    int64
    pending          bool
    requiredRevision int64
}
```

Exact field visibility/names may differ. It is single-writer,
in-memory, and ephemeral: not persisted, not a ledger, and not
an OpID cache. No mutex is required; it is not arbitrarily
concurrent-safe.

`knownRevision` means the persisted aggregate revision that the
current in-memory aggregate contents are known to represent. It
is NOT the ownership generation, `EntityID`, `OpID`, tick, or
`inputSeq` — those domains remain completely separate and are
never compared against persisted revisions. Persisted root
revisions are `int64 >= 0` (newly persisted rows normally start
at `0`); a negative reconciliation revision is invalid and
returns a stable internal error, with no unsigned cast.

When a durable aggregate is initially loaded from PG, the
in-memory contents equal the loaded materialized snapshot with
`knownRevision` set to the persisted revision and `pending`
false. A known persisted aggregate revision is never
initialized to zero unless PG actually says zero, preserving
§8.1 restart semantics.

#### 5.6.3 Commit identity and fencing order

A successful critical PG transaction returns or otherwise makes
known the NEW persisted revision for every mutated aggregate
root — conceptually participant A → revision RA, participant B
→ revision RB, and so on. Different roots may carry different
revision numbers; no transaction-wide revision is assumed. The
durable multi-owner operation reuses the SAME T3b `OpID` for
its in-memory commit notifications: T3c invents no `CommitID`,
`TransactionID`, or `NotificationID` competing idempotence
domain. T3b `OpID` remains the operation identity; the
persisted root revision remains the recovery/version domain.

After the PG transaction successfully COMMITs, the fencing
order is binding: FIRST mark every affected live in-memory
aggregate as requiring at least its newly committed revision,
and ONLY AFTER ALL participant fences are installed attempt
any in-memory commit notifications. Notifying A before fencing
B is forbidden, because an intervening B mutation could observe
stale state. Under the current single sim writer, fencing all
participants is one deterministic synchronous phase. If the PG
transaction fails validation, fails CAS, fails SQL, rolls
back, or fails COMMIT, then there is NO reconciliation fence,
NO commit notification, and NO in-memory committed-state
update — the old in-memory state remains authoritative because
PG did not advance. If the entire process crashes after PG
commit but before the fence installs, restart recovery loads
PG materialized state and the stale-memory problem disappears
with the process; a surviving coordinator MUST fence
synchronously before returning control to gameplay. No outbox
is introduced for this MVP case.

The mark primitive, conceptually `MarkCommitted(revision
int64) error`, obeys: revision < 0 is an invalid-revision
error with zero mutation; revision <= knownRevision needs no
reconciliation (stale/already-observed mark); revision >
knownRevision sets `pending = true` with `requiredRevision =
max(requiredRevision, revision)`, so several committed
revisions marked before reload never lower the requirement
(known 5, then marks 6 and 7, leaves pending with required 7).
Marking changes reconciliation metadata only: no gameplay
fields, no in-memory persisted revision, no OpID dedupe, no
delta, no history touch.

#### 5.6.4 Commit notifications

A commit notification carries generic revision metadata,
conceptually:

```go
type DurableCommitNotice struct {
    ID       OpID
    Revision int64
}
```

The actual gameplay payload is owned by the future real
operation; T3c adds no production trade, inventory,
bank-transfer, or damage payload. The notification ID is
exactly the T3b operation's OpID: no replacement ID on
redelivery, after route refresh, or after reload.

Reconciliation does NOT replace T3b dedupe — the layers answer
different questions. T3b: did this in-memory operation OpID
already apply? T3c: does this in-memory durable aggregate
reflect at least the persisted PG revision required after
committed transactions? A bounded T3b recent-OpID hit does not
prove an unrelated newer durable revision was loaded, and a
durable revision does not replace OpID idempotence.

A commit notification may be applied as an incremental
in-memory update ONLY when `notice.Revision == knownRevision +
1` — this ordering is binding. For known 5 with required >= 6
and notice 6, the apply callback may execute, and only after
successful apply does `knownRevision` become 6; the fence
clears when `knownRevision >= requiredRevision`, otherwise it
remains pending for the later required revision. When
`notice.Revision <= knownRevision` the notice is a
stale/already-applied no-op: the payload is not applied again
(disposition at least `CommitNoticeApplied` /
`CommitNoticeStale`; a revision gap remains an error requiring
reload), with no state rollback — this covers especially a
notification arriving late AFTER a PG reload already brought
memory to that revision or beyond. When `notice.Revision >
knownRevision + 1`, the missed intermediate state cannot be
reconstructed incrementally: the apply callback is NOT
invoked, `requiredRevision >= notice.Revision` is
marked/retained, and a stable `ErrReconcileRequired` /
revision-gap error returns; recovery is a complete
materialized-PG reload, never replaying missing notifications.
If the apply callback returns an error, `knownRevision` is
unchanged, pending remains true, and `requiredRevision` stays
at least `notice.Revision`; the notification OpID is not
treated as successfully applied by any T3b apply-once wrapper,
and the same notification may be retried. Like T3b's apply
callback, a notification callback must leave the in-memory
aggregate unmodified on error (validate first, then make an
in-memory replacement/mutation that cannot subsequently fail);
T3c rolls back no partially-mutating callback.

#### 5.6.5 Mandatory reload before the next mutation

While `pending == true` the owning aggregate MUST NOT accept a
new mutating intent before successful PG reconciliation: the
reload happens BEFORE validation whose correctness depends on
aggregate state, BEFORE mutation, and BEFORE generating a new
durable write based on that state. Mutating first and hoping
CAS catches it later is forbidden; read-only inspection may
still be served with the understanding it may be stale, but
further authoritative mutation is prohibited. The mutation
guard is a small operation, conceptually `EnsureReconciled(ctx,
reload)`, called as reconcile-first-then-validate-then-mutate,
with no hidden goroutine and no background polling (an optional
`WithMutation` convenience wrapper may exist if it enforces
the same order). While `pending == false` the guard performs
ZERO PG reads — reconciliation reload is exceptional recovery
only, never a per-mutation database read.

Reloads use full materialized state: the root persisted
revision, root gameplay state, and root-owned child state
where applicable (for a future character aggregate that means
character plus guarded children; the T3c PG proof
intentionally uses the simpler existing bank root, which has
no child rows). The reload callback MUST NOT reconstruct from
the ledger; the ledger may be inspected for audit/debug but is
never recovery input.

A PG reload stages its candidate before touching memory,
conceptually:

```go
type ReloadCandidate struct {
    Revision int64
    Apply    func() error
}

type ReloadFunc func(context.Context) (ReloadCandidate, error)
```

Exact names may differ. The loader reads PG into temporary
values and returns the loaded revision plus an apply closure;
reconciliation validates the revision BEFORE invoking
`Apply`, so a stale load can never overwrite newer memory.
Required before replacement: `candidate.Revision >=
knownRevision`, `candidate.Revision >= requiredRevision`, and
`candidate.Apply != nil`; otherwise `Apply` is not invoked. A
loader revision below `requiredRevision` yields a stable
`ErrReconcileRevisionBehind` with pending true and memory
unchanged (guarding read-replica lag, buggy fake loaders, and
stale reads). A loader revision below `knownRevision` yields a
stable invariant/revision-regression error with no apply —
in-memory persisted revision never moves backward. A PG load
failure returns/wraps the reload error with pending true and
no mutation invoked; the next mutation attempt may retry, with
no local fallback mutation. A valid candidate whose `Apply`
succeeds sets `knownRevision = candidate.Revision`, clears
pending, and resets the required revision; a valid candidate
whose `Apply` fails leaves everything unchanged and keeps the
mutation blocked. PG is authoritative, so reload may leap
forward: a fence requiring revision 6 with PG at revision 8
correctly applies the complete revision-8 snapshot and clears
the fence, never demanding an exact revision match.

#### 5.6.6 Required ordering scenarios

Sequential pending notifications need no reload: with known 5
and fences 6 then 7, notice 6 applies (known 6, still pending
required 7) and notice 7 applies (known 7, pending clears).
A missing middle notice always gaps: with known 5 and
required 7, notice 7 alone is a gap — payload not applied,
reload required (mandatory test coverage). A late notice after
reload is a no-op: commit revision 6, notice dropped, reload
brings memory to revision 6, and the late revision-6 notice
applies no second gameplay mutation (routed through T3b, the
successful no-op may then become a seen OpID without changing
durable contents). A notice older than a newer reload is
likewise stale: required 6, reload obtains 8, late notice 6 is
a no-op that never rolls revision 8 back to 6.

#### 5.6.7 Cross-layer invariants

Reconciliation metadata never enters the 256-entry T3b OpID
ring: revisions and requirements live in `ReconcileState`,
operations live in `recentOpIDs`. Within one live sim owner the
T3b dedupe cache remains ephemeral and independent — reloading
durable fields must not accidentally reset it. After a dropped
notification T3c MAY remain pending until the next mutation;
the guarantee is reload-before-next-mutation, never an
immediate background reload: no reload goroutine, no polling.
When sequential notifications all arrive and apply, memory
advances and pending clears with no PG reload (the healthy
fast path). If reconciliation needs PG and PG is unavailable,
mutation stays blocked with pending intact — consistent with
§10's no-local-critical-state-exception rule. Reconciliation
state never appears in protocol/entity snapshot messages, and
cell-handoff ownership generations never compare against
persisted revisions: either domain may advance while the other
does not. T3c attaches no fake durable aggregate to every sim
entity, but any real durable aggregate owned by an
entity/cell's reconciliation state MUST conceptually travel
with its owner exactly like the aggregate state: a handoff
clears neither pending reconciliation nor known/required
persisted revisions.

M4-T4 later owns periodic snapshot CAS; T3c establishes that
after successful reconciliation `knownRevision` equals the
actual PG revision, giving future saver/critical write code
the correct CAS generation — without implementing dirty
queues, snapshot intervals, write-through schedulers, or
shutdown flushes. M8 real trade will later validate
participants, ensure each is reconciled, commit ONE PG
transaction, fence affected owners, and deliver same-OpID
commit notifications; T3c provides that recovery mechanism
without implementing trade validations now.

#### 5.6.8 PG proof fixture

The PostgreSQL integration proof uses the existing
`banks(character_id, system, balance, revision)` root ONLY as
a convenient already-existing revisioned aggregate — not new
bank gameplay, trade semantics, or a money-transfer API, and
no production synthetic bank transfer method is introduced.
The bank root already carries balance, revision, CAS save
semantics, and the existing `GetBank` sqlc query with no child
rows, making it the smallest real §8.1 aggregate with which
to prove that the PG committed revision is authoritative, a
dropped memory notification is detected, and a reload precedes
the next mutation. The store gains one explicit operation,
conceptually `LoadBankBalance(ctx, characterID, system) →
(BankSnapshot, error)`, implemented on `PGStore` with the
existing `gen.GetBank` (no new SQL, no regenerated sqlc, no
migration); the returned `ExpectedRevision` is the persisted
`banks.revision`, making the snapshot immediately CAS-ready,
with no write and no auto-create. A missing row is an error
(wrapping the existing `pgx.ErrNoRows` missing-row
convention): no fallback balance zero, no zero-valued fake
snapshot treated as success. To prove multi-party ordering
without implementing M8 trade, a STORE TEST ONLY may compose
the existing private `saveBankBalance(...)` twice under one
test-owned PG transaction (bank A CAS, bank B CAS, COMMIT);
no production `TransferBanks` / `SyntheticTrade` /
`CommitTwoBanks` API is exposed.

#### 5.6.9 Forced reload without a known newer revision

`MarkCommitted(revision)` covers a KNOWN successful PG commit
revision. A saver stale CAS (§8.3.8) is different: memory and PG
have diverged, but the actual persisted revision may NOT be known
yet. The fence therefore freezes a second primitive,
conceptually `RequireReload()` (exact name flexible):

```text
pending = true
requiredRevision remains at least knownRevision
an existing higher requiredRevision is preserved, never lowered
knownRevision unchanged
no gameplay mutation, no guessed known+1, no overflow arithmetic
```

It is idempotent: repeated calls change nothing further. After
`RequireReload`, `EnsureReconciled` MUST invoke the loader even
when `requiredRevision == knownRevision` (a pure verify/reload is
a valid forced reconciliation: a candidate equal to known may
apply). All other candidate rules stand: below known is
regression, below required is behind. The full saver-side
recovery ordering that consumes this primitive is frozen in
§8.3.13.

## 6. WebSocket protocol (binary, versioned — DECISION §13.8)

Framing: every WS message is one binary frame (D2):
`[u16 opcode][u16 msg_version][u32 seq][u32 tick][payload...]`.
Integers little-endian; `string` = `u16 len + UTF-8 bytes` (max 1024
bytes; chat text max 512; `accessToken` max 8 KiB — Keycloak JWTs with
roles/claims routinely exceed 1 KiB); `array` = `u16 count + elements`
(max 1024 elements); `cell` = `i32 cx + i32 cz`; `pos` = `3×i32`
millimeters (fixed-point, deterministic); angles `u16` 0–4095 (M59's
12-bit convention). The application frame ceiling remains exactly
64 KiB (`proto.MaxFrameSize` = 65536). The WebSocket connection MUST
set its message read limit to 65536 bytes. A message that exceeds the
WebSocket read limit is never parsed and MAY be terminated directly by
the transport with WebSocket status 1009 (Message Too Big). This is
the only transport-level exception to the usual `202 protocol_error`
response rule, because the application does not receive a complete
bounded frame from which to produce a protocol reply. Frames that are
received by the application but are malformed for other reasons use
`202 protocol_error` and do not cause a disconnect on the first offense
unless continuing the connection is unsafe. Codecs use stdlib only — Go
`encoding/binary`, Godot `PackedByteArray.encode_*/decode_*` (both C++,
fast on low-end; no protobuf/GDExtension weight). Protobuf is the
documented escape hatch if hand maintenance ever stops scaling; the
opcode envelope survives that migration.
Versioning: `protoVersion` (in `100 hello`) versions the whole protocol
— breaking changes bump it and old clients are rejected. `msg_version`
(per-message) versions one message's layout — additive changes bump it
and parsers MUST ignore trailing unknown bytes (forward compatibility
within a `protoVersion`). For repeated structures this is NOT enough
(frame boundaries don't delimit entries), so EVERY repeated entry is
`[u16 entryLen][entry bytes]`: parsers decode the known prefix and skip
the remainder. Changing an entry layout is therefore a `msg_version`
bump, never a silent break; removing/renaming fields is a
`protoVersion` break.
Runtime message versions start at 1. Every currently frozen message
layout in `protoVersion` 1 uses `msg_version = 1`. An additive change
to one opcode increments only that opcode's `msg_version`; other
opcodes remain at their existing versions. Receivers MUST continue
decoding the known prefix and ignoring unknown trailing fields as
already specified. `msg_version = 0` is not emitted by normal runtime
senders. The M2 golden fixtures deliberately use 0 as fixture-only
test data and remain valid decoder compatibility vectors. There is no
`msg_version` negotiation protocol, and a receiver MUST NOT reject an
incoming message merely because its `msg_version` is greater than 1;
M2 forward-compatible decoding remains binding.
Sequencing: header `seq` is a per-session `u32` counter (S→C and C→S
independent). Comparison is modulo-2³² serial arithmetic (RFC 1982
style); wraparound is normal, not an error. Header `tick` is the `u32`
sim-tick counter (wraps, same arithmetic); `200 welcome` additionally
carries `serverTimeMs u64` wall-clock for client clock sync — the two
fields are distinct by construction. C→S header `tick` means “latest
estimated server tick when this input was sampled” (drives the future
lag-compensation rewind, §13.2; MVP validates it only for sanity:
reject ticks > 5 s in the future).
Identity: the wire NEVER carries database IDs. All `entity`/`item`/
`target`/`vendor`/`container` fields are `u32 NetEntityID` —
session-local handles issued in `203 cell_snapshot` / `204
entity_create` / `211 inventory_delta` / `220 shop_list` and invalidated
by `206 entity_remove` or disconnect. IDs allocate monotonically per
session and MUST NOT be reused until reconnect/session reset (no ABA:
a stale command referencing an old handle stays invalid forever).
Durable IDs stay `BIGINT` inside PG only. Using a stale/invalid handle
→ `202 error`, never a crash.
Namespaces: fields named `entity/item/target/vendor/container/from`
are NetEntityID `u32`. Fields named `spell/skill/proto/listing` are
STABLE `u16` IDs from seed data (`105 use{kind=0}` → stable skill ID;
`kind=1` → item NetEntityID, `kind=2` → node NetEntityID, `114 buy{listing}` → stable shop-listing
ID defined per vendor proto in seed files).

### 6.1 Session lifecycle

States: `CONNECTED → AUTHENTICATED → CHARACTER_SELECTED → IN_WORLD`.
`100 hello` authenticates (D6) and opens an **account session**
(`CONNECTED → AUTHENTICATED`) — no character is loaded yet. Per-opcode
permissions (anything else → `202 error{bad_state}`):

```text
121 character_list      AUTHENTICATED and later
122 character_create    AUTHENTICATED only
123 character_delete    AUTHENTICATED only
124 enter_world         AUTHENTICATED only
125 ack                 CHARACTER_SELECTED / IN_WORLD
126 leave_world         IN_WORLD only
127 admin_command       AUTHENTICATED / IN_WORLD, verified operator (§11.3)
102–120 gameplay       IN_WORLD only
```

- `121 character_list {}` → `216 character_list {count u16 +
  [[u16 entryLen]{slot u8, charName string, level u16}]...}`. `level`
  carries `characters.vitals.base_max`. Display it as **Base HP** (20
  at creation). There is no separate character level. Malformed persisted vitals
  are a server-side invariant failure — never silently emit level 0.
- `122 character_create {slot u8 (0/1), name string, gender u8,
  face {hairStyle u8, hairColor u8, skinTone u8, parts u8[5]},
  stats u8[6], spells {count u16 + u16[..]}, skills {count u16 +
  u16[..]}}` → `217 character_op {op u8, ok u8}` (failures also via
  `202 error` with codes: `name_taken`, `slot_occupied`, `bad_stats`,
  `bad_budget`). Slot + stats + budget validated server-side per §9; row
  created in the same PG txn (§8.1).
- `123 character_delete {slot u8}` → `217 character_op` (soft-delete;
  name becomes reusable, §8). Invalid or empty slot → `217
  {op=delete, ok=0}`. Deletion runs under the same per-account
  lifecycle guard as `enter_world`/`leave_world`/takeover, and a target
  character bound to ANY live session in `CHARACTER_SELECTED` or
  `IN_WORLD` (i.e. being streamed/loaded, not only fully in-world) is
  rejected with `202 error{character_in_use}`. The store performs the
  revision-CAS soft-delete; a stale CAS / transient persistence
  conflict surfaces as `202 error{retry}` at the WS layer.
- `124 enter_world {slot u8}` → loads character, binds session to it
  (`AUTHENTICATED → CHARACTER_SELECTED`), then streams the baseline:
  `217 character_op{enter,ok}`, then `203 cell_snapshot` (+ `218
  chunk_fragment`s for classic mode, `220 shop_list`s for nearby
  vendors), then `219 world_ready {}` — and ONLY at `world_ready` does
  the session enter `IN_WORLD`. One AOI spans multiple cells, so the
  first snapshot is NOT the boundary; `world_ready` is. The slot must
  be 0/1 and hold a live character of the authenticated account:
  invalid/empty slot → `217 {op=enter_world, ok=0}` (never `bad_state`,
  `character_in_use`, or `retry` for an ordinary missing slot), while a
  malformed 124 payload stays `202 error{protocol_error}` and an
  unavailable character lookup is `202 error{retry}` with the session
  still `AUTHENTICATED`/unbound and no baseline emitted. Full
  enter-world lifecycle, provisional-baseline, and takeover semantics
  are frozen in §6.1.2.
- `126 leave_world {}` → unbinds the character (AOI cleared, presence
  dropped, dirty state flushed), session back to `AUTHENTICATED`. This
  is how characters are switched WITHOUT reconnecting. Required
  ordering: hold the per-account lifecycle guard → quiesce/clear
  AOI/drop presence/flush dirty character through the world seam →
  only after successful flush, unbind the character and transition
  `IN_WORLD → AUTHENTICATED`. A failed flush yields `202
  error{retry}` with the session still `IN_WORLD` and the character
  still bound — no partial leave. No response opcode is defined for a
  successful leave.
- `125 ack {ackSeq u32}` — client acknowledges highest applied S→C
  `seq`. ACKs drive flow control only (§7); the server keeps NO replay
  buffer. Reconnect (new WS + `hello`) ALWAYS performs a full resync
  (fresh snapshots); previous `seq` state is discarded.

Duplicate login / multibox (LOCKED): **one `IN_WORLD` session per
account.** A second `enter_world` (same or other character) kicks the
old world session (`202 error{kicked}`) and binds the new one. Same-
account simultaneous play/multiboxing and self-trading are therefore
impossible by construction. `enter_world` arbitration MUST be serialized
per account (mutex/actor-owned registry op in the single process) so two
simultaneous `enter_world` requests cannot both transiently reach
`IN_WORLD`. The same account lifecycle guard serializes `enter_world`,
`leave_world`, forced takeover, AND character deletion: deleting the
currently `IN_WORLD` character returns `202 error{character_in_use}`;
on forced takeover of the same character the old actor is
quiesced/flushed (or its session directly rebound) BEFORE the
replacement finishes its baseline and receives `world_ready` — a new
connection MUST NOT load stale PG state while the old connection still
holds dirty in-memory state.

#### 6.1.2 Enter-world baseline lifecycle (frozen, v0.3.11)

Normal uncontended enter, under the per-account lifecycle guard held
across the ENTIRE logical operation (decode → re-read → lookup →
arbitration → bind → 217 → baseline → 219 → complete): the guard spans
baseline emission and the `world_ready` barrier deliberately, so a
second same-account enter, deletion, leave, or takeover cannot overlap
a baseline. (T5 later moves delivery onto bounded queues; the logical
serialization does not change.)

- Atomic begin: `AUTHENTICATED` + unbound becomes
  `CHARACTER_SELECTED` + bound as one registry step — never
  `CHARACTER_SELECTED`-yet-unbound or `AUTHENTICATED`-yet-bound.
  Preconditions: session exists and is `AUTHENTICATED`, no current
  binding, requested character free. Any failure mutates nothing.
- Provisional state: while the baseline streams,
  `CHARACTER_SELECTED` + bound + indexed. Gameplay 102–120 stays
  rejected by the lifecycle table; ack/reauth/character_list stay
  permitted (the synchronous read loop processes no further client
  message until the enter handler returns — no second reader).
- Order: `217 {enter_world, ok=1}`, then baseline events in
  provider-emitted order (203/218/220 only; the provider never emits
  217/219/202), then `219 world_ready`. Only after the 219 write
  succeeds does the registry atomically complete
  `CHARACTER_SELECTED → IN_WORLD` keeping the same binding — so no
  inbound gameplay can run before the client holds the barrier AND
  the registry is `IN_WORLD`. A post-219 complete failure is an
  internal invariant failure (terminate; never report success).
- Provisional-baseline rule: anything sent before `world_ready` is
  provisional. A baseline that never terminates in `world_ready` is
  incomplete and MUST be discarded by the client. On operational
  provider failure (socket still writable): roll back to
  `AUTHENTICATED`/unbound, send `202 error{retry}`, no 219 — the same
  socket may retry 124. On a network-write failure of any of
  217/203/218/220/219: best-effort rollback, return the write error,
  and let the connection terminate (never a 202 over a broken write).
  No `baseline_cancel` opcode exists. Treat readiness loss during
  provisional transfer as an operational provider failure. Check
  readiness between frames and on every terrain pacing retry so a
  held simulation tick cannot strand an account guard. Already live
  terrain senders keep the §10 movement grace and exit normally.
- T4a staging: if another same-account session is already
  `CHARACTER_SELECTED`/`IN_WORLD`, the new enter returns `202
  error{retry}` with zero mutation (no kick, no flush, no baseline).
  Same-account session discovery is deterministic and order-free; more
  than one other world-active session is an internal invariant
  failure, never resolved by picking one.
- T4b final behavior (frozen now, implemented later): after guard
  acquisition — re-read new session, resolve character, identify the
  old same-account world session, quiesce/flush it via the takeover
  seam, and only on flush success unbind it to `AUTHENTICATED`, send
  best-effort `202 error{kicked}`, force-close the old socket, then
  run the normal new-session baseline. Flush failure → new session
  gets `retry`, old stays `IN_WORLD`/bound/unkicked, no baseline
  begins. A broken old socket does not block takeover once its state
  was safely flushed and unbound. Simultaneous same-account enters
  serialize on the guard: the loser sees a completed winner and takes
  over normally. Different accounts never block each other.

#### 6.1.1 `217 character_op` numeric registry (frozen, v0.3.10)

The wire layout is unchanged: `217 character_op {op u8, ok u8}`.

```text
op:
    1 = create
    2 = delete
    3 = enter_world

ok:
    0 = rejected / operation did not happen
    1 = success
```

Values outside these remain reserved for future additive semantics;
adding named values does not change the layout or require a
`msg_version` bump. Current server semantics: create success →
`217 {op=1, ok=1}`; delete success → `217 {op=2, ok=1}`; enter_world
success → `217 {op=3, ok=1}`. `ok=0` is used only for simple request
rejection where no more specific machine-readable `202` code exists
(e.g. invalid slot, missing character in the requested slot,
syntactically invalid display name). `ok=0` MUST NOT stand in for
`name_taken`, `slot_occupied`, `bad_stats`, `bad_budget`,
`character_in_use`, or `retry` — those keep their `202` numeric codes.
Name rejection splits accordingly: invalid syntax → `217
{op=create, ok=0}`; blocklisted/reserved/live-name conflict → `202
error{name_taken}` (deliberately revealing only "unavailable", never
which list matched). No new wire error code is added for names.

### 6.2 Connect / re-auth

- `100 hello {clientVersion u32, protoVersion u16, accessToken string}`
  → `200 welcome {serverTimeMs u64, chunk u8, aoiRadius u16, tickRates
  {count u8 + u16[..]}, world{mode u8, seed u64, version u32}}` or `202
  error`. `accessToken` = Keycloak access JWT (D6), JWKS-validated
  (`iss`/`aud`/expiry/signature), `sub` mapped to account
  (auto-provisioned, §8). Opens the account session (`→ AUTHENTICATED`).
- `101 reauth {accessToken string}` over the live WS → `201 reauth_ok {}`
  or `202 error{session_expired}` (→ browser login, then full resync).
  Re-auth has a hard deadline (§11): 90 s grace after token expiry, then
  disconnect. Exact hello/reauth/deadline semantics are frozen in
  §6.2.2.

#### 6.2.1 Access-token validator (staged: M3 baseline vs M11 hardening)

The backend validates already-issued access JWTs; it never performs
Authorization Code exchange, PKCE, browser/loopback, refresh-token, or
ID-token flows (client/M11 concerns). Realm/client names, token TTLs,
and deployment configuration are M11-T1 decisions. M3 receives three
explicit trusted inputs — `issuer`, `audience`, `jwksURL` — all
non-empty, with exact `iss` comparison and `aud`-contains matching.
The JWKS URL comes only from trusted server configuration: it is NEVER
derived from JWT headers, untrusted `jku`/`x5u` headers are NEVER
honored, and there is no OIDC discovery in M3. Libraries: `jwx/v4
v4.4.0` + `jwkfetch/v4 v4.0.4` (§2, Go 1.27 stdlib JSON, no
`GOEXPERIMENT`).

M3-T2 baseline: one real HTTP JWKS fetch at validator
construction/startup (exact-allowlisted URL, bounded body), the fetched
JWK set held immutable in memory, no per-token network fetch, full
signature + core claim validation, real account auto-provisioning, real
hello/reauth, and the deterministic 90 s authorization deadline of
§6.2.2. M11-T2 upgrades this baseline with background cache, key
rotation, cache TTL, retry/backoff, stale-key behavior, pre-auth
per-IP rate limiting, and the expanded adversarial suite. The final §11
cached-JWKS requirement stays normative; M3 is the explicitly staged
baseline, not a full implementation of it.

A valid access JWT MUST satisfy all of: (1) structurally valid signed
JWS; (2) signature verifies against the pre-fetched trusted JWKS;
(3) key selected by `kid` from the trusted set; (4) verification
algorithm from trusted JWK metadata, never blindly from the JWT
header; (5) `iss` exactly matches the configured issuer; (6) `aud`
contains the configured audience; (7) `exp` present; (8) `exp` still
in the future at validation time; (9) `sub` present and non-empty;
(10) `nbf`/`iat` validity enforced when present. `jwt.ParseInsecure`,
unverified/unvalidated parse modes, and `alg=none` are forbidden, as
is inferring verification keys from the token itself. The 8 KiB
`accessToken` wire cap is unchanged.

The `email` claim is optional: absent, or present as a non-empty
string. A wrong-typed `email` invalidates the token; empty string
counts as absent. Account identity is Keycloak `sub`, not email.
First auto-provision writes `accounts.keycloak_sub` = validated `sub`
and `accounts.email` = validated email or NULL; an existing account
keeps its stored email (login never re-synchronizes it) and re-auth
performs no email persistence.

Auto-provision is race-safe on the existing UNIQUE
`accounts.keycloak_sub`: lookup by `sub`, return the existing ID when
found, else INSERT; a concurrent UNIQUE-race loser re-reads by `sub`
and returns the winner's ID. Two simultaneous first logins converge on
one durable row and one ID. No migration required.

#### 6.2.2 Hello, re-auth, and the 90 s authorization deadline (frozen, v0.3.9)

Successful hello: `DecodeHello` → validate access JWT → obtain `{sub,
email?, exp}` → `EnsureAccount(sub, email?)` →
authenticate session with sub, account ID, expiry and verified role → arm the hard
authorization deadline → send `200 welcome`. The transition stays
`CONNECTED → AUTHENTICATED`; no character is loaded and no character
rows are queried. JWT-invalid hello (bad signature, expired, wrong
issuer/audience, missing/empty `sub`, missing `exp`, malformed JWT) →
`202 error{session_expired}`, session stays `CONNECTED`. JWT-valid but
account mapping unavailable (PG down, query/insert failure) → `202
error{retry}`, session stays `CONNECTED` (new logins are rejected while
persistence is unavailable per §10, without blaming the JWT). No
account row means no `AUTHENTICATED`.

Re-auth over an established session: validate the new JWT exactly like
hello (it must be currently valid — grace never extends token
validity) → validated `sub` MUST equal the session `sub` (else `202
error{session_expired}`, mutating nothing: no `Sub`/`AccountID`/
`TokenExp`/deadline change, no auto-provision, no account switch) →
atomically replace `TokenExp` and the verified operator role (§11.3)
→ arm a replacement deadline → send `201
reauth_ok`. Re-auth performs no PG provisioning/query, so it keeps
working during a temporary PG outage. A failed reauth leaves the old
identity, operator role, old `TokenExp`, and remaining grace intact.

Deadline: `ReauthGrace = 90 s`;
`authorizationDeadline = TokenExp + ReauthGrace`. An already-expired
token at hello is invalid immediately — no grace opens a new session.
For an authenticated session: before `TokenExp`, normal operation; on
`[TokenExp, TokenExp + 90 s)`, the session stays usable and a fresh
currently-valid token may reauth; at `now >= TokenExp + 90 s` the old
authorization is dead: no new application opcode is dispatched (not
even reauth — validation cannot rescue the session), the server
best-effort sends `202 error{session_expired}` and closes the WS, and
the client must reconnect + hello. The disconnect MUST fire even when
the client is idle, so the deadline is a scheduled timer, not merely
an on-next-message check. Successful reauth cancels/supersedes the old
timer: a late-firing stale callback MUST NOT disconnect the
reauthenticated session. All expiry/deadline comparisons use an
injectable clock (tests never wait a real 90 s).

### 6.3 Message catalog

- Operator (§11.3, both version 1): `127 admin_command {count u16 +
  [[u16 entryLen]{arg string}]...}` includes the verb as argument
  zero. Limit to five entries of at most 256 UTF-8 bytes each.
  Structural errors use 202 protocol_error. Reply only to the caller
  with `221 admin_result {requestSeq u32, status u8}`. Echo the C→S
  header sequence in requestSeq. Status 0 = success, 1 = denied,
  2 = invalid arguments, 3 = missing, 4 = conflict, 5 = unavailable.
  The server never echoes arguments or database IDs.

- C→S gameplay intents (`102–120`, `126`, `IN_WORLD` only except `126`):
  `102 move {inputSeq u32, heldDirs u8 bitmask, runFlag u8, yaw u16}`
  (`inputSeq` uses the same modulo-2³² serial arithmetic as header `seq`;
  intents only — client-sent positions rejected; `yaw` carries
  facing/heading since `angle` in `205` would otherwise have no C→S
  source; header `tick` = sampling tick, §6 framing), `103 attack
  {target u32 NetEntityID}`, `104 cast {spell u16 stable, target u32}`,
  `105 use {kind u8, id u32}` (fixed `u32` union payload: `kind=0 skill`
  → `id` MUST fit `u16` stable skill ID, `kind=1 item` and
  `kind=2 mana node` → `id` is NetEntityID),
  `106 get {entity u32, item u32}`, `107 drop {item u32}`,
  `108 put {item u32, container u32}`, `109 give {target u32, item u32,
  qty u16}`, `110 offer {target u32, items {count u16 + u32[..]}}`,
  `111 counter {items {count u16 + u32[..]}}`, `112 accept {}`,
  `113 cancel {}`, `114 buy {vendor u32 NetEntityID, listing u16 stable,
  qty u16}` (listing IDs defined per vendor proto in seed files),
  `115 rest {state u8}`, `116 eat {item u32}`, `117 say {channel u8, text
  string}`, `118 say_group {text string}`, `119 safety_toggle {}`,
  `120 respawn_ack {}`, `126 leave_world {}`. Unknown/rate-limited
  intents → `202 error` (no disconnect on first offense).
- S→C deltas (`202–220`): `202 error {code u16, message string}`,
  `203 cell_snapshot {cell, count u16 + [[u16 entryLen]entityEntry]...}`
  where `entityEntry = {entity u32 NetEntityID, kind u8, proto u16, pos,
  angle u16, speed u8}` (`proto` = stable ID in the namespace selected by
  `kind`: spell/skill/item/mob proto or vendor ID — so the client knows
  orc from troll from banker), `204 entity_create {entityEntry}`, `205 entity_move
  {entity u32, pos, angle u16, speed u8, lastProcessedInputSeq u32}`
  (the reconciliation anchor for the client's OWN character only; for
  entities not controlled by this session it MUST be 0 and MUST be
  ignored by the client), `206 entity_remove
  {entity u32}`, `207 stat {entity u32, statId u8, value/min/max/curmax
  i32}` (M59 shape — reuse for HUD), `208 stat_group {entity u32, count
  u16 + [[u16 entryLen]{statId u8, value/min/max/curmax i32}]...}`,
  `209 said {from u32, channel u8, text string}`, `210 effect {id u16,
  target u32, pos}`, `211 inventory_delta {count u16 + [[u16
  entryLen]inventoryEntry]...}` where `inventoryEntry v1 = {item u32
  NetEntityID, proto u16 stable item-proto ID, qty u16, hits i32,
  location u8, container u32 NetEntityID, slot string}` (field order
  binding; fixed prefix 19 bytes + slot UTF-8 bytes: 4+2+2+4+1+4+2;
  `location` 0 = directly owned by the current character with
  `container` ignored (senders emit 0), 1 = contained in another
  inventory item named by `container`, 2 = read-only trade preview (§9.8.2),
  3 = private regional vault (§9.8.3).
  Unknown `location` values are
  reserved for additive evolution and MUST NOT be rejected by the
  codec; `slot` = authoritative item-location slot label, general
  1024-byte string cap, no numeric slot IDs; `hits` is signed to match
  the persisted representation, no gameplay meaning imposed; `qty`
  stays `u16`, producers emit wire-representable quantities;
  `item_instances.revision`, raw enchants JSONB, and database IDs NEVER
  cross this message — future typed enchant metadata appends to the
  entry under a `msg_version` bump and is skipped via `entryLen`).
  `211` entries are authoritative upserts for client-visible inventory
  state; removal/invalidation of an item handle uses `206
  entity_remove` — there is deliberately no inventory-specific delete
  op, so two competing removal mechanisms can never diverge),
  `212 offer_update {with u32, state u8, count u16 + [[u16 entryLen]{item
  u32, qty u16}]...}`, `213 trade_result {ok u8}`, `214 death {victim
  u32}`, `215 respawn {pos}`, `218 chunk_fragment {cell, chunkIdx u32,
  fragIdx u16, fragCount u16, byteLen u16, bytes u8[byteLen]}`
  (`byteLen` ≤ 60 KiB = 61440, so the max complete frame is
  12+8+4+2+2+2+61440 = 61470 bytes, safely under 64 KiB; the explicit
  length lets decoders read exactly `byteLen` bytes and then ignore any
  future `msg_version` trailing fields per the global versioning rule;
  classic mode voxel streaming needs reliable-lane pacing; the
  production fragment-per-tick rate (≤N fragments/tick/session) belongs
  to the REAL production world streamer — M3-T5 implements bounded
  reliable queueing/backpressure only (§7.1) and defines no
  fragment-per-tick config value, while M10-T4 chooses and validates the
  production `N` against the real world source and min-spec bandwidth;
  procedural mode never sends these), `219 world_ready {}` (baseline
  boundary, §6.1), `220 shop_list
  {vendor u32, count u16 + [[u16 entryLen]{listing u16 stable, price u32,
  qty u16}]...}`.
- Reconciliation (normative): the client tags every `102 move` with
  `inputSeq` and predicts locally. On each `205` for its own character
  it compares server `pos` against its prediction for
  `lastProcessedInputSeq`; if error > 0.5 m it rewinds to server state
  and reapplies inputs `lastProcessedInputSeq+1…`. Server never sees
  client predictions — the 0.5 m rule is enforced client-side against
  authoritative snapshots; server-side anomaly detection (§11) stays an
  independent tripwire.

### 6.4 `202 error` numeric registry (frozen, v0.3.8)

The wire layout is unchanged: `202 error {code u16, message string}`.
The stable numeric registry is:

```text
0   reserved / unspecified
1   bad_state
2   protocol_error
3   session_expired
4   kicked
5   character_in_use
6   retry
7   name_taken
8   slot_occupied
9   bad_stats
10  bad_budget
11  rate_limited
12  invalid_handle
13  action_denied
```

Rules:

- `0` MUST NOT be emitted for a currently defined error reason.
- Numeric codes are the machine-readable contract. `message` is
  diagnostic/human-readable context and MUST NOT be parsed by clients
  for control flow.
- Clients MUST tolerate unknown future numeric error codes and may
  display/log `message`.
- Adding a new numeric code is additive and does not change the `202`
  message layout or require a `msg_version` bump.
- Existing numeric meanings MUST NEVER be reassigned.
  Removing/reinterpreting an existing numeric meaning is a
  `protoVersion`-breaking change.
- `protocol_error` is the reason for protocol-level problems such as:
  unsupported/unknown opcode, a client sending an S→C-only opcode, a
  non-binary WebSocket application message, a malformed frame below the
  transport read ceiling, or a malformed hello/reauth payload.
- `bad_state` is ONLY a known C→S opcode that is structurally valid but
  not permitted in the session's current lifecycle state (§6.1).
  `bad_state` MUST NOT be used for unknown opcodes.

## 7. In-memory ephemeral state (no external store)

Sessions, presence, and rate limits live in gateway-owned in-memory
registries (guarded maps / `sync.Map`; single process, no cross-instance sync).

- Sessions: `sessionID → {sub, accountID, charID NULLABLE (set at
  `enter_world`), conn, state (§6.1), tokenExp}`, indexed by `sub` and by
  character. Keyed by Keycloak `sub`, not by opaque token. Game session
  lives as long as the WS is up and the client keeps re-authing (hard
  90 s deadline past token expiry, §11); expiry of one access token does
  NOT drop the session. Logout/death do NOT rely on it.
- Presence: `charID → {conn, currentCells, heartbeatAt}`. Heartbeat is
  WebSocket Ping/Pong every 15 s (no application heartbeat message);
  sweep every 30 s drops dead conns. AOI cell sets derived from sim
  positions, deleted on disconnect.
- Rate limits: per-character token buckets in memory (movement/intent caps).
- Cross-cell fanout: in-process channels from sim to gateway (same shape a
  future bus would carry, so sharding later only swaps the transport).
- Restart semantics (accepted tradeoff of D3): sessions drop on restart —
  clients re-login; presence rebuilds on connect; authoritative sim state
  restores from PG materialized state (D7, §8.1). MUST document this in the
  client reconnect flow (`202 error{session_expired}` → re-login → full
  resync).

### 7.1 Slow-client and backpressure rules (frozen, v0.3.12)

M3-T5 delivers this section in two parts: T5a implements the bounded
two-lane queue/backpressure core (everything below except the ACK window
and metric registration); T5b adds opcode-125 flow control plus the
Prometheus metrics. The split is a plan concern — the semantics below
are frozen now.

#### 7.1.1 Exact outbound configuration

Every session owns one bounded outbound queue configured by (MVP
defaults shown):

```yaml
outbound:
  max_messages: 1024
  max_bytes: 262144
  reliable_enqueue_timeout_ms: 1000
  write_timeout_ms: 5000
  max_unacked_messages: 1024
```

- `max_messages`: total resident outbound messages for one session.
- `max_bytes`: total resident complete-frame bytes for one session.
- `reliable_enqueue_timeout_ms`: maximum time a synchronous reliable
  producer may wait for queue capacity before the session is failed
  closed as a slow client.
- `write_timeout_ms`: maximum time one normal queued physical WebSocket
  write may take.
- `max_unacked_messages`: T5b application-level ACK lag window after
  entering IN_WORLD (§7.1.11).

Environment overrides (exact names, no alternate aliases; the normal
precedence `defaults < config.yaml < VOX_*` applies):

```text
VOX_OUTBOUND_MAX_MESSAGES
VOX_OUTBOUND_MAX_BYTES
VOX_OUTBOUND_RELIABLE_ENQUEUE_TIMEOUT_MS
VOX_OUTBOUND_WRITE_TIMEOUT_MS
VOX_OUTBOUND_MAX_UNACKED_MESSAGES
```

Validation (integral milliseconds only — no floating-point durations):

```text
max_messages                 1..65535
max_bytes                    >= 65536 and <= 67108864 (64 MiB ceiling)
reliable_enqueue_timeout_ms  1..60000
write_timeout_ms             1..60000
max_unacked_messages         1..1000000
```

`max_bytes >= 65536` guarantees any one valid Voxilian frame (≤ 64 KiB,
§6) can fit the configured queue budget. `max_unacked_messages` is
frozen now, stays safely below the 2³¹ serial-ambiguity boundary, and
is implemented by T5b only.

#### 7.1.2 Budget accounting

The session's outbound budget counts:

```text
queued frames + the frame currently being physically written
```

until that write completes or fails — a frame remains resident for
budget purposes while a slow socket is holding it. The two lanes share
the configured `max_messages`/`max_bytes` TOTAL resident budget: the
configured limit is per SESSION, not per lane. Byte accounting is exact
complete protocol-frame bytes including the 12-byte Voxilian frame
header; payload size is never estimated and Go object overhead is never
counted.

#### 7.1.3 Lanes and coalescing

Every session has exactly two outbound lanes — no third normal lane in
M3:

```text
critical/reliable lane    FIFO, ordered, never silently dropped
coalescible-state lane    keyed, newest-wins, droppable
```

Critical lane: all currently-existing gateway `SendFunc` traffic is
critical by default, without exception — `200 welcome`, `201
reauth_ok`, `202` ordinary protocol/application errors, `203 baseline
snapshots`, `204 entity_create`, `206 entity_remove`, `207/208 stats`,
`209 chat`, `210 effects`, `211 inventory_delta`, `212 offer_update`,
`213 trade_result`, `214 death`, `215 respawn`, `216 character_list`,
`217 character_op`, `218 chunk_fragment`, `219 world_ready`, `220
shop_list`. Future code may explicitly use another producer API for
coalescible state; an opcode MUST NOT be inferred coalescible merely
because it is a "delta".

Coalescible lane: M3 freezes one canonical use — `205 entity_move`
keyed by entity NetEntityID. Future absolute/latest-state producers may
opt into the same lane using an explicit producer-supplied key; the
outbound queue MUST NOT decode payloads to discover a coalescing key. A
generic comparable key shape such as `{Kind uint16, ID uint64}` is
appropriate (exact Go naming may differ).

Same-key coalescing: if a coalescible state message with key K is
queued but has not begun writing and a newer message for K arrives, the
old queued value is replaced by the new one. The replaced message is
never written, never receives an S→C seq, and consumes no ACK-window
state — the newest value wins. Once a state frame has been selected by
the writer and begins its physical write it is no longer replaceable; a
new value for the same key may become the next queued value. Bytes are
never mutated underneath an active WebSocket write.

#### 7.1.4 Saturation and eviction

State saturation: for a NEW coalescible state key that cannot fit the
total resident budget, drop the new state update and keep the session
alive (no sequence is allocated — deliberate overload shedding). For a
replacement of an existing key, remove the old queued value first, then
attempt to admit the newest value; if the newest still cannot fit
because critical traffic consumes the budget, drop the new value and
leave no stale older value for that key — known-stale state is never
retained merely because it was smaller.

Critical traffic may evict state: when admitting a critical frame,
queued coalescible state is expendable. The queue evicts oldest queued
state entries as necessary to make room; critical frames themselves are
never evicted. If the frame still cannot fit because resident CRITICAL
traffic alone fills the budget, the critical saturation behavior
(§7.1.6) applies.

#### 7.1.5 Synchronous reliable producer

The existing gateway `SendFunc` remains logically synchronous:

```text
SendFunc → encode payload → admit critical frame → wait until that
exact frame is physically written or definitively failed → return
```

This preserves all existing handler assumptions; in particular the T4
baseline (`217`, `203/218/220…`, `219`) continues to have a real
physical `world_ready` barrier — all baseline snapshots and required
classic-mode fragments MUST have been physically written before `219`.
`SendFunc` returning nil means the frame was physically written; it
MUST NOT mean merely "queued successfully".

A synchronous reliable producer may wait for resident queue capacity,
but only up to `reliable_enqueue_timeout_ms` and its caller context —
whichever deadline/cancellation occurs first wins. If capacity does not
become available in time, the session is classified slow, the
connection is failed closed, and the send returns a stable slow-client
error. Producers never block indefinitely.

Check caller cancellation under the queue lock immediately before
each admission attempt, including the first one with free space.
Cancellation before admission returns the context error without a
wire frame, sequence allocation or slow-client classification. Once
admitted, finish the frame or fail the session even if the producer
is subsequently canceled. When shutdown cancels access validation,
return cancellation before acting on the result. Do not send an
authentication error or begin account provisioning for an interrupted
check.

Every NORMAL queued physical WebSocket write uses a fresh internal
`write_timeout_ms` timeout — never one inherited solely from a
long-lived HTTP request context. On write timeout the session fails
closed as a slow client: all pending synchronous reliable senders are
woken/failed, queued state is discarded, remaining critical queue
contents are discarded, and the WebSocket is force-closed. Reconnect and
full resync (§7.1.10) are the recovery mechanism.

#### 7.1.6 Non-blocking producers and fail-closed slow sessions

M4 cell-owner goroutines use a future-sim-facing non-blocking producer
seam with two operations, conceptually `TryCritical(...)` and
`TryState(key, ...)`. They MUST NOT wait for a socket write, wait for
queue capacity, sleep, or spin — they return based only on immediate
bounded in-memory queue state.

`TryCritical` tries immediate admission (evicting coalescible state if
useful). If the critical frame still cannot fit because critical
backlog alone fills the budget, the critical event is NOT dropped: the
affected session is failed closed and a stable slow-client/saturation
result is returned. Cell owners never block indefinitely, critical
events are never silently dropped, and a slow affected client is
disconnected instead — the producing cell/world goroutine remains free
to continue.

`TryState` coalesces same key if possible, otherwise admits immediately
if budget allows, otherwise drops the newest state update; it MUST NOT
disconnect solely because one state update was dropped. Its result
distinguishes at least `queued`, `coalesced`, `dropped`, and
`closed/slow` (exact representation is an implementation detail).

When the outbound system drops a slow client — critical queue
saturation, reliable enqueue timeout, or physical write timeout — no
new `202` error code is introduced: the server may simply terminate the
connection, and reconnect performs a new WS, `hello`, fresh
`enter_world`, and fresh full baseline.

#### 7.1.7 Writer pump and scheduling

Normal queued traffic is drained by exactly one bounded-lifetime writer
goroutine per WebSocket session — no goroutine per message, no
unbounded worker pool, no one-goroutine-per-waiter admission. The pump
schedules the critical lane first; the state lane runs only when no
critical frame is ready. Critical FIFO order is binding. State ordering
across DIFFERENT keys is not a wire contract but MUST be deterministic
and testable — a small ordered list plus key index is preferable to Go
map iteration.

The T4b connection-level writer gate remains the final physical
serialization: the normal queue writer calls through that existing
low-level writer, and direct terminal/emergency writes may also call
through it. Therefore a queued writer, a terminal kicked write, and an
authorization-deadline write can never physically write one WebSocket
concurrently; no second raw writer path is introduced.

`218 chunk_fragment` remains critical/reliable and is never
coalescible. T4's synchronous BaselineProvider naturally paces
production because each critical `SendFunc` returns only after that
fragment has been physically written; T5a introduces no artificial
sleep or fixed fragment timer.

#### 7.1.8 Frame preparation, sequencing, and completion

To enforce exact byte budgets while preserving seq/write ordering, the
message PAYLOAD is encoded exactly once BEFORE queue admission using
`proto.Encoder`, and those payload bytes are frozen/copied into the
queued item. The full queued size is `proto.HeaderSize + len(payload)`.
The S→C sequence is NOT allocated at admission and the frame tick is
NOT frozen at admission.

Only after the writer selects the queued item and owns physical writer
serialization does it allocate `NextServerSeq`, sample `TickFunc`,
construct the final frame header, append the already-frozen payload,
and physically write. Thus a queued-but-replaced state message, a
queued-but-dropped state message, and a critical admission timeout
never allocate a sequence, and physical wire order remains identical to
sequence allocation order (the T4b invariant stays binding).

The `encode func(*proto.Encoder) error` passed by current gateway
callers is invoked exactly once, during payload preparation — never
once to estimate size and again to write. If payload preparation fails,
the encoding error is returned, nothing is queued, no sequence is
allocated, and the client is NOT classified slow: an internal encoding
bug is not backpressure.

The synchronous critical queue item carries one bounded completion
signal: on physical write success the waiting SendFunc returns nil; on
failure it returns the actual classified error. Closing the session
completes ALL outstanding synchronous waiters — no sender stays parked
forever after the socket has closed.

#### 7.1.9 Queue shutdown and terminal control bypass

Queue/session shutdown is idempotent. Concurrent causes — client
disconnect, write timeout, critical saturation, authorization expiry,
forced duplicate-login kick, normal deferred cleanup — are all safe:
only the first shutdown performs internal queue closure, all later
closes are harmless, and no send-on-closed-channel panics occur.

Two terminal-control frames are the explicit exceptions to normal
queueing, both best-effort DIRECT low-level writer paths that still
serialize on the one physical writer gate (§7.1.7):

- Forced duplicate-login `202 error{kicked}` (T4b): it MUST continue to
  bypass the normal outbound queue — a saturated old queue must never
  prevent authoritative retirement, and the kick must never enqueue
  behind the traffic that made the old session unresponsive.
- Hard authorization-deadline `202 error{session_expired}`: likewise a
  best-effort direct low-level write bounded by the existing deadline
  write context, then connection close. The 90-second authorization
  semantics (§6.2.2) do not change. Both hard-expiry paths — the
  synchronous on-message expiry gate and the scheduled idle deadline
  callback — use the SAME bounded direct terminal-write budget
  (context.Background() plus the deadline write budget): neither may
  inherit an effectively unbounded request context. Both bypass normal
  queue capacity and share the one physical writer gate (§7.1.7).

#### 7.1.10 Slow-client disconnect and full-resync semantics

After any backpressure/slow-client disconnect, the old session's seq
state, queue contents, coalesced state, and ACK state are discarded; a
reconnect starts a brand-new session and a full baseline (`new WS →
hello → fresh enter_world → fresh full baseline`). Queued frames from
the old socket are never replayed — there is no replay buffer (§6.1).

#### 7.1.11 ACK flow control — frozen for M3-T5b (clarified v0.3.13)

Opcode `125 ack {ackSeq u32}` remains cumulative: the highest S→C
sequence fully applied by the client (v0.3.12 semantics). No replay
buffer exists and no success reply is ever sent for a valid, stale, or
duplicate ACK.

**Session-scoped ephemeral flow state.** Each live session owns exactly
one ephemeral ACK-flow epoch:

```text
flowActive   bool
lastAck      u32
lastFlowSent u32
```

This state is never persisted, never appears as a separate protocol
message, and is discarded with the session on removal/disconnect. No
replay payloads are stored — the epoch is three counters only.

**The flow epoch begins atomically with IN_WORLD.** `CompleteEnterWorld`
validates `CHARACTER_SELECTED` plus its matching binding/index, obtains
the current S→C server sequence — the already physically-written `219
world_ready` sequence — and in ONE registry mutation sets:

```text
State        = IN_WORLD
flowActive   = true
lastAck      = currentServerSeq (the 219 seq)
lastFlowSent = currentServerSeq (the 219 seq)
```

The lifecycle transition and the flow baseline are one atomic
session-registry operation: there is never an observable IN_WORLD
interval with an uninitialized ACK epoch, and no second public
"initialize ACK state" step exists. The epoch does not synthesize a
client ACK; it establishes that the baseline itself is outside the
steady-state lag window. The `219` sequence is captured as-is (never
`worldReadySeq + 1`; no additional sequence is allocated).

**The flow epoch clears atomically on leave.** `CompleteLeaveWorld`
moves `IN_WORLD/bound → AUTHENTICATED/unbound` and in the SAME registry
mutation sets `flowActive = false; lastAck = 0; lastFlowSent = 0`. This
covers both a normal `126 leave_world` and a forced takeover
old-session leave. A later enter starts a completely new epoch at its
new `world_ready` sequence — old ACK debt never survives leave/re-enter
or full resync.

**Begin/abort invariants.** `BeginEnterWorld` starts the
`CHARACTER_SELECTED` phase with `flowActive = false`; a stale active
flow epoch at BeginEnterWorld time is an internal invariant failure
(zero lifecycle mutation). `AbortEnterWorld` returns to AUTHENTICATED
with the flow state inactive and cleared — no partial epoch survives a
failed baseline. Baseline `CHARACTER_SELECTED` traffic is therefore
never ACK-gated: M3 has one synchronous per-connection read loop, so
the client cannot process an inbound ACK concurrently while its
server-side `124 enter_world` handler streams the baseline, and
baseline `217/203/218/220/219` traffic is governed by transport/queue
backpressure only — never by the application ACK window. No baseline
deadlock is possible.

**Normal IN_WORLD sequence reservation is flow-controlled.** For every
NORMAL queued S→C frame, ONE logical registry operation runs while the
physical writer slot is held (atomic against ACK application and
lifecycle transitions):

```text
inspect session state
if not IN_WORLD:
    allocate the normal S→C seq; no ACK-window accounting
if IN_WORLD:
    require flowActive (else internal invariant failure)
    currentLag = serial distance(lastAck → lastFlowSent)
    if currentLag >= max_unacked_messages:
        return the ack_lag slow-client failure;
        DO NOT allocate a sequence; DO NOT write the frame
    allocate the next S→C sequence; lastFlowSent = that sequence;
    the frame may now be physically written
```

Max-unacked semantics: `lag <= max_unacked_messages` is legal. When lag
already equals the configured maximum, the NEXT normal IN_WORLD frame
is rejected as `ack_lag` — no new seq, no write, fail-closed
disconnect, reconnect/full resync as the only recovery. Example with
`max = 2`: baseline leaves lag 0; frame A written → lag 1; frame B
written → lag 2; frame C attempted → ack_lag disconnect and C receives
no sequence and is never written.

**Why ACK accounting happens at physical-write selection.** Messages
that are `queued`, `coalesced-away`, `evicted`, `dropped`, or failed at
admission-timeout never consume ACK state: the flow window advances
only when the writer has SELECTED a NORMAL frame for physical
transmission and is about to allocate its S→C sequence. This preserves
the T5a invariant `no physical frame → no seq → no ACK debt`.

**Direct terminal frames are outside the ACK window.** The two terminal
exceptions of §7.1.9 (`202 kicked`, hard-deadline `202
session_expired`) remain outside ACK-window accounting: they still
allocate the session's normal S→C serial number through the direct
physical writer path, but the session terminates immediately afterward,
so they never create continuing ACK debt.

**Exact ACK classifications (IN_WORLD).** Ordering uses the M2 serial
helpers (`Serial32After`/`Serial32Before`; no rival arithmetic). `0` is
legitimately after `MaxUint32` within the valid serial window:

```text
ack == lastAck                          duplicate  → no-op, no reply
ack serially before lastAck             stale      → no-op, no reply
lastAck < ack <= lastFlowSent (serial)  valid cumulative advance
                                        → lastAck = ack, no reply
ack serially after lastFlowSent         future/invalid → 202 protocol_error
exact 2^31 ambiguous distance           future/invalid → 202 protocol_error
```

The configured window is far below 2³¹, so half-range ambiguity never
occurs during valid operation; an ACK at exactly the half-range
distance is treated as future/invalid, never as stale. The lifecycle
permission table (§6.1) runs before ACK handling — e.g.
`AUTHENTICATED + 125 → 202 bad_state` — and the ACK handler never
duplicates that state logic.

**CHARACTER_SELECTED ACK.** A structurally valid `125` in
`CHARACTER_SELECTED` is a no-op with no reply and no flow-epoch
initialization or mutation; a malformed payload still maps to `202
protocol_error`. This prevents baseline/read-loop deadlocks.

T5b enforces: the number of sent IN_WORLD frames not cumulatively ACKed
MUST stay ≤ `max_unacked_messages`. No payloads are retained. If
sending the next frame would exceed the limit, the session is
classified slow, disconnected/fail-closed, and that next frame is not
written. No replay. Reconnect (new WS + `hello`) ALWAYS performs a full
resync (fresh snapshots); previous seq state is discarded (§7.1.10).

#### 7.1.12 Saturation metrics — frozen for M3-T5b (types clarified v0.3.13)

Exact Prometheus names AND types (no session/account/character labels;
no high-cardinality identifiers):

```text
vox_session_drops_total{reason}           CounterVec
vox_outbound_queue_depth_messages{lane}   HistogramVec
vox_outbound_queue_depth_bytes{lane}      HistogramVec
vox_outbound_state_drops_total{reason}    CounterVec
vox_outbound_state_coalesced_total        Counter
vox_outbound_ack_lag_messages             Histogram
```

**Why depth/lag are histograms.** The T5a observer emits event
snapshots and deliberately carries no session ID. `queue_depth_*` and
`ack_lag_messages` are therefore event-sampled DISTRIBUTIONS, not
per-session gauges: they MUST NOT be implemented as "last session to
update wins" global gauges, and no session label is ever added.

**Queue-depth observation semantics.** Each T5a
`QueueDepth(lane, messages, bytes)` callback adds ONE observation to
the corresponding histogram. The values continue to mean queued lane
depth only — not the currently-active physical write. Resident budget
enforcement (§7.1.2) remains unchanged and DOES include the active
write; metrics and budget accounting intentionally describe different
things (`budget = queued + active write`, `depth histogram = queued
lane depth`).

**Deterministic MVP histogram buckets:**

```text
messages: prometheus.ExponentialBuckets(1, 2, 17)
          → 1 .. 65536 (+Inf), matching the message ceiling
bytes:    prometheus.ExponentialBuckets(1024, 2, 17)
          → 1 KiB .. 64 MiB (+Inf), matching the byte ceiling
ack lag:  prometheus.ExponentialBuckets(1, 2, 21)
          → 1 .. 1,048,576 (+Inf), covering the 1,000,000 window cap
```

Zero-valued observations naturally fall into the first bucket.

**Frozen label values.** Queue-depth lanes are exactly `lane="critical"`
and `lane="state"` — no opcode label, no entity label, no other lane
value. `vox_session_drops_total` reasons are exactly
`critical_queue_saturated`, `reliable_enqueue_timeout`, `write_timeout`,
and `ack_lag`; forced `kicked` and `session_expired` are NOT
backpressure drop reasons for this metric. `vox_outbound_state_drops_total`
reasons are exactly the T5a internal classifications `evicted`,
`saturated`, and `closed`; no opcode/entity/session labels.

**ACK-lag observations.** `vox_outbound_ack_lag_messages` observes the
current lag after: a successful NORMAL IN_WORLD sequence allocation, a
valid cumulative ACK application, a duplicate ACK, a stale ACK, and a
flow-epoch initialization (0). A future/invalid ACK does not mutate
flow state and observes nothing; an ACK-lag rejection observes no
fictional next lag because the rejected frame was not sent, and a frame
whose physical write fails after reservation is not reported as
delivered ACK lag (the session is closing anyway).

**No arbitrary label creation.** The Prometheus adapter whitelists the
frozen `lane`, session-drop-reason, and state-drop-reason values.
Unexpected internal telemetry strings MUST NOT create arbitrary new
label series — ignoring an unknown internal value is preferable to
accidental high-cardinality metric creation. No user-provided
diagnostic string ever becomes a metric label.

#### 7.1.13 Targeted outbound state cancellation (frozen, v0.3.24)

The visibility contract (§7.4.5) requires a non-blocking way to
invalidate ONE queued `205` before admitting its terminal `206`, so a
stale queued `205` can never physically appear after a later `206`
for a retired handle. The existing outbound producer therefore
exposes a narrow operation over the EXISTING per-session outbound
queue — conceptually `CancelState(key)`, exact Go naming may differ.
It is NOT a new queue, NOT a coarse queue flush, and NEVER cancels
unrelated entity state.

Result classification (exact Go names may differ):

```text
Canceled  — a matching queued state item existed; it was removed
InFlight  — the matching item is the current physical in-flight write
NotQueued — neither queued nor writing
Closed    — the queue is closed
```

Semantics:

```text
MUST return immediately
MUST NOT wait for writer ownership
MUST NOT write a socket
MUST use only the outbound queue's existing short mutex
```

A matching queued state item is removed, its message + byte
residency is released, capacity waiters are woken, and normal
post-mutation queue-depth observations MAY be emitted. A writing
item and one queued successor can share a key. In that case remove
the successor and return `Canceled`. Only a writing match with no
queued successor returns `InFlight`. Never interrupt the writing
item. It already owns writer serialization and MUST physically
complete before any later `206` can write. `NotQueued` means no
queued or writing match. `Closed` means the queue is
closed; the recipient already requires resync.

A canceled queued state frame receives no S→C sequence, creates no
ACK debt, and is never physically written, because sequence
allocation still occurs only at physical writer selection (§7.1.8).

Targeted cancellation is intentional semantic invalidation, NOT
backpressure: a successful cancellation MUST NOT increment
`vox_outbound_state_drops_total` and MUST NOT increment
`vox_outbound_state_coalesced_total`. No new Prometheus family and
no new reason label are added; the frozen state-drop reason
whitelist (`evicted`, `saturated`, `closed`) remains unchanged.

### 7.3 Gateway-to-sim ingress and world-presence lifecycle
(frozen, v0.3.22)

T5b1 composes the T5a presence core with the §5.2.10 owner mailbox:
real `102` routing, inbound rate enforcement, and staged
world-presence lifecycle. It sends no AOI fanout (no 204/205/206, no
MovementSink adapter, no 10 Hz throttler) and runs no heartbeat
runtime (no Ping/Pong timers, no stale sweep, no raw-disconnect
cleanup — those are T5b2).

#### 7.3.1 Gateway sim seam

Gateway depends on a narrow structural interface (conceptual; exact
Go names may differ):

```go
type SimIngress interface {
    EnqueueAddEntity(context.Context, world.Vec3) (sim.EntitySnapshot, error)
    EnqueueRemoveEntity(context.Context, sim.EntityID) error
    EnqueueMove(context.Context, sim.EntityID, sim.MoveIntent) (sim.MoveDisposition, error)
    CurrentTick() uint32
}
```

`*sim.Engine` satisfies it. Gateway does NOT expose sim registry
internals.

#### 7.3.2 Gameplay ingress handler

A gateway handler/wrapper (suggested name `GameplayIngressHandler`)
owns `102` transport/routing plus the general inbound rate gate for
`103..120` only — it implements NO gameplay semantics for
`103..120`. It requires `PresenceRegistry`, `SimIngress`, and an
injected `NowFunc` wall clock (never a hidden `time.Now`, never the
sim tick, never the header tick); `Next` may be nil; a nil required
dependency fails construction.

Chaining: `102` is consumed completely. `103..120` charge the
general intent bucket and, if allowed, delegate the UNCHANGED
header/decoder/send to `Next`. All other opcodes delegate unchanged.
Opcode ownership: `100/101` Server, `121/122/123/126`
CharacterHandler, `124` EnterWorldHandler, `125` Server ACK, `102`
T5b1 transport into M4-T2 movement semantics, `103..120` future
gameplay owners. M4-T2 remains the sole owner of authoritative
movement rules; M4-T5b2 owns `205` AOI transport fanout.

For `102` the order is fixed: `DecodeMove` → resolve active
Presence → charge the movement bucket → build `sim.MoveIntent` →
`EnqueueMove` → map disposition/error. A malformed `102` yields
`202 protocol_error` with no movement token consumed and no sim
submission. The conversion is exact:

```go
sim.MoveIntent{
    InputSeq:   move.InputSeq,
    HeldDirs:   move.HeldDirs,
    RunFlag:    move.RunFlag,
    Yaw:        move.Yaw,
    SampleTick: header.Tick,
}
```

Never use C→S header `seq` as `InputSeq`; never overwrite
`SampleTick` with the server tick; never accept client positions.
Routing uses the active `PresenceSnapshot`'s controlled
`sim.EntityID` — never a characterID cast, NetEntityID cast, or
global client-data lookup. A missing presence for an allowed
IN_WORLD `102` is an INTERNAL invariant failure (not
`invalid_handle`, not a silent no-op).

Every structurally valid `102` consumes one movement token BEFORE
sim submission — accepted, duplicate, stale, future-tick-invalid,
RFC1982-ambiguous, migration-full, and ingress-full alike. Only
malformed payloads fail before charging, so semantically bad but
structurally valid requests cannot bypass ingress limits. Denial
yields `202 error{rate_limited}` (numeric 11) with no `EnqueueMove`;
the connection stays alive.

For `103..120` T5b1 charges `PresenceRegistry.AllowIntent` WITHOUT
decoding them (owning M5/M7/M8 tasks keep semantic handling):
denied → `202 rate_limited` with `Next` never invoked; allowed →
delegate the original decoder unchanged. `100/101/121..126` are
never charged, so rate limiting cannot block reauth, ACK, or
leave_world.

Result mappings: `MoveAccepted`/`MoveDuplicate`/`MoveStale` are all
silent (no success reply, connection alive; duplicate/stale stay
normal no-ops). `sim.ErrMigrationQueueFull` → `202 retry` (numeric
6; the same `inputSeq` stays retryable per zero-mutation guarantee;
ordinary migrating state is NOT retry). `sim.ErrSimIngressFull` →
`202 retry` (distinct gateway-to-owner overload domain).
`ErrEngineNotRunning`/`ErrEngineStopped` → `202 retry` as
operational availability failures while the connection stays valid.
`ErrInvalidMoveYaw`/`ErrFutureInputTick`/`ErrAmbiguousInputSeq`/
`ErrAmbiguousSampleTick` → `202 protocol_error` with no disconnect.
A movement rejection for a player locked by death is 202 action_denied.
An owner outage refusal (`ErrPersistenceUnavailable`) for movement,
respawn release or staged entry before 219 is 202 retry. Keep the
movement sequence and respawn correlation retryable. Use the existing
terminal cleanup rules if entry activation fails after 219.
`sim.ErrEntityNotFound` for an IN_WORLD presence's EntityID means
gateway/sim diverged: internal fail-closed, never `invalid_handle`.

#### 7.3.3 Spawn seam

The staged entry needs an authoritative initial position, but
`character.Descriptor` carries no complete persisted position and
M10 has no world source yet. No Store import, no silent `{0,0,0}`.
The narrow injected seam (conceptual):

```go
type SpawnResolver interface {
    ResolveSpawn(ctx context.Context, accountID, characterID int64) (world.Vec3, error)
}
```

Tests use deterministic fakes; future real world/durable
composition supplies it. The resolver decides ONLY the initial
`world.Vec3` — it never adds the entity, binds presence, sends a
baseline, or changes session state. No Store/query/schema changes.

#### 7.3.4 World session runtime

One gateway world-session runtime (suggested name
`WorldSessionRuntime`) composes `SimIngress`, `PresenceRegistry`,
`SpawnResolver`, `NowFunc`, and the existing downstream `WorldExit`
quiesce/flush seam. EnterWorldHandler needs a staged entry
interface (conceptual):

```go
type WorldEnter interface {
    PrepareEnter(ctx context.Context, sid session.ID, accountID, characterID int64) error
    CommitEnter(sid session.ID) error
    AbortEnter(ctx context.Context, sid session.ID) error
}
```

The SAME concrete runtime also implements the existing `WorldExit`,
so normal leave and takeover share one composition.

`PrepareEnter` stages but does NOT activate Presence. The runtime
retains bounded ephemeral pending metadata (`sid`, `accountID`,
`characterID`, `entityID`, spawn/current cell) — at most one pending
entry per session, no history, no persisted table. The pending map
may use a small mutex that is NEVER held across `SpawnResolver`
calls, sim `Enqueue*`, downstream `WorldExit` calls, socket writes,
or `PresenceRegistry` calls. Binding order: reserve the pending
slot → `ResolveSpawn` → `EnqueueAddEntity` through the sim owner →
retain the returned `EntityID` + authoritative cell. No 204/205/206
is sent.

Prepare failure: spawn resolution failure removes the reservation
(no entity, no presence); sim-add failure before mutation likewise;
invalid trusted spawn rejected by `AddEntity` is an internal
trusted-data/world invariant (never silently rewritten);
operational resolver/engine-unavailable/ingress-saturation failures
are world-entry retry classifications (stable errors, no message
parsing). A second `PrepareEnter` for the same sid while pending is
a stable invariant/conflict error with no second entity.
`AbortEnter` after a prepared entry does `EnqueueRemoveEntity` then
drops pending metadata (no Presence existed, so none is
deactivated); if sim removal fails before mutation, pending state
is retained for retry/cleanup; no prepared entry → nil (frozen
idempotent choice for rollback simplicity).

`CommitEnter` runs only after the physical `219` write AND
`CompleteEnterWorld`, then `PresenceRegistry.Activate(sid,
characterID, entityID, cell, Now())` and drops pending metadata.
Buckets therefore start at COMMIT time, not prepare time. No wire
message is emitted. This ordering is safe because the WebSocket read
loop handles one message synchronously: while the enter_world
handler still runs, the same client cannot dispatch a `102` through
that loop — so `219` → `CompleteEnterWorld` → Presence commit →
handler return creates no playable gap, and a baseline failure
never leaves an active Presence.

T5b1 does NOT rewrite the `203`/`218`/`220` baseline: M10-T4 owns
the real sim/world baseline. Integration tests combining real sim
entry with the existing M3 `BaselineProvider` use an EMPTY entity
baseline. T5b2 adds post-world-ready incremental live visibility;
M10-T4 later unifies the real baseline with the same Presence
handle namespace. Never duplicate fake baseline entity IDs.

#### 7.3.5 EnterWorldHandler final ordering

Takeover arbitration stays before new world staging. Successful
order for the new session: account guard acquired → character
lookup → old-session takeover/`WorldExit` if needed →
`BeginEnterWorld` → `WorldEnter.PrepareEnter` → `217 enter OK` →
`BaselineProvider.StreamBaseline` → `219 world_ready` physically
written → `CompleteEnterWorld` → `WorldEnter.CommitEnter` →
account guard released → handler returns. If `PrepareEnter` cannot
stage the entity: `AbortEnterWorld` + `202 retry` BEFORE any
successful `217` — the client never hears enter OK without a
staged runtime entity.

After `BeginEnterWorld`, every pre-commit failure cleans BOTH the
staged world entry and the session binding via one explicit
rollback helper (no rollback goroutine): `217` write failure →
`AbortEnter` + `AbortEnterWorld` + original error, connection
terminates; operational baseline failure → both aborts + `202
retry` (baseline write failure → both aborts + write failure,
connection terminates); `219` write failure → both aborts, no
Presence; `CompleteEnterWorld` failure after a physically written
`219` → `AbortEnter` + `AbortEnterWorld` where still applicable,
fail closed with NO contradictory retry sequence (the client may
have seen `219`; reconnect/full baseline recovers);
`CommitEnter` failure after completion → `AbortEnter` +
`CompleteLeaveWorld` if the session still owns the just-completed
IN_WORLD binding, fail closed, no enter success. Presence
activation conflicts (`ErrSessionAlreadyPresent`,
`ErrCharacterAlreadyPresent`,
`ErrControlledEntityAlreadyPresent`, `ErrAOICellRange` on trusted
spawn) at commit are internal invariants — fail closed and clean
up, never `character_in_use` (takeover arbitration already settled
ownership).

#### 7.3.6 Runtime ExitWorld

The runtime's `WorldExit` for a healthy active presence: verify
sid/account/character match the active Presence → call the existing
downstream `WorldExit` quiesce/flush seam → on failure STOP and
return (sim entity + Presence intact) → `EnqueueRemoveEntity`
through the sim owner → on pre-mutation failure return with
Presence intact → `PresenceRegistry.Deactivate` → nil. The
flush/quiesce barrier stays FIRST: if downstream fails, the old
session remains IN_WORLD with binding, presence, and entity, and
replacement does not proceed. For normal success: remove sim
entity, then deactivate Presence, then the existing caller runs
`CompleteLeaveWorld`. Presence-maps-to-X-but-sim-says-missing is
an internal fail-closed invariant, never silent success. Raw
transport disconnect / heartbeat-timeout / stale-sweep cleanup is
explicitly T5b2: after T5b1, enter/leave/takeover lifecycles are
implemented while raw disconnect cleanup is not. No Ping/Pong, no
Server-teardown changes here.

#### 7.3.7 T5b1 non-scope (binding)

No `cmd/serve.go` bootstrap (stays a stub: no PG/Keycloak,
WorldSource, supervision, or SIGTERM work). No new config values
(existing `VOX_RATE_MOVE_PER_SEC`/`VOX_RATE_INTENT_PER_SEC` only;
ingress capacity is a frozen internal constant). No protocol
changes (`proto` and `testdata/protocol` unchanged; the existing
102 codec suffices). `outbound.go` unchanged. T5b1 sends no
204/205/206 and implements no MovementSink adapter, viewer index,
presentation lookup, fanout throttler, heartbeat, or sweep.

### 7.4 AOI fanout and transport liveness (frozen, v0.3.23; closure corrected v0.3.24)

T5b2 completes the M4 runtime: the Presence viewer reverse index,
one bounded fanout pump consuming authoritative `sim.MovementUpdate`
events, post-world-ready `204` bootstrap with a readiness barrier,
live AOI reconciliation with recipient-local handles, `205`
movement fanout capped at 10 Hz per recipient/entity, and
flush-first raw-disconnect/heartbeat teardown. The sim is never
throttled; T5b1 ingress, movement semantics, and the outbound queue
are reused unchanged.

#### 7.4.1 Presence viewer reverse index

PresenceRegistry gains the gateway-owned ephemeral reverse index
`entity -> currently-visible session IDs` alongside the existing
per-session `entity -> NetEntityID` / `NetEntityID -> entity`
tables, all mutated atomically under the SAME registry lock:
Activate adds the owner sid as viewer of its own EntityID (the owner
is therefore a viewer of its own entity and receives reconciliation
205s); EnsureVisible adds sid on each new mapping; HideVisible
removes sid; Deactivate removes sid from EVERY entity it sees.
Empty reverse sets are deleted; no ghost viewer survives
Deactivate. New read-only APIs (exact names flexible) —
`Viewers(entity)`, `VisibleEntities(sid)`, `VisibleHandle(sid,
entity)`, `Controller(entity)` — return sorted numerical copies;
no internal map escapes. Every 204/205/206 uses the recipient
session's current NetEntityID; `uint32(netID)` conversion happens
ONLY at the protocol encoder boundary, never derived from
sim.EntityID, characterID, or array/cell indexes.

#### 7.4.2 Entity presentation and wire positions

Kind/Proto/current presentation come from a narrow injected HOT
IN-MEMORY seam (`EntityPresentation` + `EntityPresentationSource`
with `Entity(entity)` and `EntitiesInCell(cell)`; race-safe,
non-blocking, non-PG). `EntitiesInCell` returns unique EntityIDs
sorted ascending whose positions actually map to that cell, as
copies. There is NO production fallback kind/proto (no `0`, no
`player`, no characterID mapping): missing presentation is an
internal world/presentation invariant, and T5b2 never queries Store
or PG for fanout. M9/M10 later supply real content. The single
frozen gateway conversion is `world.Vec3` float64 meters to
`proto.Position` int32 millimeters via `wireMM =
math.Round(meters * 1000)` per axis — no truncation, saturation, or
wrap; coordinates that do not fit int32 (including NaN/±Inf) are a
stable internal error (e.g. `ErrWirePositionRange`) that fails the
affected session closed/resync, never clamping authoritative state.

#### 7.4.3 Fanout runtime and event queue

One gateway `FanoutRuntime` implements `sim.MovementSink` and owns
visibility transport composition (no gameplay or movement rules).
Exactly one bounded event queue with `FanoutEventCapacity = 1024`,
one fanout pump goroutine, no per-event goroutine, no worker pool,
no arbitrary `func(*FanoutRuntime)` callback events: the private
typed union carries movement updates, bootstrap-session controls,
and remove-presence controls. `OnMovement` admits non-blockingly
from the sim owner goroutine (free slot admits, full drops the
NEWEST update immediately, closed drops) and never waits, sleeps,
spins, writes sockets, or takes Presence locks/calls
PresentationSource. A dropped movement event alters no sim,
disconnects nobody, allocates no seq/handle; a later authoritative
update or reconnect/baseline corrects state. Drops keep a bounded
atomic diagnostic count (e.g. `DroppedMovementUpdates() uint64`)
with low-rate sampled logging (`queue_full`/`closed`), but T5b2
adds NO Prometheus series and never logs every flooded packet.
Bootstrap/Remove controls are reliable: callers may wait a bounded
`FanoutControlTimeout = 1s` admission budget (internal constant, no
config); BEFORE successful publication, context cancellation /
admission timeout / Close may reject; AFTER successful publication
the event is authoritative — the caller waits ONLY for that event's
cap-1 completion signal (no waiter goroutine) and a later Close
never changes that event's definitive result. The pump/drain
remains responsible for producing exactly one result for every
admitted control. One queue is the visibility barrier: controls
order after earlier movements and before later ones, so no 205
precedes its bootstrap 204 and no stale 205 follows a 206. Shutdown
is idempotent: movements discarded, queued-but-never-admitted
control waiters receive `ErrFanoutClosed`, future movement dropped,
future control rejected, no send-on-closed panic, no restart
required. No control may be published after the closing runtime has
completed its final drain: admission holds a short admission-vs-close
synchronization (recommended: a small `sync.RWMutex` with a `closed`
flag used ONLY around event admission/Close transition —
admission takes read ownership, checks closed, waits up to
`FanoutControlTimeout` for queue publication, releases after
publication, then waits only for event completion; Close takes
write ownership, marks closed, closes done, releases, then waits
for the pump — so Close waits at most the already-frozen bounded
control-admission interval and concurrent admissions still share
read ownership instead of serializing behind one 1-second mutex
wait). `OnMovement` stays NON-BLOCKING and MUST NOT acquire that
gate in a waiting mode (use `TryRLock` or another race-free
immediate mechanism): runtime open + immediate admission
ownership → existing select/default queue send; closing/closed or
gate unavailable → drop immediately counted as closed; queue full
→ drop immediately counted as queue_full. After `Close()`
completes, no future movement event may be left stranded in the
event channel.

#### 7.4.4 Readiness and bootstrap

Presence activation is NOT visibility readiness: the pump owns an
ephemeral ready-session set, and a committed Presence starts NOT
ready (its AOI subscriptions exist, but the M10 baseline may carry
zero live entities, so the client may not even know its own handle
1). Until BootstrapSession completes, movement fanout ignores that
session — otherwise 205 could precede 204. Successful enter order
is 217, baseline, physical 219, CompleteEnterWorld, Presence
Activate, `Fanout.BootstrapSession`, ready=true, handler return;
bootstrap 204s are ordinary post-IN_WORLD traffic under outbound
budgets, ACK flow, and slow-client handling (not baseline
exemptions). The staged interface may therefore take bootstrap
context (`CommitEnter(ctx, sid)`); WorldSessionRuntime owns the
composition with no second public bootstrap step. Bootstrap reads
the PresenceSnapshot, unions PresentationSource over the 49 cells
in canonical order plus the mandatory own entity (missing own
presentation is internal), and emits `204 entity_create` (never
203/218/220; M10-T4 still owns the real baseline) in EntityID
ascending order — own first only if naturally first; own keeps
pinned handle 1 and still gets its 204 because the client has not
seen the mapping. Non-owned entities use EnsureVisible handles
(new allocations use that exact handle). 204 is reliable
`TryCritical` traffic, never TryState/SendCritical/raw writes, and
the pump never waits for physical completion. Joining-session
bootstrap failure (missing presentation, wire range, handle
exhaustion, critical saturation, closed outbound, other invariant)
fails that session closed with ready=false and a BootstrapSession
error; WorldSessionRuntime rolls back Presence + staged entity
through the post-219 path with no contradictory 202, and no
compensating 206s are sent to the dying socket. Only AFTER the
joining bootstrap succeeds is the new controlled entity exposed to
other ready AOI subscribers (EnsureVisible + 204 each); one
existing viewer's failure closes/resyncs only that viewer, never
the joined source. Non-ready subscribers receive nothing.

#### 7.4.5 Movement fanout

Each MovementUpdate derives its authoritative cell from
`world.CellForPosition(update.Position)` (invalid = internal
invariant; no client data). The controlled-entity reverse index
(`EntityID -> owner sid`, no scans, no casts) routes ownership: a
cell change runs `UpdateCenter(owner, newCell)` BEFORE new viewer
computation so owner AOI follows authoritative position, while a
same-cell move causes no subscription churn. The owner's full
visible set then reconciles against the new, district-filtered
coverage (at most 49 cells). Retain the intersection, including
the owner. Send 206 with the old handle captured before
`HideVisible` for departures. In streamed worlds (§4.6) introduce
each newly subscribed cell with a full 203 including any retained
handles in that cell. Reserve new handles privately, admit the 203
before exposing new mappings to other producers, then send the
initial visual stats and 220 as applicable. Never duplicate that
introduction with 204. Use 204 for new subjects on retained cells
and for non-streamed sessions. All changes remain deterministic
and PG-free. Movement-driven viewer
reconciliation uses ready Subscribers(newCell) vs ready
Viewers(entity) with the same 204/206/retain rules (owner included
via its center update). The update that creates visibility sends NO
redundant 205 — the 204 already carries authoritative
position/yaw/speed. New 204s use PresentationSource Kind/Proto
with MovementUpdate.Position/Yaw/Speed (never older snapshots);
missing presentation for a required create is an internal
invariant — fail the recipient closed, never 205 without 204. All
set operations are deterministic (session IDs / EntityIDs
ascending, cells canonical); every frame is encoded per-recipient
with that session's handle (same entity may be 4 to A and 17 to B);
Presence locks are never held across TryCritical/TryState/source
calls; one pump serializes ready/throttle/ordering state.

204 uses TryCritical (visibility transitions are reliable); every
visibility-retiring 206 MUST first invalidate the queued predecessor
state, then admit, then retire — exact order with the OLD handle
captured before `HideVisible` (frozen v0.3.24):

```text
capture old NetEntityID H
key = StateKey{ Kind: OpcodeEntityMove, ID: uint64(H) }
CancelState(key)
TryCritical(206 using H)
HideVisible(...)
clear throttle epoch
```

Interpretation: `Canceled` → the stale queued 205 is gone and the
206 may proceed; `InFlight` → that 205 already owns physical writer
serialization and MUST physically complete before the later 206 can
write, so the 206 may proceed; `NotQueued` → the 206 may proceed;
`Closed` → retire the mapping because the recipient already
requires resync. Because one FanoutRuntime pump is the sole M4
producer of 205 visibility state for that recipient/entity, no new
same-key 205 can race between cancellation and 206 admission. No
coarse queue flush; no cancellation of unrelated entity state.
Critical failure of the 206 still retires — the recipient is
already failed closed and reconnects/resyncs; never preserve a
stale handle for a dying socket. `204` ordering is unchanged
(v0.3.24): `204` is critical and any later `205` is state, so
critical-first scheduling already guarantees a `204` cannot be
overtaken by a later `205` — only the terminal `205 → 206`
direction needs the targeted invalidation above. New-handle 204 admission failure retires the handle via
HideVisible (never reused) and fails the recipient; own-handle
failure closes/resyncs the owner without HideVisible(own). 205 is
coalescible state via `TryState(sid, StateKey{Kind:
OpcodeEntityMove, ID: uint64(recipientNetID)}, ...)` — never
sim.EntityID/characterID keys. `StateDropped` changes nothing
(session alive, mapping kept, later movement corrects; metrics
record it); `StateClosed` stops targeting that recipient (transport
cleanup owns Presence removal). 205 carries the converted
authoritative position, update yaw/speed, and
`LastProcessedInputSeq` equal to the update anchor for the
CONTROLLING session but 0 for every other viewer. MovementUpdate
Position/Yaw/Speed/Tick always come from the sim event, not the
presentation snapshot. 205 emission is capped at
`MovementFanoutMaxHz = 10` per recipient/entity visibility epoch
via tick stride `max(1, (tickHz+9)/10)` (20→2, 60→6, 120→12,
7→1; no wall clock): first-205-allowed state per epoch, then
`currentTick - lastSentTick >= stride` in wrap-safe modulo-u32
arithmetic. A 204 does not count as a 205 (first later update may
still 205); epochs reset on handle retirement; the owner obeys the
same 10 Hz cap with cumulative anchors across skipped ticks.
A stop or turn may be the last input for an indefinitely idle player.
If the stride suppresses a zero-speed sample, keep the newest one per
recipient and visibility epoch until the next eligible simulation tick.
A newer movement supersedes it and retirement or remapping discards it.
Drive this check from a non-blocking end-of-step signal through the same
ordered fanout queue. The original owner-only input anchor and position
are unchanged. Charge the actual emission tick against the rate limit.
At a §10.2 movement cutoff flush any remaining deferred stops, including
the stop of a moving entity, in FIFO order before any new controls.
Only this final zero-speed sample may bypass the stride. Charge it to
the current public tick and retain ordinary rate limits on resumption.
Normal state shedding under pressure still applies.
Discontinuous remaps (gates, spell teleports and respawns) cancel
stale queued motion and force a fresh position as in §9.5.1l L5.
An ordinary crossing retains the usual rate cap. Serialize the
public membership changes caused by movement, relocation and
object lifecycle with dependent combat effects. Use only bounded,
nonblocking outbound admission in these operations. Never wait for
a physical write, a terrain sender or storage during a transition.

#### 7.4.6 Lifecycle with fanout

`WorldSessionRuntime` requires the same `FanoutLifecycle`
(BootstrapSession/RemovePresence; no second instance; recording
fakes where fanout is not under test). `CommitEnter(ctx, sid)`
activates Presence (still after 219 + CompleteEnterWorld) then
bootstraps; bootstrap failure deactivates Presence, clears
source-session fanout bookkeeping with ready=false, retains staged
entity metadata, and returns — the existing post-219 path then
aborts the entity and rolls back the binding with the connection
failed closed. Existing viewers learn a new entity only after its
source bootstrap succeeds, so failed joins pollute nobody. Normal
exit is verify-Presence → downstream flush → sim remove →
`Fanout.RemovePresence` → Presence deactivate → caller
CompleteLeaveWorld, with the durable barrier still first:
downstream failure changes nothing (no 206, retry); pre-mutation
sim-remove failure skips fanout entirely (retry-safe). RemovePresence
is ordered after earlier movements: the source goes not-ready,
other ready viewers get 206 with mapping retirement, the source
gets no own-206 and its throttle clears. No future MovementUpdate
can exist after sim removal, so no stale 205 follows. The healthy
queued RemovePresence path remains the SOLE normal cleanup owner:
source not-ready, source/entity throttle cleared, 206 to ready
observers, old observer handles retired, source ready cleared.

Fanout local-state locking (v0.3.24): the normal pump remains the
sole DECISION executor of visibility, but the pump-only `ready` and
`throttle` maps gain ONE short fanout-local metadata mutex because
the emergency primitive below may run outside the pump. The mutex
protects ONLY `ready` and `throttle` and is NEVER held across
Presence calls, PresentationSource calls, TryCritical/TryState,
socket close, or event admission waits — no broad fanout lock.

Emergency fanout-state invalidation (v0.3.24): the fanout runtime
exposes a narrow synchronous local-state primitive — conceptually
`ForgetSession(sid)` or `FailClosedSession(sid)`, exact naming
flexible — that is idempotent, performs NO socket I/O, NO Presence
operation, NO PresentationSource call, NO event enqueue, removes
`ready[sid]`, removes every throttle entry whose recipient sid ==
sid, and works even while the fanout runtime is closing/closed. It
does NOT replace the normal queued RemovePresence path.

If sim removal SUCCEEDED but the reliable `Fanout.RemovePresence`
FAILED before cleanup could complete, the `WorldSessionRuntime`
fallback MUST snapshot currently indexed viewers and, for each
affected viewer including the source, fail/CloseNow the transport
(as already required) plus call the emergency invalidation for
that viewer sid; for each non-source viewer it additionally retires
the removed entity's Presence mapping; then it continues with
source `Presence.Deactivate`. After the fallback no affected
closed session retains `ready=true`, 205 throttle metadata, or an
addressable removed-entity handle. The removed sim entity is never
resurrected. Takeover order is
old flush → old sim remove → old fanout remove → old deactivate →
old CompleteLeaveWorld → old kick → new stage/219/Presence/fresh
bootstrap epoch; old handles never transfer, and flush/remove
failure leaves old fanout/presence/binding unkicked with the new
bootstrap never begun.

#### 7.4.7 Raw disconnect and heartbeat

ServeHTTP teardown replaces unconditional `Registry.Remove` with
reaper-aware cleanup. One narrow `SessionReaper{Registry, Presence,
WorldExit}` (same WorldSessionRuntime composition as
leave/takeover; never normal-126 handling) owns unexpected
disconnect, stale cleanup, and detached-session retry: stop
outbound, guard on `LockAccount` for authenticated sessions with
re-read serialization (safe against concurrent leave/takeover/
delete/enter/read-error/sweep/kick causes; no double destructive
WorldExit, no panic), then for no-Presence sessions (CONNECTED,
AUTHENTICATED, rolled-back SELECTED) plain `Registry.Remove`; for
still-owned IN_WORLD + character + active Presence, `WorldExit`
over a fresh `context.WithTimeout(Background,
DisconnectCleanupTimeout = 5s)` (never the dead request context).
Successful raw cleanup order is stop outbound, cancel auth timer,
guard, WorldExit, CompleteLeaveWorld, Remove, release. WorldExit
failure before destructive cleanup retains session binding,
Presence, entity, and fanout with the dead transport for the next
sweep or legitimate takeover — never orphaning world state. If
CompleteLeaveWorld then fails with world already gone, force
Remove and log the invariant. Heartbeat preserves Ping/Pong 15 s,
`PresenceHeartbeatTimeout` 30 s, 30 s sweep cadence, plus bounded
`HeartbeatPingTimeout = 15s` (no config fields). A gateway-local
`Pinger{ Ping(ctx) error }` seam (NOT on session.Connection)
backs `wsConnection.Ping` via coder/websocket v1.8.15, whose
control frames bypass opcode/seq/tick/ACK/queue/writer-gate. One
ping loop per accepted WebSocket, ending with the connection: each
15 s pulse pings only WITH active Presence (pre-world baseline
never pings); Pong success touches heartbeat at injected Now
(application frames do not count; auth TokenExp/deadline untouched;
rate buckets untouched); ping failure CloseNows without touching,
leaving authoritative cleanup to the reaper; post-deactivation
TouchHeartbeat-not-found is normal convergence. The 30 s sweep uses
sorted `StaleSessions(Now())`: CloseNow live conns, reap each,
retain-then-retry on WorldExit failure. Presence without a session
entry is a loud internal invariant. One `TransportLiveness`
(Presence + Reaper + NowFunc + ticker factory) owns the sweep AND
every started per-connection Ping loop strongly enough that
`Close()` can stop them (v0.3.24; exact representation flexible —
e.g. a `pingers` map of idempotent `{stop, done}` loop handles).
`StartPinger` under the existing liveness mutex: if closed, start
NO ticker, start NO goroutine, and return an idempotent no-op
stop; otherwise register the loop, account for it before releasing
the mutex, and start exactly one goroutine. A session never has
two simultaneously registered Ping loops; a completed/stopped loop
removes itself from the registry safely. `Close()` marks liveness
closed atomically under the mutex, stops the stale-sweep loop,
snapshots/stops EVERY active registered Ping loop, prevents any
future `StartPinger` from creating another loop, then waits for
the sweep + all Ping loops to exit, and returns — without
requiring the WebSocket transport itself to close first, and
without reaping/closing the active sessions merely to stop
liveness. The per-connection returned stop and global `Close()`
may race; both are idempotent with no close-of-closed-channel,
no WaitGroup misuse, no double ticker-stop panic, and no goroutine
leak. After global Close begins, no positive WaitGroup Add may
race a zero-count Wait: mutex/lifecycle ordering prevents
`StartPinger` from adding after closed (splitting sweep and pinger
wait groups is allowed). Server takes it as optional/explicit composition
(nil keeps frame/auth/ACK tests world-free), gains idempotent
`Close()` for the sweep goroutine, stops the per-conn ping loop in
teardown, and takeover CloseNow ends the old ping loop (heartbeat
keyed by old sid cannot touch the replacement).

#### 7.4.8 T5b2 non-scope (binding)

No `internal/proto` or `testdata/protocol` changes (existing
204/205/206 layouts exactly); no store/persist/migrations/queries
changes (in-memory injected presentation); no config changes
(constants are `FanoutEventCapacity` 1024, `FanoutControlTimeout`
1 s, `MovementFanoutMaxHz` 10, `HeartbeatPingTimeout` 15 s,
`DisconnectCleanupTimeout` 5 s); no `cmd/serve.go` bootstrap
(Keycloak/PG/WorldSource/SIGTERM stay M10–M12); no new
dependencies; no new Prometheus family (existing metrics only);
no M5 gameplay; no M10 real-baseline replacement (204 bootstrap
bridges to M10-T4); `outbound.go` gains ONLY the narrow v0.3.24
targeted state-cancellation operation (§7.1.13) — no second queue,
no new metric, no seq/ACK change.

T5a exposes only a narrow no-op-by-default observer seam — sufficient
to observe queue depth messages/bytes per lane, state dropped, state
coalesced, session slow-drop reason, and (T5b) current ACK lag — so T5b
attaches Prometheus without rewriting queue internals; the core queue
does not import Prometheus.

The internal-delivery rule is unchanged in spirit: sim→gateway channels
are bounded with defined overload behavior (shed newest movement first,
never critical events; count + log). Cell-owner goroutines MUST NOT
block indefinitely on gateway delivery; critical-lane saturation fails
closed by disconnecting/resyncing the affected sessions rather than
dropping the event or stalling the simulation. Unbounded queues are a
spec violation.

### 7.2 Presence, AOI subscriptions, handles, and inbound limits
(frozen, v0.3.21)

This section freezes the gateway-owned ephemeral world-session core
(M4-T5a). It is transport-independent infrastructure: registry/index
primitives only. Real gateway↔sim runtime integration (movement
ingress, Ping/Pong scheduling, 204/205/206 fanout, lifecycle hooks)
belongs to M4-T5b, which composes these primitives without
reimplementing them.

#### 7.2.1 Gateway ownership boundary

Sessions, presence, visibility handles, AOI subscriptions, heartbeat
state, and inbound rate limits are gateway-owned ephemeral state. The
sim owns `EntityID`, authoritative positions/cells, and
movement/gameplay rules. The gateway owns `SessionID`,
`CharacterID ↔ active world session` binding, session-local
`NetEntityID`, which cells each session subscribes to, which entities
each client currently knows, rate-limit state, heartbeat state, and
wire fanout. The gateway MUST NOT implement movement/gameplay rules.

#### 7.2.2 Presence vs session registry

The existing `session.Registry` remains authoritative for session
lifecycle, connection, sub/account/character binding, and `IN_WORLD`
state. Presence does NOT duplicate `session.Connection`, `TokenExp`,
auth state, or account state. Although older §7 prose describes
presence as `charID → {conn, currentCells, heartbeatAt}`, the
implementation-normalized shape is frozen as
`charID → {sessionID, entityID, AOI cells, heartbeatAt, visibility,
rate state}`. Connection lookup remains through `session.Registry`;
there is no torn duplicate connection ownership.

#### 7.2.3 Presence epoch

A presence record exists only for one active world-presence epoch.
Conceptually:

```go
type PresenceSnapshot struct {
    SessionID   session.ID
    CharacterID int64
    EntityID    sim.EntityID
    CenterCell  world.CellCoord
    Cells       []world.CellCoord
    HeartbeatAt time.Time
    OwnNetID    NetEntityID
}
```

Exact Go names may differ. Snapshots are immutable copies: mutating a
returned slice MUST NOT mutate registry state, and no API returns a
mutable internal map, slice backing array, handle-table pointer, or
token-bucket pointer.

#### 7.2.4 Activation identity and atomicity

Activation requires `SessionID != 0`, `CharacterID > 0`,
`EntityID != 0`, and a valid center `CellCoord`. Malformed identity is
rejected before mutation with stable `errors.Is`-compatible errors.
While active, at most one presence exists per `SessionID`, per
`CharacterID`, and per controlled `sim.EntityID`; the three indexes
are maintained atomically under one registry lock. A conflict is an
error with zero partial mutation — the registry MUST NOT silently
replace another presence. M4-T5b owns lifecycle/takeover ordering
before activation. `Activate` is only the ephemeral registry
primitive: it does NOT change `session.Registry` state, add a sim
entity, load PG, send a baseline, send `world_ready`, or write a
WebSocket.

#### 7.2.5 Deactivation

`Deactivate(sessionID)` atomically removes the session, character,
and controlled-`EntityID` index entries, all AOI subscriptions, all
session-local visibility mappings, heartbeat state, and rate-limit
state. It returns/copies enough prior state for tests or later
cleanup if useful. Unknown sessions report a stable
`ErrPresenceNotFound` (frozen choice: explicit not-found, never a
silent divergent no-op in one path and an error in another). No
partially retained subscriber entries may survive.

A new world-presence epoch gets a fresh `NetEntityID` namespace and
fresh rate-limit buckets: handles from an old/disconnected/replaced
session NEVER carry into the new session, and rate state is never
persisted across reconnect/restart (accepted MVP ephemeral-state
tradeoff).

#### 7.2.6 Base AOI rule

The §4 MVP AOI is frozen as `CellSizeMeters = 32`,
`DefaultAOIRadiusMeters = 96`, cell radius 3. The T5a base AOI is the
Chebyshev 3-cell neighborhood around the center cell
(`dx = -3..+3`, `dz = -3..+3`): exactly 7×7 = 49 cells. This matches
the existing "3-cell radius" language. `INTERIOR` volumes, portal AOI
remaps, classic/procedural world sources, and terrain visibility are
NOT implemented here (M10 owns those); T5b/M10 may later provide an
AOI policy override while preserving the same subscription-registry
API, for which the exact-49 base policy keeps portal/remap
composition possible.

All returned AOI cell slices use canonical ordering (`CellCoord.X`
ascending, then `CellCoord.Z` ascending — never Go map order). For
center `{0,0}`: first `{-3,-3}`, last `{3,3}`, length 49. Negative
coordinates behave identically. A center within 3 cells of
`math.MaxInt32`/`math.MinInt32` cannot represent the full AOI: the
registry MUST NOT wrap coordinates and MUST return a stable
`ErrAOICellRange` (or equivalent) from activation/update with zero
registry mutation, even though real world coordinates should never
approach it.

#### 7.2.7 Subscriptions and deltas

The registry maintains both directions atomically:
`session → subscribed cells` and `cell → subscribed session IDs`,
with no duplicate membership. Conceptually:

```go
UpdateCenter(sid session.ID, center world.CellCoord) (SubscriptionDelta, error)

type SubscriptionDelta struct {
    Entered []world.CellCoord
    Exited  []world.CellCoord
}
```

The session's full new cell set is the 49-cell base AOI around
`center`. When the center does not change, both lists are empty and
the reverse index is untouched (no churn). Churn reference points
(mandatory tests): `{0,0} → {1,0}` yields exactly 7 entered / 7
exited (42 overlap); `{0,0} → {1,1}` yields exactly 13 entered / 13
exited (36 overlap); a sufficiently distant jump yields 49 entered /
49 exited. `Entered` and `Exited` are individually canonical
(X ascending, Z ascending).

`Subscribers(cell)` (or equivalent) returns unique live presence
session IDs sorted numerically ascending, as a copy: no mutable
subscriber map escapes, and mutation of the result cannot affect the
registry.

#### 7.2.8 Session-local NetEntityID handles

The gateway owns:

```go
type NetEntityID uint32
```

with `0` invalid/reserved. Handles are session-local only, never
persisted, never equal-by-definition to `sim.EntityID`, and never
obtained by `uint32(simEntityID)` truncation. Protocol codecs continue
to use raw `uint32`; T5b converts `NetEntityID` to `uint32` only at
the wire boundary. At presence activation the controlled
`sim.EntityID` is bound immediately to `NetEntityID(1)`, pinned for
the lifetime of that presence epoch (AOI churn never removes it).
Subsequent visible entities receive 2, 3, 4, … per session,
monotonically, with no reuse during one presence/session lifetime:
when a non-owned entity leaves visibility its forward and reverse
mappings are removed but its numeric handle is retired forever, so a
later re-entry allocates a NEW larger handle. This prevents a delayed
old packet from aliasing a new visibility epoch.

`MaxUint32` MAY be allocated once; the next required allocation
returns a stable `ErrNetEntityIDExhausted` (or equivalent) — never
wrap to 0, never reuse. T5b fails/resyncs the affected session rather
than inventing an alias.

Conceptually:

```go
EnsureVisible(sid session.ID, entity sim.EntityID) (net NetEntityID, created bool, err error)
HideVisible(sid session.ID, entity sim.EntityID) (NetEntityID, bool, error)
ResolveHandle(sid session.ID, net NetEntityID) (sim.EntityID, bool/error)
```

Rules: already-visible → same handle, `created=false`; new →
fresh handle, `created=true`; unknown presence or invalid `EntityID`
→ error. Hiding a visible non-owned entity removes the mapping and
returns the retired handle; an absent entity is a no-op/not-visible
disposition (frozen clear semantics, no partial mutation). Hiding the
session's own controlled `EntityID` while presence is active is a
stable `ErrOwnEntityVisibility` (or equivalent); the own mapping
disappears only on full `Deactivate`. `ResolveHandle` maps `0` to
invalid, currently-visible handles to their entity, and
retired/stale handles or other sessions' handles to not-found — the
future target-handle gate for opcodes such as attack/use/trade (T5b
maps stale client handles to `202 invalid_handle`; T5a has no wire
use). The SAME sim `EntityID` visible to two sessions normally maps
to different handles per session (mandatory test): there is no global
wire entity ID. The handle table is the authoritative list of
entities the client may currently address; T5b MUST NOT resolve
target handles through a global cast/index bypassing it.

Incremental visibility ordering for T5b: on becoming visible,
allocate the handle, then `204 create` comes before any later `205`
for that visibility epoch; on visibility end, `206 remove` uses the
still-known old handle, then the mapping is retired. T5a sends none
of 203/204/205/206 and owns the API shape that makes this ordering
possible: `203 cell_snapshot` remains the M3/M10 baseline/full-cell
snapshot, `204 entity_create` is incremental entry into a live
session's visibility, `205 entity_move` is authoritative movement for
an already-visible entity, `206 entity_remove` ends visibility and
invalidates the handle. T5a does NOT invent entity-presentation
metadata (`204 EntityEntry` kind/proto/position/angle/speed
registries remain with the real entity-presentation/world layer).

#### 7.2.9 Per-character inbound rate limits

The frozen Store/config-independent gateway policy is:

```go
type RateLimitPolicy struct {
    MovePerSec   int
    IntentPerSec int
}
```

Production T5b derives it from the existing
`config.RateLimits.MovePerSec`/`IntentPerSec` (defaults 10/10, env
`VOX_RATE_MOVE_PER_SEC`/`VOX_RATE_INTENT_PER_SEC`); T5a adds no new
config field and imports no config package. Policy validation:
`MovePerSec > 0` and `IntentPerSec > 0` (no new upper bound — config
defines none). Each active presence owns exactly two independent
token buckets (movement; general gameplay-intent): a movement flood
never consumes intent budget and vice versa. For rate R, capacity is
R tokens and buckets start full, so the maximum immediate burst is
one second of configured traffic. Refill is continuous at R
tokens/second up to capacity, computed lazily from an explicitly
supplied `time.Time now` (no goroutine/ticker; fractional refill held
internally; tests stay deterministic). One accepted request consumes
exactly 1 token; below 1 token the request is denied without going
negative and without disconnect (T5b maps denial to
`202 error{rate_limited}`).

Reference behavior at `MovePerSec = 10`: at T0 ten immediate moves
are allowed and the 11th denied; at T0+100 ms exactly one token has
refilled so one request is allowed and the immediate next denied
(mandatory test). If `now` precedes the bucket's previous timestamp,
elapsed is 0: no tokens are minted and the internal timestamp never
moves backwards. Frozen opcode ownership for T5b wiring: `102 move`
charges the movement bucket; `103..120` gameplay intents charge the
general intent bucket; `100/101` auth, `121..124`
character/lifecycle, `125` ACK, and `126` leave_world are NOT charged,
so rate limiting can never block reauthentication, leaving the world,
or ACK flow. Rate denial precedes downstream gameplay: denied → `202
rate_limited` with no sim/gameplay handler invocation (T5a supplies
only the decision primitive). Migration-queue saturation stays
separate: bucket deny → later `202 rate_limited`, while
`sim.ErrMigrationQueueFull` → later `202 retry`; ordinary `MIGRATING`
state is never `retry`.

#### 7.2.10 Heartbeat core

Presence stores `HeartbeatAt time.Time`, with the initial value
supplied at activation; T5a runs no heartbeat goroutine. Frozen
runtime constants (§7 preserved): WebSocket Ping/Pong cadence 15 s,
dead-presence sweep 30 s; the core timeout constant is
`PresenceHeartbeatTimeout = 30 * time.Second` (T5b wires scheduling).
`TouchHeartbeat(sid, now)` advances only when `now` is strictly after
the current value — equal/older timestamps are no-ops, so a regressed
clock never moves heartbeat backwards. `StaleSessions(now)` reports
presences with `now >= HeartbeatAt + 30s` (boundary inclusive; `now <
HeartbeatAt` is never stale), returning session IDs sorted ascending
as a copy. The query performs no teardown and deletes nothing — T5b
owns close/delete. Heartbeat is transport liveness only: it advances
no sim tick, extends no auth token (the M3 90 s authorization
deadline stays independent), and touches no rate, AOI, or gameplay
state.

#### 7.2.11 Concurrency and determinism

Unlike sim entity mutation, the registry MAY be touched concurrently
by WebSocket read handlers, the future heartbeat runtime, the future
AOI fanout, and disconnect cleanup, so it MUST be race-safe (a single
short mutex/RWMutex over metadata is appropriate). The lock MUST NOT
be held over socket writes, sim calls, PG calls, sleeps, or external
callbacks (T5a performs none of those anyway). Every public
collection derived from maps MUST be sorted (AOI cells, entered,
exited, subscriber IDs, stale IDs, visible-handle snapshots if
exposed) — no map-order flakes.

#### 7.2.12 T5a non-scope (binding)

T5a adds no Redis/NATS/Kafka/gRPC/protobuf; the single-process
in-memory design stands. T5a builds registry/index primitives only:
no sim→gateway fanout channel, no `Engine.Run`/`SubmitMove`
ownership change (no broad Engine mutex shortcut), no
`sim.MovementSink`/`gateway.OutboundProducer`/`TryState` wiring, no
WebSocket changes (`server.go`, `outbound.go` unchanged; no Ping/Pong
runtime, no handler-chain change), no protocol changes
(`internal/proto` and `testdata/protocol` unchanged; no new
fields/opcodes/`msg_version`), no `session.Registry`/`session.entry`/
`session.Snapshot` mutation (linked by `session.ID` only), no
`store`/`persist`/migration/query changes, no sim production changes
(may import `sim.EntityID`, `world.CellCoord`, `session.ID` only),
no config changes, no new Prometheus series, and no new third-party
dependencies (`go.mod`/`go.sum` unchanged). T5a sends no 204/205/206
and implements no 102 handler, no 202 mapping, and no gameplay.

## 8. PostgreSQL schema (authoritative; migrations via goose, queries via sqlc)

Tables (D4; M59 property names in parens where ported):
- `accounts(id, keycloak_sub TEXT UNIQUE NOT NULL, email CITEXT, created_at)`;
  no passwords anywhere — credentials, reset, registration, and mails live in
  Keycloak. First login with an unknown `sub` auto-provisions a row, then
  in-game character creation applies (max 2 chars, §13.3).
- `characters(id BIGINT, account_id FK → accounts, slot SMALLINT 0/1,
  name CITEXT, gender SMALLINT, face JSONB,
  might/intellect/stamina/agility/mysticism/aim SMALLINT,
  karma INT, hometown TEXT,
  pos_x/pos_y/pos_z BIGINT (millimeters, fixed-point — same units as the
  wire `pos`, NOT `POINT` which is 2-D),
  vitals JSONB {hp,base_max,max,mana,max_mana,vigor,threshold,stomach},
  advancement JSONB {adv_points, adv_timer_due, gain_chance, school_casts},
  flags INT (murder/outlaw/safety/pk bits),
  revision BIGINT (D7, §8.1), created_at, updated_at, deleted_at NULL)` —
  soft-delete keeps corpses/audits consistent.
  Uniqueness via partial indexes (migrations use `CREATE UNIQUE INDEX
  ... WHERE deleted_at IS NULL` — partial uniqueness is NOT an inline
  table constraint): `chars_acct_slot_uidx ON characters(account_id,
  slot)`, `chars_name_uidx ON characters(name)`. The slot index enforces
  the 2-char limit **transactionally** (no app-level race); the name
  index lets deleted names be reused while live names stay globally
  unique. Display-name rules DECIDED (§9 creation rule).
- `character_spells(character_id, spell_id INTEGER FK →
  spell_protos(id), ability SMALLINT 1–99, atrophy_flag BOOL)`,
  `character_skills(character_id, skill_id INTEGER FK →
  skill_protos(id), ...)` — PK(char, id). The valid 1..65535 namespace is
  guaranteed by the referenced catalog PK rows themselves; no separate
  SQL domain exists or is required.
- `item_instances(id BIGINT, proto INT FK → item_protos (CHECK 1..65535), qty INT, hits INT, enchants JSONB,
  revision BIGINT, created_at)` + `item_locations(item_id PK → instances,
  kind SMALLINT (0=inventory,1=ground,2=corpse,3=vault,4=container),
  character_id NULLABLE FK, corpse_id NULLABLE FK,
  container_item_id NULLABLE FK → item_instances,
  vault_region TEXT NULLABLE, pos_x/pos_y/pos_z NULLABLE BIGINT mm,
  slot TEXT NULLABLE,
  CHECK (
    (kind=0 AND character_id IS NOT NULL AND slot IS NOT NULL
      AND corpse_id IS NULL AND container_item_id IS NULL
      AND vault_region IS NULL
      AND pos_x IS NULL AND pos_y IS NULL AND pos_z IS NULL) OR
    (kind=1 AND pos_x IS NOT NULL AND pos_y IS NOT NULL
      AND pos_z IS NOT NULL
      AND character_id IS NULL AND corpse_id IS NULL
      AND container_item_id IS NULL AND vault_region IS NULL
      AND slot IS NULL) OR
    (kind=2 AND corpse_id IS NOT NULL AND character_id IS NULL
      AND container_item_id IS NULL AND vault_region IS NULL
      AND slot IS NULL
      AND pos_x IS NULL AND pos_y IS NULL AND pos_z IS NULL) OR
    (kind=3 AND character_id IS NOT NULL AND vault_region IS NOT NULL
      AND slot IS NOT NULL AND corpse_id IS NULL
      AND container_item_id IS NULL
      AND pos_x IS NULL AND pos_y IS NULL AND pos_z IS NULL) OR
    (kind=4 AND container_item_id IS NOT NULL AND slot IS NOT NULL
      AND character_id IS NULL AND corpse_id IS NULL
      AND vault_region IS NULL
      AND pos_x IS NULL AND pos_y IS NULL AND pos_z IS NULL)
  ),
  CHECK (container_item_id IS NULL OR container_item_id <> item_id)
  -- no immediate self-containment. Deeper ancestry cycles (A→B→A) are
  -- rejected by the sim/store transaction at move time, not by SQL.)`. One row in `item_locations` = one location: SQL itself makes
  “item simultaneously in inventory and corpse” impossible. No separate
  `corpse_items`/`vaults-item` tables.
- `corpses(id BIGINT, character_id FK, pos_x/pos_y/pos_z BIGINT mm,
  created_at, expires_at)`.
- `banks(character_id FK, system TEXT, balance BIGINT, revision BIGINT,
  PK(character_id, system))` (two systems like M59: Tos/Jasper-shared vs
  Kocatan — rename to world regions later).
- `ledger(id BIGINT, kind SMALLINT, actor_account_id NULLABLE FK,
  actor_character_id NULLABLE FK,
  CHECK (num_nonnulls(actor_account_id, actor_character_id) = 1),
  cpty_account_id/cpty_character_id NULLABLE FK (both NULL = system/mint,
  CHECK (num_nonnulls(cpty_account_id, cpty_character_id) <= 1)),
  amount BIGINT NULLABLE, qty INT NULLABLE, item_id NULLABLE FK,
  service_id INT NULLABLE FK, service_scope TEXT NULLABLE, listing INT NULLABLE,
  created_at)` — append-only money/item movements (trade/bank/vault/loot).
- `kills(id BIGINT, killer_kind SMALLINT (0=character,1=mob),
  killer_character_id NULLABLE FK, killer_mob_id INT NULLABLE FK →
  mob_protos, victim_kind SMALLINT, victim_character_id NULLABLE FK,
  victim_mob_id INT NULLABLE FK → mob_protos, pos_x/pos_y/pos_z BIGINT mm,
  created_at)` for advancement audit + karma/justice phase 2. One-of
  invariant enforced in SQL: kind 0 ⇒ character set + mob NULL, kind 1 ⇒
  mob set + character NULL, for killer and victim independently; no other
  kind values valid.
- Sanctions are account-scoped current state (enforceable pre-selection,
  surviving character switches; Keycloak identity maps to accounts; no
  history table in MVP): `bans(account_id BIGINT PK FK → accounts(id),
  reason TEXT NOT NULL, expires_at TIMESTAMPTZ NULL, created_at
  TIMESTAMPTZ NOT NULL DEFAULT now())` and identical `mutes(...)`.
  `expires_at NULL` = permanent until revoked; otherwise active while
  `expires_at > now()`; revoke deletes the row. No IPs, no
  character-scoped sanctions, no metadata.
- Indexes: characters(account_id), item_locations(character_id, corpse_id),
  corpses(expires_at), ledger(actor_character_id, created_at),
  ledger(actor_account_id, created_at), kills(victim_character_id,
  created_at). CHECK constraints on stat/ability ranges (1–50 creation /
  1–99 ability) so bad sim code fails loudly.
- sqlc: `queries/*.sql` → `internal/store/gen/`; migrations embed via
  `go:embed`; `voxilian migrate up/down/status`.
- Migration `0001` MUST enable the `citext` extension.

### 8.2 Prototype catalog tables (runtime content registry)

Seed files (YAML, versioned in repo) are the SOURCE; PG catalog tables
are the RUNTIME registry `voxilian seed` upserts into. Sim and gateway
read protos/listing IDs from an IMMUTABLE IN-MEMORY REGISTRY loaded
from PG at startup/world load — gameplay hot paths MUST NOT query PG
for prototype data (this also keeps combat/loot working under the §10
PG-outage grace). A reseed swaps a validated registry atomically.
The seed/runtime registry MUST also carry enough creation metadata to
back the M3 creation seam (§9): new-character eligibility, initial
ability value/rule, the free default spell stable ID, starter
Mace/Coins stable item protos, starter spawn/hometown, and the
blocklist/reserved-name policy. M9 decides the final source-file
schema; T3a stays independent from M9 by interface.

Wire-visible stable IDs are `u16` on the wire but MUST be `INTEGER NOT
NULL CHECK (id BETWEEN 1 AND 65535)` in PG — never `SMALLINT` (signed,
max 32767, allows negatives):

- `spell_protos(id INT PK CHECK 1..65535, school SMALLINT,
  level SMALLINT, mana INT, exertion INT, cast_ms INT, min_hp INT,
  outlaw BOOL, harmful BOOL, reagents JSONB, params JSONB, version INT)`
- `skill_protos(id INT PK CHECK 1..65535, division SMALLINT,
  level SMALLINT, exertion INT, params JSONB, version INT)`
- `item_protos(id INT PK CHECK 1..65535, kind SMALLINT, slot TEXT,
  base JSONB, version INT)`
- `mob_protos(id INT PK CHECK 1..65535, key TEXT UNIQUE (e.g.
  "orc_warrior"), level SMALLINT, difficulty SMALLINT, karma INT,
  atk JSONB, resists JSONB, spells JSONB, loot_tid TEXT, version INT)`
  — numeric IDs for ALL concrete prototypes (plus symbolic key), because
  the client must distinguish them on the wire (see `entityEntry.proto`,
  §6.3). Vendors ARE mob protos (NPC roles): `shop_listings.vendor_id INT
  FK → mob_protos.id, listing INT CHECK 1..65535,
  item_proto INT FK → item_protos, price BIGINT, qty INT,
  PK(vendor_id, listing))`.
- Version semantics (idempotency is exact, not "bump on run"): `version`
  is SOURCE-DEFINED per record. Re-running identical source data is a
  strict no-op (row untouched). A changed record MUST carry a newer
  `version`; seed refuses version rollback unless explicitly forced
  (`--allow-downgrade`, logged, admin-only).
- Shop-listing version ownership: listings are NEVER independently
  versioned or seeded. A vendor's complete `shop_listings` set is part of
  that vendor's `mob_proto` source record and inherits
  `mob_protos.version`. Any listing change for a vendor — add, remove,
  item, price, or qty — requires a newer vendor `mob_proto.version` (or
  explicit forced downgrade). On an accepted vendor version transition,
  its listing set is replaced transactionally as a whole; an empty
  incoming set removes all prior listings. Re-running the same vendor
  version with an identical listing set is a strict no-op; the same
  version with a different set is a version conflict. Listing order in
  source is not semantic; identity is `(vendor_id, listing)`.
  `--allow-downgrade` applies to the vendor proto and its listing set
  together.

`item_instances.proto` references `item_protos.id` (INT, range-checked);
character spell/skill rows reference `spell_protos`/`skill_protos` IDs.

#### 8.2.1 Source and runtime manifest (M9-T1)

Read the top-level `*.yaml` files in `VOX_SEED_DATA_DIR` in lexical
order. Each is one strict YAML document with `format: 1` and optional
`spells`, `skills`, `items`, `mobs` and `creation` sections. Reject
unknown fields, duplicate IDs or symbolic keys within a namespace,
missing references and nonpositive versions before opening a write
transaction. The numeric IDs of spells and skills follow the supplied
mechanics reference where available. Item and mob numbers are stable
Voxilian allocations. School numbers 1–6 correspond in order to the
six schools of the mechanics reference. These numbers must be mapped
explicitly to the distinct simulation karma domain in §9.3a.5.

Exactly one creation section specifies hometown, spawn in millimeters,
free Blink, starter Mace and 500 Coins, and reserved and blocked names.
Ability rows supply their own creation eligibility and starting power.
Store the profile under the free spell's parameters so that changing
the profile requires a version bump on that record. Store game-specific
typed parameters in the existing JSONB columns. Shop listings belong to
their vendor. No data migration or second catalog writer is required.

`seed --check` validates offline. A normal run writes one CatalogBatch
and reloads the repeatable-read registry. Compare every source record,
including JSON semantics and complete vendor listings, with its stored
value before publishing the registry. Never silently fall back to local
defaults if a record differs or is missing. IDs retired from the source
are not deleted by reseed and are not offered to new characters. A
downgrade is a logged operator action restricted to the catalog owner.
Rerunning an identical version never changes an existing row.

#### 8.2.2 Weaponcraft and utility data (M9-T8)

Use the 19 concrete skills registered by `CreateAllSkillsIfNew` in
the supplied `kod/util/system.kod`. ID 420 is an abstract default.
Use division 7 for the combined skill progression domain, separate
from the six spell schools. The individual definitions take precedence
over summary tables. In particular Dodge is level 2, Second Wind is
level 4, Disarm is level 6 and Slash uses Agility. Preserve Assess,
Thrust and Kick as level 50, excluded from offers, lessons and ordinary
advancement. Only these special records may carry the legacy exertion
values above 100 (Thrust 500 and Kick 2000). Use 10 as the fixed starting
power of each selectable level 1–2 skill. A level 50 definition never
authorizes a live action. Existing Blink and starter equipment metadata
remain independent of which skills the player buys.

Disarm is an automatic on-hit skill. It does not change the 105 payload.
Resolve Disarm (406) at most once on positive applied damage from an
accepted swing. Touch attacks have the same prerequisites as unarmed
attacks. Unarmed requires Brawling (450) at least 40 and uses Brawling
minus 100 as the modifier. A bow uses −90 and other weapons use the sum
of their family and quality Disarm modifiers. For skill S, agility A
and modifier M, roll a uniform integer 1–100 strictly below
`(((100-A)*S/100)+A+1+M)/10`, truncating divisions toward zero. A
success charges 10,000 exertion. A mob with no existing Hold loses
movement, attacks and casting for `clamp((S+M-level/2)/10,2,6)`
seconds. Do not refresh an existing Hold. Ordinary mana and other
expiry timers continue running.

For a surviving player wielding a weapon, roll 1–100 strictly below
`(S+1+M)/10` to drop it. Keep arena and death-protected weapons in the
pack even on a passing roll. Use one server-authorized Drop or Equip
operation on the victim, and charge 40,000 more exertion on admission.
Use the normal transfer receipt to publish inventory and ground changes.
Reject the secondary effect without leaving a hold if the bounded
worker cannot accept it. The swing and initial cost stand, including
if the later database write aborts. Never accept a client-supplied
target item, reroll or replay damage during transfer recovery.

#### 8.2.3 Player spell catalog (M9-T2–T7)

Use the active registrations in the supplied `kod/util/system.kod`
function `CreateAllSpellsIfNew`, resolving `SID_*` through
`kod/include/blakston.khd`. Include the definitions with a resolved
school of 1–6. This gives 150 spells in six files, with 29 Shal'ille,
26 Qor, 27 Kraanan, 28 Faren, 23 Riija and 17 Jala. Exclude staff
commands and internal conditions without a player school. Preserve
distinct IDs for named effects that share a resolution formula. Keep
the manifest self-contained. No runtime dependency on KOD resources.

Resolve inherited values from the concrete script up through its
parents. The registration and numeric script definitions take precedence
over summary tables. In particular `rescue.kod` assigns level 3.
Only Shatter (40) and Jig (30) override the zero BaseMaxHP minimum.
Silence spends 10 mana every second, and Feign Death spends 5 every
five seconds. These drains are independent of their initial mana costs.
Preserve the following spell parameters with the existing costs and
reagents in the catalog and PG registry.

* `target` is one of `self`, `player`, `combatant`, `mob`, `room`,
  `equipment`, `ground`, `corpse` and `wall`. Omission on existing
  version 1 records retains their original target rules. `effect`
  is a validated resolution key. With no source range, default to
  16 m for directed casts, 20 m for room spells, 32 m for bolts,
  3 m for ground and corpse interactions. Self, equipment and wall
  casts originate at the caster. Maintain the §9.7.4 wall geometry.
  Durations in the catalog are seconds, except explicit millisecond
  fields. Zero means instantaneous or governed by an effect formula.
* `drain` and `drain_ms` are recurring mana and interval, both zero
  unless sustained. Eavesdrop uses a 500 ms base plus 100 ms per
  complete ten power. `focus_bonus` defaults to 5 on ordinary attacks.
  Bolts have 10. Splash of Acid and Vampiric Drain have zero. Use the
  current Mana Focus power at application. `hinders` on Jala data is the
  school it counters. The hinder interaction matrix remains phase 2.
* The stat for acquisition and improvement follows the school mapping
  in §9.7.2. Set selectable level 1–2 spell power to 10 on creation
  and keep free Blink at 10. The eligibility rules in §9.7.6 apply.
  Swap additionally requires a known Riija spell above level 3 per
  `qorprst.kod`. Free Blink cannot satisfy that gate.
* Store reagent item IDs and whole positive quantities from each spell's
  recipe. The 27 ingredients include Herbs (4) and IDs 1001–1026.
  Process recipes independently of the order in which files are read.
  No client may choose a recipe, drain rate or success modifier.
* A registered effect can be data-only while its runtime is being
  integrated. Never accept a cost, begin a trance, roll advancement or
  report success for a cast with no active resolution path. Keep
  unimplemented effects visible in catalog coverage checks. Complete
  live application by effect family before the M9 exit, with explicit
  exceptions for guildhall access and the Jala hinder matrix.

#### 8.2.4 Equipment, ammunition and loot dependencies (M9-T13)

Load equipment before the bestiary. Both drop tables and merchant
listings resolve real item IDs. Include the 21 concrete weapon types
(14 melee, seven ranged), five ammunition types, eight body armor and
robe types, ten shields including faction variants and Torch, and the
headgear and modifiers in §7.4 of the mechanics reference. Include
ordinary foods, containers and the other items referenced by loot.
Use ID 1 for the existing Mace. Reserve 2001–2099 for additional melee
weapons, 2101–2199 for ranged weapons, 2201–2299 for ammunition,
2301–2499 for protective equipment and 2501–2599 for accessories.
Use 3001–3999 for supplies and 4001–4999 for enchanted consumables.
Keep the seven Forget potions in their existing range.

Use the supplied concrete script values and inherited combat values,
including base defense, damage reduction, spell modifiers, shield
blocking rules, weapon proficiency, family, quality and attack tags.
Family and quality choose the roll, and explicit attack tags choose
resistance matching independently. A practice or quest weapon with
zero attack damage cannot be used to cause damage in normal combat.
Use the lower initial hits endpoint as deterministic starting durability
for vendor, starter and generated equipment. Existing instances keep
their remaining hits. Use deterministic full-stack quantities for
ammunition. A stack is a single item in the quiver slot. A torch does
not supply Block. A bow cannot parry.

* Store optional typed combat metadata in the item base JSON. Validate
  ammunition compatibility, attack tags and numeric limits on load.
  The attack opcode stays 103 with its existing target. Toggle one
  ammunition stack between pack and quiver through item use (105).
  Bows use arrows, crossbows use bolts. No fallback to a melee roll.
* Use the bow's reach in meters capped at 96, its own spell modifier,
  and its hit bonus scaled by current hits divided by initial hits,
  capped at full durability. Use Fire (425), Bow (456), Aim and the
  90 damage factor. Strike with ammo damage plus the weapon's signed
  damage bonus, floored at zero before the ordinary damage formula.
  Arrows and bolts roll 1–5. Fire, silver and Nerudite arrows roll
  2–6. Fire adds the spell fire mask, silver rolls 5–10 versus undead,
  and Nerudite rolls 3–8 on a 10% shatter. Apply combined damage
  mitigation, including mixed armor rules, once.
* A failed attempt still arms the §9.1 cooldown. Validate aim, target,
  range, sight, current equipment and ammunition before charging.
  An accepted shot snapshots the ammunition and reserves one unit via
  the character and item consumption transaction. The shot pays the
  normal swing cost. No RNG, hit, advancement or damage can escape an
  aborted transaction. After a successful debit, recheck the target
  and current legal range and sight on the owner. A lost target or
  miss still spends the arrow. Use the captured profile on the final
  shot even when the quiver row was retired. Resolve only once per
  accepted receipt. Fence uncertain writes as in §8.3.

#### 8.2.5 Bestiary, treasure and services (M9-T9–12)

Use IDs 1001–1070 in class-name order for the 70 concrete creatures
in the supplied scripts. Exclude the graphics fixture, noncombat
obstacles, base faction template and service characters. The peaceful
Lich is a trainer. The hostile Lich is a boss. Cow, Dragonfly Pet, Evil
Twin and Reflection are summon-only, with no autonomous spawn slots,
loot or advancement. Use difficulty 1 for the noncombat Cow. Use the
original level, difficulty, karma, attack and resistance masks for
other creatures. Preserve inherited values including vulnerabilities
and spell resistances above 100. Map speed 0 to immobile, 1–8 to slow,
9–15 to normal and 16+ to fast. Apply the supported §9.7.7 AI traits.

Saltwind's three east-road encounters use a separate Young Rat (1071).
Its rating uses level 23 and difficulty 1. It shares the rat treasure
table and grants normal practice, kill credit and HP checks. It is
excluded from morph and summoning pools. Keep the original Giant Rat
(1027) for forms and apparitions only. The three spawn discs stay separate.

* Copy the caster chances to ID-ordered, independent draws per §9.7.7.
  For scripted attacks without a native mana pool start at 20. Raise
  any smaller pool to the most expensive listed spell's actual mana
  cost at power 75. Never distribute an unaffordable cast. Reserve
  ID 117 for Slitherbolt, an intrinsic monster and wand attack with
  shock and unholy tags, range 32, mana 10 and damage 12–19. It has
  no playable school, no player catalog row and no lessons.
* Load 38 nonempty treasure tables, with a consistent ordered list and
  enchantment parameters per TID. Normalize each supplied weight to
  floor(100 × weight / total), allocate the remaining percentage to the
  first entry, then multiply by 100 for §9.7.7 independent basis-point
  draws. Use fixed arrow stacks of 20, silver 10, Nerudite 5. For a
  coins_by_level entry omit min/max and use twice a uniform integer
  from floor(level / 2) through floor(3 × level / 2), with a minimum
  of two coins. Reserve this rule for the starter currency. All other
  quantities use explicit inclusive bounds.
* Author original spawn discs in meters. Keep hostile population out
  of Saltwind's protected core. Place low-level targets to its east,
  harder encounters further afield and dungeons in the negative X
  band. Use the same authored settlement and encounter footprints in
  both world modes. Leave Underworld arrivals clear of hostiles.
* Use IDs 2001–2099 for fixed service NPCs. Distribute lessons across
  the schools, including a Lich trainer, and weaponcraft. Offer every
  trainable ability. Exclude free Blink, abstract and level-50 entries.
  Supply local vendors of equipment, ammunition, food, reagents and
  containers, a bank with vault access, and a priest. Use §9.8.3
  authority and pricing. A merchant listing always refers to an actual
  sellable item and never to currency.

### 8.1 Persistence ordering and recovery (D7)

**PG materialized state is the recovery source of truth. The ledger is an
immutable audit trail, NOT event sourcing** — it cannot and MUST NOT be
used to reconstruct character state. Recovery = load materialized rows;
ledger is never replayed.

- Critical operations (death, trade accept, char create/delete, logout
  flush, +1 HP / +1% milestones, guild/faction phase-2 changes) update
  materialized state transactionally; whenever the operation produces
  ledger/audit rows, those rows commit in the SAME transaction — there
  are no meaningless ledger entries for pure-state ops like logout, and
  a crash between state and audit MUST be impossible by construction,
  not by cleanup.
- Every mutable persisted **aggregate root** carries a monotonic
  `revision BIGINT` (characters, item_instances, banks — NOT child rows
  like `character_spells`/`character_skills`/`item_locations`, which are
  guarded by their root per the aggregate rule below). All snapshot
  writes are compare-and-swap, exactly one form (no alternatives):

  ```sql
  UPDATE characters
  SET ..., revision = $expected + 1
  WHERE id = $id
    AND revision = $expected;
  ```

  Invariant: expected revision matches → this write owns the aggregate;
  anything else → stale/conflicting write, abort the txn, log + count a
  metric. `revision` is the PERSISTED CAS generation: it increments only
  when a PG write commits, NOT on every in-memory sim mutation. The saver
  works off a per-entity dirty queue carrying the exact revision it read;
  it never re-reads-and-blind-writes.
- Restart recovery: load newest materialized rows (any revision), rebuild
  sim, resume timers from stored due-times. Crash/panic is assumed to
  bypass ALL cleanup — survival comes from the txn + revision rules
  above, never from shutdown hooks (though §10 still defines graceful
  shutdown for the clean path).
- Aggregate revisions (normative invariant): per-row revisions are NOT
  enough — `character_spells`, `character_skills`, and `item_locations`
  carry no revision of their own. Instead:

  ```text
  A snapshot may mutate an aggregate's child rows only
  if it successfully advances that aggregate's root revision.
  ```

  `characters.revision` guards character + spells + skills as one atomic
  snapshot txn; `item_instances.revision` guards item + its location row;
  `banks.revision` guards balance rows. Snapshot save = `UPDATE root
  ... WHERE revision = $expected` first; only on success do child rows
  write, all in the same PG txn. On restart, in-memory revision counters
  initialize FROM the persisted revisions (never from zero).

- Normal live character snapshot CAS. The saver owns gameplay state plus
  children, and nothing else:

  ```text
  MAY update: karma, pos_x, pos_y, pos_z, vitals, advancement, flags,
              updated_at, revision (+ character_spells, character_skills)
  NEVER via normal save: id, account_id, slot, name, gender, face,
              might, intellect, stamina, agility, mysticism, aim,
              hometown, created_at, deleted_at
  ```

  Changing an identity/profile field later requires its own explicit
  character-root CAS operation — never a blind setter, never the normal
  save. The normal save requires `deleted_at IS NULL` and performs
  root-CAS → replace complete spell snapshot → replace complete skill
  snapshot → commit in one transaction.

- Character soft-delete CAS (a character-root CAS mutation, not a plain
  write):

  ```text
  UPDATE characters
  SET deleted_at = now(),
      updated_at = now(),
      revision = expected + 1
  WHERE id = ... AND revision = expected AND deleted_at IS NULL
  ```

  It keeps the row and its spell/skill children (uniqueness releases via
  the partial indexes), and cannot win a revision race against a
  concurrent save/delete on the same expected revision.

- Normal item snapshot CAS. The saver may update `qty`, `hits`,
  `enchants`, `revision`, plus the complete `item_locations` row — and
  nothing else (`id`, `proto`, `created_at` are creation identity; a
  future proto change would need its own explicit root-CAS operation). A
  successful save always leaves exactly one persisted location row.
  Order: root CAS → (if container destination) containment serialization
  + ancestry validation → upsert complete location → commit; any failure
  rolls everything back.

- Container-cycle rule: an item's `container_item_id` ancestry MUST be
  acyclic. A placement is rejected if the destination is the moving item
  itself, if destination ancestry reaches the moving item, or if the
  destination ancestry is already cyclic. The SQL self-containment CHECK
  stays as defense-in-depth.

- Containment concurrency rule (MVP): all saves creating/replacing a
  containment edge (`kind = 4`) serialize ancestry-check + location-write
  through ONE transaction-scoped PostgreSQL advisory lock shared by the
  item-containment graph. Order stays root-CAS FIRST, then lock, then
  check, then write — under plain READ COMMITTED, so a waiter sees edges
  committed by the previous holder. Without this, two roots racing
  `A → B` / `B → A` could both pass root CAS (different rows) against
  the same acyclic pre-state. Non-container moves need no lock (they
  remove edges). No triggers, no recursive SQL constraints, no
   distributed locks, no migration.

### 8.3 Snapshot saver runtime semantics (frozen, v0.3.19)

This section freezes the snapshot-saver runtime contract and splits
M4-T4 into saver core (M4-T4a) and persistence/operations proof
(M4-T4b). §8.1 remains authoritative for the PG CAS form, the
aggregate rule, and restart semantics; this section clarifies how the
saver schedules and serializes those CAS writes without violating
§8.1.

M4-T4a owns ONLY the generic saver machinery: a tracked durable
aggregate registry, one latest immutable full snapshot per dirty
aggregate, persisted-revision ownership, dirty coalescing, serialized
per-aggregate CAS attempts, a periodic 60 s scheduling seam, a
synchronous critical write-through path, stale/reconciliation
blocking, a context-bounded flush/shutdown primitive, and
deterministic/concurrency tests. M4-T4a does NOT own real character
gameplay state, vitals, abilities, inventory semantics, trade,
combat, death, gateway, AOI, presence, rate limits, PG adapter
wiring, Prometheus saver metrics, crash injection against real PG,
`cmd/serve` wiring, or SIGTERM process orchestration. Those remain
later tasks / M4-T4b. M4-T4a MUST NOT import `internal/store`,
`pgx`, `pgtype`, or `sqlc/gen`; its tests use synthetic
`SnapshotWrite` closures with no testcontainers and no Prometheus.

#### 8.3.1 Persisted revision is the CAS domain

Saver revisions are `int64 >= 0`: the PostgreSQL aggregate-root
revisions of §8.1. They are NOT `EntityID`, `OwnerRef.Generation`,
`OpID`, tick, `inputSeq`, or a dirty generation — those domains are
never compared against persisted revisions. A saver aggregate MUST
first be registered from a known authoritative load, conceptually
`Track(key, knownRevision)`: the known revision MUST be the actual
persisted revision from PG or another already-authoritative
operation. Unknown durable state is never silently initialized to
zero; a negative revision is an error with zero registration.

#### 8.3.2 Aggregate identity

The saver coordinates persistence with a small internal comparable
key, conceptually:

```go
type AggregateKind uint8

const (
    AggregateCharacter AggregateKind = ...
    AggregateItem
    AggregateBank
)

type AggregateKey struct {
    Kind  AggregateKind
    ID    int64
    Scope string
}
```

Exact numeric constants may differ. Semantics: character uses the
durable character root ID with empty `Scope`; item uses the durable
item root ID with empty `Scope`; bank uses the durable character ID
with a non-empty bank-system `Scope`. Rules: `ID > 0`, unknown kinds
rejected, character/item with non-empty `Scope` rejected, bank with
empty `Scope` rejected. This key is INTERNAL persistence
coordination only — NOT `EntityID`, `NetEntityID`, or wire data —
and MUST NOT become a high-cardinality metric label. Trusted string
names for future T4b metrics are exactly `character`, `item`,
`bank`; no IDs, names, bank systems, session IDs, or user data
become metric labels.

#### 8.3.3 Immutable full snapshots; execution-time ExpectedRevision

The saver MUST never retain a pointer to live mutable sim state. A
queued job captures a COMPLETE immutable aggregate snapshot behind a
write seam, conceptually:

```go
type SnapshotWrite func(
    ctx context.Context,
    expectedRevision int64,
) (newRevision int64, err error)
```

The closure captures snapshot CONTENT but does NOT freeze
`ExpectedRevision`: the saver supplies the current authoritative
known persisted revision only when that write actually owns the
aggregate's save slot. Example: PG at revision 4, snapshot A goes
dirty, periodic save A starts with `expected=4`; while A is
in-flight a later mutation produces full snapshot B; A commits so PG
moves to 5; B later saves with `expected=5`. B is a COMPLETE newer
snapshot containing all state that should survive; the saver does
NOT re-read PG before B, it uses the revision acknowledged from A.
The invariant stands: never re-read-and-blind-write, while avoiding
a guaranteed stale CAS for every mutation during an in-flight save.
This is safe ONLY because queued jobs are COMPLETE resulting
snapshots — no patch semantics. Future real producers MUST copy
JSON bytes, slices, child rows, and location values before
enqueueing; no live slice/map/pointer may be mutated after capture
in a way that alters the queued write.

#### 8.3.4 Dirty generation, coalescing, and queue bound

Each tracked entry owns an internal monotonically increasing dirty
generation (enqueue sequence). It is NOT the PG revision: it exists
only to tell whether a newer dirty snapshot arrived while an older
save was in flight. It is never persisted or sent anywhere; on
explicitly handled `uint64` exhaustion the saver fails closed, never
wraps. Per aggregate the saver retains at most ONE queued pending
snapshot plus at most ONE snapshot currently being saved.
`MarkDirty(key, snapshot)` increments the dirty generation, replaces
any queued-but-not-in-flight older snapshot, and returns promptly
without PG I/O — 10,000 mutations to one aggregate do NOT queue
10,000 snapshots; only the newest complete pending state matters.
The dirty queue is therefore bounded by the number of currently
tracked dirty aggregate roots, not the number of mutations. No
unbounded slice/channel of snapshots; no goroutine per dirty mark.

#### 8.3.5 Per-aggregate serialization; no global lock over I/O

For one `AggregateKey`, periodic save, manual flush, critical
write-through, and shutdown flush MUST NEVER execute its
persistence callback concurrently: one aggregate has exactly ONE
saver write owner at a time, via a context-aware per-key gate or
equivalent. A short global metadata mutex is allowed for entry
lookup, dirty replacement, and revision bookkeeping, but it MUST
NOT remain held while the `SnapshotWrite` callback runs: a slow save
for A MUST NOT prevent `MarkDirty` for unrelated B, and a blocked
save for A MUST NOT prevent a synchronous critical write-through
for B.

#### 8.3.6 Periodic scheduling

Production target is exactly 60 seconds, taken from the existing
`config.SnapshotIntervalSeconds` (default 60, validation `>= 1`,
env `VOX_SNAPSHOT_INTERVAL_SECONDS`); the T4a saver receives a
duration value and MUST NOT import config into sim. Constructor
validation: `interval > 0`, `clock != nil`. The existing sim
`Clock`/`Ticker` seam is reused; no `Now` seam is introduced —
scheduling is ticker pulses only, and T4b owns operational lag
instrumentation. `Saver.Run(ctx)` blocks, creates exactly one
ticker, maps one delivered pulse to one `FlushDirty` pass with no
catch-up bursts, stops the ticker on exit, and performs no extra
flush on context cancellation. `Run` starts no hidden worker pool;
the caller runs it in one owned goroutine. One transient snapshot
failure MUST NOT terminate periodic saving; `Run` continues to later
pulses. A narrow optional error-observer/sink may exist; no
Prometheus import in sim.

#### 8.3.7 Save execution and revision validation

At save selection: `expected = entry.knownRevision`, with the
selected immutable pending snapshot and its dirty generation. The
call `newRevision, err := job(ctx, expected)` succeeds ONLY when
`newRevision == expected + 1`, because every current §8.1 aggregate
CAS advances exactly one revision. If seq N succeeds and no newer
dirt arrived, `knownRevision = newRevision`, pending clears, the
aggregate is clean. If seq N succeeds but seq N+1 arrived while N
was in flight, `knownRevision = newRevision` while the newer pending
snapshot remains; the next save uses the new revision. If a
`SnapshotWrite` returns nil error but `newRevision !=
expectedRevision + 1`, the saver cannot infer durable state: it
returns a stable `ErrSaverRevisionInvariant` (or equivalent) and
reconcile-blocks the aggregate — never accepting the strange
revision, retrying blindly, or pretending success. If
`knownRevision == math.MaxInt64`, a new CAS `+1` cannot be
represented: fail closed before invoking the writer. An ordinary
transient (non-stale) write error leaves `knownRevision` unchanged,
retains the latest pending snapshot, keeps the aggregate dirty and
unblocked; the next periodic/manual flush may retry, with the
underlying error discoverable via `errors.Is`. An ambiguous commit
(transport error after PG committed but before success was
observed) is handled by NOT guessing: a retry at the same expected
revision surfaces as stale CAS and transitions into
reconciliation-required state. No outbox is invented.

#### 8.3.8 Stale classification and reconciliation blocking

Because T4a MUST NOT import `store`, the saver domain freezes its
own sentinel, `ErrSnapshotStale` (or equivalent); a future T4b
composition closure maps `store.ErrStaleRevision` into it while
preserving the original cause if useful. When a selected save
returns `ErrSnapshotStale`: `knownRevision` does NOT advance, the
entry becomes reconcile-blocked, automatic periodic retries stop
for that key, and pending state is not written again — the saver
MUST NOT hammer PG with the same stale CAS every 60 s. Saver
stale-blocking is persistence coordination; T3c (§5.6) remains the
gameplay mutation fence. While reconcile-blocked,
`MarkDirty`/`WriteThrough` return `ErrSaverReconciledRequired`-class
reconcile-required errors (exact name flexible); stale-memory
snapshots are never silently accepted for later persistence. The
owning layer reconciles (reloads/replaces memory from authoritative
PG under the T3c fence) and then calls, conceptually,
`ResolveReconciled(ctx, key, authoritativeRevision)`: it waits for
this key's saver write ownership, requires `authoritativeRevision
>= knownRevision` (no backward revision), sets `knownRevision` to
the authoritative revision, clears the stale block, discards ALL
pre-reconciliation pending jobs (they describe stale pre-reload
memory and MUST NOT overwrite freshly reconciled PG state), and
marks the aggregate clean. The owning sim MUST serialize PG reload,
memory replacement, `ResolveReconciled`, and the next mutation so
no new mutation races the discard window; T4a does not implement
that owner orchestration.

#### 8.3.9 Critical write-through

The synchronous single-root primitive, conceptually `WriteThrough(ctx,
key, snapshot) (newRevision, error)`, serves future critical
operations (logout flush, death, milestone advancement). It
serializes through the SAME per-key write gate as periodic saves —
no second persistence path. On invocation it allocates a dirty
generation for the critical snapshot. On success it clears pending
snapshots with generation `<=` the critical generation and retains
any newer snapshot that arrived while it waited/ran; an older queued
snapshot is thereby superseded and MUST NOT later overwrite the
critical state. If the critical write fails transiently with no
newer pending snapshot, the critical full snapshot
remains/re-enters pending dirty state so it is not lost; if a newer
full snapshot already exists, the newer one supersedes it.
`ErrSnapshotStale` from `WriteThrough` reconcile-blocks the key,
returns the stale error, advances nothing, and auto-retries
nothing. Multi-party transactions (trade, multi-bank transfer,
multi-item, death composition, ledger composition) remain M5/M8;
T3c supplies the post-commit multi-owner recovery model.

#### 8.3.10 Manual flush, shutdown flush, and lifecycle

The deterministic manual operation, conceptually `FlushDirty(ctx)
error`, captures the currently dirty unblocked key set, sorts keys
canonically (`Kind` ascending, `ID` ascending, `Scope` lexical
ascending — never Go map order), attempts each key at most once per
pass, continues to unrelated keys after one ordinary failure, and
returns `errors.Join(...)` or equivalent preserving `errors.Is`. A
reconcile-blocked aggregate is NOT automatically written during
periodic/manual/shutdown flush (no PG call is burned); its
reconcile-required condition is returned/reported as appropriate.
The shutdown primitive, conceptually `FlushAll(ctx)`, runs under the
caller contract: producer/sim mutation is quiesced first, then
`FlushAll` with a deadline context (matching §10: quiesce sim, then
flush dirty entities with deadline). T4a implements the bounded
primitive, not process SIGTERM wiring. Every per-key gate wait,
`SnapshotWrite` callback, and remaining iteration MUST respect the
caller context; `FlushAll` attempts each eligible dirty key once —
no infinite retry spin, no tight loop until the deadline. Failures
remain dirty and are returned; process-level policy belongs later.
Lifecycle: `Untrack(key)` (or equivalent) removes a clean tracked
aggregate and rejects dirty, in-flight, or reconcile-blocked keys
unless first flushed/reconciled, so unsaved state is never silently
abandoned. At each periodic pulse ONLY dirty aggregates save; clean
tracked roots produce zero callbacks. T4a MUST NOT modify
production `entity` with character IDs, PG revisions, vitals,
inventory, or bank fields. T4b reuses the existing
`voxilian_store_stale_revision_total{aggregate}` counter for actual
Store CAS stale writes and adds the saver-lag Prometheus
instrumentation frozen in §8.3.14 below.

#### 8.3.11 Persistence composition boundary (frozen, v0.3.20)

The production composition layer is `internal/persist` (or another
equally clear name only with a compelling repository reason).
Dependency direction is binding:

```text
sim     -> stdlib/world/etc (never store/pgx/sqlc)
store   -> pgx/sqlc/Prometheus stale metric (never sim)
persist -> sim + store (never pgx/generated sqlc directly)
observe -> Prometheus (never persist)
store   ->/-> persist, store ->/-> sim
```

`persist` depends on a narrow Store seam, approximately:

```go
type SnapshotStore interface {
    SaveCharacterSnapshot(context.Context, store.CharacterSnapshot) (int64, error)
    SaveItemSnapshot(context.Context, store.ItemSnapshot) (int64, error)
    SaveBankBalance(context.Context, store.BankSnapshot) (int64, error)
}
```

with bank reload on a separate narrow `BankLoader` seam over the
existing `LoadBankBalance`. The full `store.Store` API is never
required where the narrow seam suffices. T4b reuses the existing
`SaveCharacterSnapshot` / `SaveItemSnapshot` / `SaveBankBalance`
operations and the existing §8.1 CAS semantics (success returns
exactly `expected+1`; stale/missing/conflict surfaces
`store.ErrStaleRevision`; character saves carry spells+skills
atomically; item saves carry the location atomically; bank CASes
the balance). No new schema, queries, generated code, snapshot-job
tables, outboxes, or persisted OpID caches are required.

#### 8.3.12 Store snapshot adapters (frozen, v0.3.20)

`persist` exposes one job factory per aggregate family, returning
a correctly matched saver key plus write closure together so
callers cannot pair a snapshot with the wrong key, conceptually:

```go
type SnapshotJob struct {
    Key   sim.AggregateKey
    Write sim.SnapshotWrite
}

NewCharacterSnapshotJob(store SnapshotStore, snap store.CharacterSnapshot)
NewItemSnapshotJob(store SnapshotStore, snap store.ItemSnapshot)
NewBankSnapshotJob(store SnapshotStore, snap store.BankSnapshot)
```

Bank keys are `{AggregateBank, CharacterID, System}`. Factories
reject invalid durable identities (`character/item ID <= 0`,
`bank CharacterID <= 0`, empty bank system) with
`sim.ErrInvalidAggregateKey` — no rival key-validation domain.

The `ExpectedRevision` carried in the input snapshot is IGNORED:
it may hold any stale/hostile value. At execution the closure
copies/sets `snapshot.ExpectedRevision = expectedRevision` from
the saver immediately before invoking Store. The Saver is the
revision owner.

Capture is deep and immutable. Character snapshots copy `Vitals`
/ `Advancement` bytes and the complete `Spells` / `Skills` slices
(scalars copy normally). Item snapshots copy `Enchants` bytes and
the pointed-to VALUES of every location pointer field
(`CharacterID`, `CorpseID`, `ContainerItemID`, `VaultRegion`,
`PosX/Y/Z`, `Slot`) into fresh storage. Bank snapshots copy by
value. Mutating the caller's originals after factory return MUST
NOT alter the future Store request.

At the adapter boundary `store.ErrStaleRevision` becomes
discoverable as BOTH `sim.ErrSnapshotStale` AND
`store.ErrStaleRevision` (`errors.Join`, multi-`%w`, or
equivalent) — the ONLY stale-CAS translation point. Non-stale
Store errors (connection, cancellation, FK/check, container
cycle, other persistence failures) MUST NOT become stale; their
causes are preserved and the saver treats them as ordinary
transient/error outcomes per T4a.

#### 8.3.13 Saver-stale reconciliation bridge (frozen, v0.3.20)

A saver stale result means the saver-known persisted revision can
no longer be trusted as current. Recovery is a full materialized
PG reload before another authoritative mutation — never blind
retry, local revision increment, assumed `expected+1`, ledger
replay, or notification replay.

`persist` freezes a production bridge helper, conceptually:

```go
func ReconcileSaver(
    ctx context.Context,
    state *sim.ReconcileState,
    saver *sim.Saver,
    key sim.AggregateKey,
    reload sim.ReloadFunc,
) error
```

with binding order:

```text
1. state.RequireReload()
2. state.EnsureReconciled(ctx, reload): the loader stages PG
   values into temporaries, the candidate revision is validated,
   and Apply replaces the full in-memory durable aggregate
3. read the resulting known persisted revision
4. saver.ResolveReconciled(ctx, key, that revision)
5. owning gameplay continues only after both layers are clear
```

The bridge runs while the owning sim aggregate is otherwise
serialized. Failure handling is fail-safe: if the T3c reload
fails, the saver stays blocked, `ReconcileState` stays pending,
and `ResolveReconciled` is never called. If the T3c reload/apply
succeeds but `Saver.ResolveReconciled` fails or is cancelled, the
bridge calls `RequireReload()` AGAIN before returning the error —
memory may already hold PG state while the saver remains
blocked, and that split state MUST NOT look jointly ready to
gameplay. A later retry performs another full staged PG
replacement, which is safe because reloads apply COMPLETE
materialized state. Success requires `ReconcileState` pending
false at the loaded PG revision AND saver unblocked, clean, and
at the same revision; all pre-reload saver jobs are discarded by
T4a.

Bank is the proven reload family: a small staged helper,
conceptually `BankReload(loader, characterID, system, apply)
sim.ReloadFunc`, reads through the existing `LoadBankBalance`
into a temporary store-domain snapshot, returns the candidate
revision, and defers memory replacement to
`ReloadCandidate.Apply` (no live mutation during SELECT). No
speculative `LoadCharacterSnapshot` / `LoadItemSnapshot` APIs are
added; character/item adapters still prove real save composition,
stale translation, and saver blocking.

#### 8.3.14 Saver-lag observability (frozen, v0.3.20)

The §10 "saver lag" metric is exactly:

```text
vox_saver_lag_seconds{aggregate}   HistogramVec
```

Label `aggregate` takes EXACTLY `character`, `item`, `bank`
(produced only via `AggregateKind.MetricName()`); no IDs,
systems, names, sessions, cells, or entities. Buckets are
`prometheus.ExponentialBuckets(0.25, 2, 12)` (≈ 0.25 s … 512 s +
Inf), covering fast write-through, normal 60 s periodic saves,
and temporary outages.

One observation occurs ONLY when a `SnapshotWrite` returns nil
error with exactly `expectedRevision+1` accepted by the saver.
The observed value is snapshot age at successful persistence
acknowledgement, in seconds:

```text
successful acknowledgement time - that job's capture/enqueue time
```

The saver records a capture timestamp per pending job (new
operational seam `SaverNow func() time.Time` on `SaverConfig`;
nil means production `time.Now`; it affects metrics ONLY, never
correctness or revision ordering). A transiently failed snapshot
that remains pending RETAINS its original timestamp, so lag
grows across retries; a superseding newer snapshot carries its
own newer timestamp; a `WriteThrough` snapshot is stamped at
invocation (preserved if it becomes pending). No observation
occurs for transient, cancelled, stale, invariant, MaxInt64, or
reconcile-blocked outcomes. A regressed metric clock clamps the
observation to 0 — metrics never fail persistence.

The sim-domain observer seam uses base/stdlib types only,
conceptually `SaverObserver { SaverLag(aggregate string, lag
time.Duration) }`, optionally on `SaverConfig`. The saver
commits persistence bookkeeping BEFORE invoking it and MUST NOT
hold its global metadata mutex during the call; the observer has
no error return and cannot veto success.

The Prometheus adapter lives in `internal/observe/saver.go` as
`SaverMetrics` / `NewSaverMetrics(registerer)` /
`SaverLag(aggregate, lag)`, satisfying the sim observer
structurally without importing `internal/sim`. It whitelists
exactly the three aggregate strings (unknown ignored),
pre-creates all three series (stable zero-series, no dynamic
labels), and is registered on the `observe.Server`-owned
dedicated registry (field + accessor, mirroring
OutboundMetrics — never global registration). The registry
therefore exposes `vox_saver_lag_seconds` alongside
`voxilian_store_stale_revision_total` with no collision. T4b
adds NO other saver metric: the Store stale counter stays the
single stale-CAS counter.

#### 8.3.15 Shutdown / crash / commit-ambiguity proof (frozen, v0.3.20)

Graceful shutdown persistence is the existing T4a `FlushAll`
primitive: quiesce producers, then flush with a bounded context.
T4b proves the bounded context reaches real Store calls and can
abort blocked persistence (row-lock + cancel), with dirty state
retained and a later healthy flush succeeding. One `FlushAll`
attempts each eligible key at most once — no added retry loop.
No SIGTERM handler, process-exit policy, or production timeout
choice belongs to T4b.

Mid-save process/connection death is proved against the REAL
`SaveCharacterSnapshot` transaction: with the worker blocked
after its root CAS but before child replacement commits (table
lock barrier, backend identified via `pg_stat_activity` /
`pg_locks`, terminated with `pg_terminate_backend`), PG MUST
roll back root, spells, and skills completely; the Store call
returns a normal non-stale error (no stale-metric increment);
the saver keeps its known revision, retains the dirty snapshot
unblocked, and a retry with the same snapshot and expected
revision commits.

Commit ambiguity is proved with a REAL bank CAS whose first
successful revision is deliberately hidden behind a synthetic
"lost acknowledgement" error: after the first flush PG holds
the new revision while the saver stays dirty at the old known
revision (no guessing); the retry surfaces `ErrStaleRevision`,
maps to saver-stale, and blocks; reconciliation reloads the
committed revision, resolves both layers, and the next mutation
persists against it — no double increment, blind overwrite,
lost revision, or invented rollback.

#### 8.3.16 T4b boundaries (frozen, v0.3.20)

T4b does NOT own real gameplay entity persistence ownership,
`sim.entity` durable/gameplay fields, combat, death, trade, bank
or inventory gameplay, AOI, presence, rate limits, gateway
ingress, runtime `cmd/serve` wiring, SIGTERM orchestration,
PG-outage grace policy, `WorldSource`, protocol changes, config
changes (existing `SnapshotIntervalSeconds` suffices), Store
production changes, migrations/queries/generated code, or new
dependencies. `persist` production code MUST NOT import
pgx/generated sqlc; tests may use pgx/raw SQL for fixtures only.

#### 8.3.17 Multi-root critical Saver coordination (T5c1, frozen v0.3.39)

T5c1 adds the generic multi-root critical primitive frozen in
§9.5.1a to the `internal/sim` Saver. It owns the gates of
MULTIPLE already-tracked aggregate roots simultaneously while ONE
caller-supplied callback executes the underlying critical
persistence transaction, using canonical `AggregateKey.Less` gate
order, execution-time revision capture, per-participant critical
dirty generations, and the conservative post-invocation error
rule (ANY callback error reconcile-blocks ALL participants with
the cause plus `ErrSaverReconcileRequired` discoverable; NOTHING
before callback invocation blanket-blocks). The primitive is
Store-agnostic, performs NO PG I/O itself, adds NO new metric,
and contains NO death-specific, gateway, proto, or
 recovery-query logic. Full semantics are normative in §9.5.1a;
 this section records only the Saver ownership placement.
 v0.3.54 note: T5c3d2b1 adds a reserved variant of this
 coordination (existing per-key gates + critical generations
 reserved non-blockingly at Reserve time, executed later
 with execution-time expected revisions); its full contract
 is frozen in §9.5.1k and it changes no `WriteCriticalSet`
 behavior.

## 9. Gameplay services (what sim MUST enforce; numbers in `meridian59.md`)

- Creation: `122 character_create` validates slot 0/1 (+ transactional
  uniqueness, §8). Name handling (frozen): NFC-normalize FIRST and
  persist the NFC form; count Unicode CODE POINTS after normalization
  (3–16 inclusive; not grapheme clusters, not bytes); permit only
  Unicode Letter/Mark/Number plus ASCII space (U+0020), apostrophe
  (U+0027), hyphen-minus (U+002D) — reject everything else (no
  trimming, collapsing, lowercasing, accent-stripping, or any silent
  rewrite besides NFC); blocklist/reserved matched EXACT-NAME on the
  NFC + Unicode case-folded key (no substring matching, nothing extra
  persisted); live names stay case-insensitive global-live-unique via
  the CITEXT partial index as the final race authority. Name staging:
  M3 validates against an injected immutable NamePolicy
  (blocked + reserved exact-name sets); M9-T1 loads the production
  blocklist/reserved data and supplies the runtime policy — M3 creates
  no `seed/` content files. Stats order Might/Intellect/Stamina/Agility/
  Mysticism/Aim, each 1–50, sum ≤ 200 (no joke-punishment characters;
  invalid input is rejected with `bad_stats`). Ability budget: the wire
  carries only stable IDs, resolved through injected creation metadata
  (no per-ability PG SELECT in the hot path); each selected spell/skill
  must be offered to new characters at level 1 (10 pts) or 2 (25 pts);
  total ≤ 45; unknown/unoffered/bad-level/duplicate IDs, explicit
  selection of a server-granted free spell, and over-budget totals are
  `bad_budget` (spell and skill IDs are separate namespaces). Trusted
  creation metadata also supplies: free default spell(s) (currently
  Blink, server-added, uncharged), starter Mace + 500-Coins templates,
  hometown, and spawn position — M3 implements the mechanism, M9
  supplies the real content IDs/metadata; no canonical IDs are
  hard-coded in M3. Resolved initial abilities must be 1–99 with
  `atrophy_flag = false`; broken trusted metadata is an internal
  content error, never `bad_budget`. Karma from the final starting
  spell set by school: Qor-only −20, Shalille-only +20, both or
  neither 0 (literal integers, no hidden scaling). Initial vitals JSON:
  `hp/base_max/max = 20`, `mana/max_mana = 15 + Mysticism/5` (integer
  division), `vigor = 100`, `threshold = 80`, `stomach = 0`;
  `advancement = {}`, `flags = 0` (progression machinery belongs to
  later milestones). `face` persists as
  `{"hair_style","hair_color","skin_tone","parts":[5×u8]}` (no cosmetic
  range validation); `gender` persists as the raw wire integer (no
  numeric sex semantics invented here). Creation is ONE PG transaction:
  character root + selected spell/skill rows + free spell + starter
  Mace/Coins instances with inventory locations (starter enchants `{}`
  unless the trusted template says otherwise); any child/item failure
  rolls back the root too. The leaving-newbie-zone package (+1000,
  reagents, apples, uptime bonus) is NOT part of initial creation.
- Vitals/regen: base HP (20 start, cap `100+Stam`/150), mana `15+Myst/5`
  + nodes; vigor/exertion/rest thresholds; hunger decay; exact M59 formulas,
  constants server-side (`world.toml`/flags, not client).
- Improvement uses two rolls for a one-point gain. Allow 10 points per
  15–22 minute window. From swing 75 onward, check weapon skills on
  each eligible hit until a gain. Apply trainer requirements, HP gain rolls
  and durable writes as specified in §9.7.6.
- Combat: offense/defense formulas, weapon type/quality, 30/hit + ⅓-HP caps,
  armor/shield/resist (±100 clip), spell `rand*(50+power/2)/99`, touch/wall/AoE
  rules, vigor/mana/reagent/karma gates, 1 swing/s.
- Mobs: proto table (level/difficulty/karma/atk-type/resists/spells/loot TID)
  seeded from `meridian59.md` §8; spawners bound to authored volumes with
  respawn timers; loot rolls server-side into corpse/world items.
- Trade/bank/vault: offer/counter/accept state machine with both-party
  re-confirm; trades are single PG transactions; lawful-refusal + PK-tag rules
  ported.
- Death: TWO-PHASE lifecycle per source `Killed`/`ApplyDeathPenalties`
  (normative freeze §9.5): immediate real-death entry (disposition
  avoided/cheap/normal, corpse, ordered droppable drop with PK-protection
  plan, advancement reset/halve, post-death vitals, Underworld-phase entry)
  and delayed Underworld-exit penalties (resolved DeathCost scaling,
  BaseMaxHP penalty, per-ability losses, justice hooks). "Single-txn
  state+ledger" (D7/§8.1) applies WITHIN each phase's durable mutation —
  never across the whole lifecycle.
- Phase 2 (reserved, not MVP): guilds, factions/territory, justice, assassin
  game, Jala hinder matrix — schema MUST NOT preclude them (flags/ledger/kills
  already carry what they need).

### 9.1 M5-T1 weapon-combat math/domain core (frozen, v0.3.25)

M5-T1 builds the deterministic weapon-combat math/domain core as pure
sim-domain functions over immutable input structs/value objects. Normative
source: this section. Research reference: `docs/meridian59.md` §3, §4.3,
§7.1–§7.4 (corrected where the vendored-source audit required it; all
corrections are noted inline below). No GPL KOD/C text is copied: mechanics
only are reimplemented. All combat integer division truncates toward zero
(C semantics); every T1 combat operand is non-negative, so truncation equals
floor. Intermediate products use 64-bit widths; comparisons that could
overflow a doubled operand use the safe order form stated below.

#### 9.1.1 Ownership: T1 owns vs defers

T1 OWNS: combat rating arithmetic; player offense; player defense base
arithmetic; the generic monster Off/Def rating primitive; hit chance; hit
roll; generic weapon-family tables; generic weapon-quality tables;
pre-mitigation physical weapon damage math; the one-swing-per-second timing
primitive (simulation time); the weapon-attack vigor/exertion cost contract;
the final player-hit cap primitive; the damage severity classification hook;
deterministic RNG use; golden/property tests.

T1 does NOT own (and MUST NOT implement): armor damage reduction (M5-T2);
shield block implementation (M5-T2); resistance implementation (M5-T2);
spell damage/casting (M5-T3); real HP/mana/vigor entity storage (M5-T4);
regen/rest/hunger (M5-T4); `LoseHealth`/HP mutation (M5-T4/T5 composition);
death/corpse/respawn (M5-T5); actual weapon/item inventory lookup (M7/M9);
named weapon prototype catalog content (M9-T13); mob AI (M7); trade (M8);
gateway opcode-103 runtime wiring (NOT in T1 — see §9.1.2); protocol
changes (NONE); PG/store/persist (NONE).

The live sim entity gains NO new fields in T1 (`entity.go` untouched): no
HP/MaxHP/mana/vigor/stats/inventory/characterID/PG-revision/weapon-pointer.
Formula inputs that need such numbers receive them as immutable calculation
inputs, never as authoritative live vitals.

#### 9.1.2 No opcode-103 gateway wiring in T1

T1 does NOT modify `internal/gateway`. Existing behavior stands: opcodes
`103..120` are rate-gated, then delegated unchanged to `Next`. T1 defines
no `DecodeAttack`, resolves no `NetEntityID`, adds no gateway→sim attack
mailbox command, and sends no `202/207/208/210/etc.` Transport integration
waits until the M5 runtime vitals/mutation state exists; no half-functional
wire attack is created.

#### 9.1.3 Player offense

```text
Offense = Stroke*3 + Proficiency*2 + Aim*4 + (BaseMaxHP*3)/2
        + weaponHitMod + extraScalarMods
Offense = bound(Offense, 1, 1000)
```

- `Stroke`/`Proficiency` are the already-resolved ability values for the
  wielded weapon (`GetStroke`/`GetProf`; unarmed: Punch/Brawling abilities).
  `Aim` is the effective attribute (`bound(base+mod,1,70)`).
- `(BaseMaxHP*3)/2` evaluates left-to-right with one truncation
  (`((BaseMaxHP*3)/2)`), i.e. `floor(BaseMaxHP*1.5)`.
- `weaponHitMod` is the resolved family+quality hit modifier (§9.1.7–§9.1.8)
  plus any already-resolved numeric enchant `HitBonus`.
- `extraScalarMods` carries already-resolved additive attack modifiers
  (future attack-modifier/buff sources compose here without changing the
  core formula). Faction hit-roll bonus, ranged line-of-sight halving, and
  the universal `piFlags3` percent modifier are phase-2/future systems and
  contribute 0 in T1 (LOS needs room topology owned by later work).
- Negative impossible inputs (negative Stroke/Proficiency/Aim/BaseMaxHP)
  are deterministic domain errors, never silent clamps. Zero values are
  legal arithmetic inputs (the 1..1000 bound still applies).

#### 9.1.4 Player defense (arithmetic only)

```text
Defense = Parry*2 + Block + Dodge*3 + Agility*4 + (BaseMaxHP*3)/2
        + extraDefensePowerMods
Defense = bound(Defense, 1, 1000)
```

- T1 owns the arithmetic ONLY. Armor/shield sources belong to M5-T2.
- Unavailable components are already-zeroed numeric inputs (source
  behavior: Parry is 0 with no weapon, Block is 0 with no shield, Dodge is
  0 when its cost check fails). T1 takes plain numbers — no capability
  flags, no armor/shield objects, no duplicate of the future T2 decision
  layer. `Agility` is the effective attribute (`bound(base+mod,1,70)`).
- `(BaseMaxHP*3)/2` truncates exactly as in §9.1.3. `extraDefensePowerMods`
  carries already-resolved scalar terms only (future T2 armor
  `ModifyDefensePower`/faction/flag sources compose here later).
- Negative impossible inputs are deterministic domain errors.

#### 9.1.5 Monster combat rating primitive

```text
rating = 3*Level + 60*Difficulty
rating = bound(rating, 1, 1500)
```

- One primitive serves both monster Offense and Defense (source
  `monster.kod` uses the identical expression for both; per-mob
  `piOffense`/`piDefense` overrides and the Palsy ×3/4 effect are
  status/prototype systems owned by later work, not T1).
- Golden: Orc (Level 45, Difficulty 6) → `135+360` = 495. Yeti (Level 170,
  Difficulty 9) → `510+540` = 1050.
- Negative Level/Difficulty are deterministic domain errors. Zero is a
  legal arithmetic input (the 1..1500 bound still applies).

#### 9.1.6 Hit chance and hit roll

```text
chance = (Offense*55) / Defense        (integer truncation)
chance = bound(chance, 10, 95)
hit iff chance >= d100,  d100 in 1..100 inclusive
```

- `55` is source `EQUAL_CHANCE_HIT`. The product uses a 64-bit
  intermediate; ratings are bounded by their constructors so the normal
  formula cannot overflow, and the bound is enforced, never assumed.
- `HitChance` rejects `Defense <= 0` and `Offense <= 0` with stable domain
  errors (never divide-by-zero, never panic). Upper inputs need no
  rejection: the 10..95 clamp is total.
- The roll consumes the existing sim `RNG` interface (`Uint64() uint64`)
  through a private inclusive bounded helper. No global `math/rand`, no
  `crypto/rand`, no wall clock, no panic on a valid range. The helper is
  deterministic under an injected scripted RNG.
- Boundaries (frozen): chance 10 hits on rolls 1..10 and misses on 11;
  chance 95 hits on roll 95 and misses on 96..100.

#### 9.1.7 Generic weapon-family table

Verified against source `weapon.kod` tuning constants (the source
Low/Mid/High labels are confusing — Bludgeon uses the MID hit constant,
Slash the LOW one, etc. — so T1 freezes resolved numbers, not labels):

```text
Family    HitMod  Damage(incl)  Disarm  SpellMod  Range
Bludgeon  +75     4..8          -5      +0        2
Thrust    +125    3..8          +10     -10       3
Slash     +0      5..11         0       -15       2
```

- Typed enum/domain values only; unknown family is a deterministic domain
  error. No stringly-typed switch, no stable catalog IDs, no named
  prototypes (M9-T13 owns content IDs).

#### 9.1.8 Generic weapon-quality table

Verified against source `weapon.kod` quality constants; values compose
additively with the family row. `Normal` (the source default
`WEAPON_QUALITY_NORMAL`, which has no modifier branch) is frozen as
explicit zeros, never as accidental enum-zero:

```text
Quality   HitMod  DamageMod  DisarmMod  SpellMod  RangeMod
Low       +0      -1         -5         +5        +0
Normal    +0      +0         +0         +0        +0
High      +50     +1         +5         -5        +0
Nerudite  +25     +1         +0         +5        +0
```

- Unknown quality is a deterministic domain error. No named prototypes.
- `DamageBonus` (generic enchant/item numeric bonus) adds after the
  quality modifier: `w = roll + qualityDmgMod + damageBonus`, where the
  API receives the already-resolved numeric bonus (no inventory/enchant
  storage in T1).

#### 9.1.9 Base weapon damage roll

Family damage ranges are inclusive: `random(min,max)` in source is
`low + rand28 % (high-low+1)` (verified in `blakserv/ccode.c C_Random`),
so both endpoints are reachable. Boundary tests force min and max rolls.

#### 9.1.10 Pre-mitigation physical weapon damage (source-audited)

Source order (`stroke.kod FindDamage` → `DamageFactors`; `weapon.kod
GetDamage`) is frozen exactly — note the trap: `DamageFactors` starts its
accumulator at ZERO and the Might term re-includes the full scaled damage
at `(100+bonus)%`, so the base is counted exactly ONCE (inside the Might
term), plus a small flat proficiency bonus. There is no doubling:

```text
w      = baseRoll + qualityDmgMod + damageBonus   (all integers; §9.1.8)
s      = (w * damageFactor) / 100                  (truncation)
         damageFactor: Slash 80, Fire/bow 90, default 100
profFlat = ((proficiency + 1) * maxProfDamage) / 100   (truncation)
         maxProfDamage: 5 (source viMaxProficiencyDamage default)
attrBonus = bound(attr - 25, 0, 40)               (attr = Might melee, Aim Fire)
m      = ((100 + attrBonus) * s) / 100            (truncation)
raw    = profFlat + m
preMit = bound(raw, 1, $)                         ($ = no upper cap)
```

- Might effect: +0% at Might ≤ 25, up to +40% at Might ≥ 65. Fire/ranged
  substitutes Aim for Might with the identical bound (source `fire.kod`
  `DamageFactors`); the T1 API takes one already-resolved `attr` value and
  documents which attribute the caller passes — no weapon-content lookup.
- `generic attack modifier placement` (`ModifyDamage` bonuses, faction
  damage) applies AFTER this stage (source `player.kod GetDamage` adds
  `iDamageBonus` after `FindDamage`); those sources are future systems and
  enter through resolved numeric inputs, not T1 objects.
- Unarmed (`d4` + factors, Brawling as proficiency) is NOT a T1 weapon
  path; T1 freezes weapon paths only.

#### 9.1.11 Damage-stage boundary with M5-T2

T1 produces pre-mitigation physical weapon damage (§9.1.10). Normative
conceptual order (source `AssessDamage`):

```text
T1 raw physical weapon damage
  -> T2 armor damage modification (ModifyDefenseDamage)
  -> T2 resistance (ResistanceCheck/GetDamageFromResistance)
  -> future already-resolved post-mitigation bonuses (attmods AFTER resist)
  -> T1 final player damage caps (§9.1.12)
  -> later vitals LoseHealth (M5-T4/T5 composition)
```

T1 MUST NOT expose a single `ResolveAttack` that applies caps before the
T2 stage. Caps and raw damage are separately testable stage functions.

#### 9.1.12 Minimum damage and final player caps (source-audited)

Source `player.kod AssessDamage` order is frozen (non-absolute path; the
absolute/Illusionary-Wounds path skips all of this and belongs to M5-T3):

```text
1. if damage <= 0 -> damage = 1
2. one-third cap (below), then 3. 30 cap (below)
```

- Minimum 1 is guaranteed by step 1 at the cap stage; T2 armor/resistance
  work MUST NOT invent a contradictory minimum (an intermediate zero from
  mitigation still becomes at least 1 here).
- One-third cap (CORRECTED from the research summary, verified in source):
  the victim quantity on BOTH sides is `BaseMaxHP`, compared STRICTLY:

```text
if victimHP < 2*BaseMaxHP (strict <, overflow-safe compare)
   AND (NOT outlaw AND NOT murderer
        OR murdererProtectionSettingEnabled)
then damage = min(damage, ceil(BaseMaxHP/3))
where ceil(BaseMaxHP/3) = (BaseMaxHP + 2) / 3   (source: (base + (F-1)) / F, F=3)
```

  The default `murdererProtectionSettingEnabled` is FALSE (source
  `settings.kod pbDamageCapProtectionMurderersEnable = FALSE`), so by
  default outlaws/murderers are exempt from the one-third cap ONLY. The T1
  API takes the setting as an already-resolved boolean input.
- 30-per-hit cap: `damage = min(damage, 30)` (`MAX_DAMAGE_PER_HIT`),
  applied AFTER the one-third cap. Ordinary player weapon damage therefore
  satisfies `1 <= final <= 30`, and when the one-third cap applies also
  `final <= ceil(BaseMaxHP/3)`. The outlaw/murderer exemption affects ONLY
  the one-third cap, never the 30 cap. Monsters use NO player caps
  (source `monster.kod AssessDamage` floors at 1 only).
- Phase-2 faction +15% (`damage*115/100`) applies ABOVE these caps (source
  order) and is NOT implemented in T1; no faction system exists.
- Cap inputs use an immutable victim snapshot `{HP, BaseMaxHP, outlaw,
  murderer}` (no live vitals). Invalid snapshots (`BaseMaxHP < 1`,
  `HP < 0`) are deterministic domain errors. All comparisons use
  overflow-safe order operations (no raw `2*maxHP` / `damage*3` products);
  property tests cover large legal integers with no panic, wrap, or
  bypass.

#### 9.1.13 Severity classification hook (source-audited)

T1 owns a domain enum, NOT UI text (source `GetDamageDesc` returns per-type
prose; T1 returns the classification and future presentation maps it):

```text
Nick | Wound | Damage | Slay
```

- Non-lethal thresholds (source `DAMAGE_THRESHOLD_WOUND = 5`,
  `DAMAGE_THRESHOLD_DAMAGE = 15`): `damage > 15` → Damage; `damage > 5` →
  Wound; `damage > 0` → Nick.
- Lethal (source `damage = $` kill path) → Slay, always (overrides all).
- One-third forced-Damage (CORRECTED from the research summary, verified
  in source `battler.kod AssessHit`): applies ONLY to player victims, ONLY
  when non-lethal, uses the BUFFED `MaxHP` (source `GetMaxHealth`, NOT
  `BaseMaxHP`), with `>=` against FLOOR division, and classifies the
  POST-cap actually-applied damage:

```text
if victimIsPlayer AND NOT killed
   AND appliedDamage >= floor(victimMaxHP / 3)
then severity = Damage   (source forces iDmg = 16, i.e. just over the Damage line)
```

- The T1 API takes `(appliedDamage, killed, victimIsPlayer, victimMaxHP)`;
  non-lethal `appliedDamage < 1` and player-victim `victimMaxHP < 1` are
  deterministic domain errors.

#### 9.1.14 One swing per second (simulation time)

Source `IsOkayAttackTime` (default 1000 ms) both CHECKS and ARMS an
attack timer, and `TryAttack` calls it FIRST — so a later failure
(range, legality, vigor gate, costs) still consumes the swing, while a
too-early attempt returns before arming and mutates nothing. Frozen
tick-domain equivalent (`TickHz = H`, `cooldownTicks = H`):

```text
20 Hz  -> 20 ticks     60 Hz -> 60 ticks     120 Hz -> 120 ticks
```

- No wall clock, no timers, no goroutines, no per-entity ticker: pure
  function over `(hasSwung, lastSwingTick, nowTick, tickHz)` in the u32
  serial domain. First swing (`hasSwung = false`) is always allowed.
  Allowed iff unsigned mod-2³² `elapsed = nowTick - lastSwingTick` satisfies
  `elapsed >= cooldownTicks` (exact boundary allowed, one tick early
  rejected). Correct across `MaxUint32 -> 0` wrap by unsigned arithmetic;
  the exact half-range distance needs no special case (the `>=` on the
  unsigned distance is total).
- Recording rule (caller's storage, owned by later tasks): record
  `lastSwingTick = nowTick` when the readiness check passes (attempt-time
  arming, mirroring source); rejected too-early attempts MUST NOT update
  it. `tickHz` outside the configured `1..120` range is a domain error.

#### 9.1.15 Vigor/exertion cost contract (source-audited)

10000 exertion = 1 vigor (source `AddExertion` converts at `/10000`).
T1 owns ONLY the cost contract in integer exertion (M5-T4 owns the mutable
vigor model; T1 adds no vigor state to the entity):

- Standard weapon swing cost is 2000 exertion (source: slash/fire
  `viSkillExertion = 2`, charged as `1000*viSkillExertion` in `PayCosts`).
- CORRECTED from the research summary: slash and fire set
  `vbCheck_exertion = FALSE`, so standard weapon swings have NO pre-gate —
  the full 2000 is always charged on execution (stroke `SuccessChance` is
  unconditionally TRUE, so the half-cost `SkillFailed` path never fires
  for strokes). The "failed gate costs half" (`(1000*exertion)/2`) belongs
  to non-stroke skills and is out of T1 scope.
- The generic gate helper (for future gated strokes) mirrors source
  `HasVigor`: strict `vigor > required` (equality DENIES). A denied gate
  charges 0 at this stage for the stroke path; it still consumes the swing
  cooldown via the §9.1.14 attempt-time arming.
- No float vigor amounts, no regen, no mutation of player vigor. A future
  T4 composition consumes the integer result without changing T1
  arithmetic.

#### 9.1.16 Content, durability, range, and error boundaries

- Named weapons (Mace/Axe/Hammer/Longsword/…, bows/ammo) are M9-T13
  content: no proto IDs, no names, no durability counters in T1. Weapon HP
  degradation (75% −1 per hit) is OUT of T1; T1 result data lets a later
  item system observe that a successful weapon hit occurred.
- Family range values (§9.1.7) are frozen data. T1 implements NO
  range-check helper, NO lag-compensation rewind (the 2-second history
  ring stays reserved), NO line-of-sight/world-raycast (ranged content is
  later); all checks are server-authoritative by construction when they
  arrive.
- Public combat-domain functions fail deterministically on impossible
  domain inputs via stable `errors.Is` sentinels (never string parsing,
  never panic): unknown weapon family/quality, invalid damage range
  (`min > max`, negative), invalid `tickHz`, non-positive
  offense/defense rating inputs to `HitChance`, negative impossible
  stat/ability values, invalid HP snapshots. Plain already-resolved
  numeric modifiers (enchant bonuses, future buff scalars) are trusted
  inputs owned by future content systems and are not over-validated.

#### 9.1.17 Frozen property invariants

`HitChance` is always 10..95 for valid ratings; player Offense/Defense
always 1..1000; monster rating always 1..1500; successful table lookups are
immutable/value-only; rolled weapon damage stays inside the frozen
inclusive range before documented modifiers; ordinary player final damage
is `>= 1` and `<= 30`; when the one-third cap applies, final is `<=
ceil(BaseMaxHP/3)` subject to the minimum-one rule; outlaw/murderer
exemption affects only the one-third cap; cooldown never allows more than
one accepted swing per simulated second and stays correct across u32 wrap;
identical scripted RNG + identical inputs yield identical results.

### 9.2 M5-T2 defense mitigation math/domain core (frozen, v0.3.26)

M5-T2 builds the deterministic defensive-math layer as pure sim-domain
functions over immutable input structs/value objects. Normative source:
this section. Research reference: `docs/meridian59.md` §7.1, §7.4, §7.6
(as corrected by the v0.3.26 source audit; corrections are noted inline
below). Vendored sources audited: `kod/object/item/passitem/defmod.kod`
(`ModifyDefensePower`, `ModifyDefenseDamage`, `DefendingHit`),
`kod/object/item/passitem/defmod/shield.kod` (`GetBlockAbility`,
`ModifyDefensePower` identity, gated `ModifyDefenseDamage`),
`kod/object/item/passitem/defmod/armor/*.kod`,
`defmod/shield/*.kod`, `defmod/helmet/*.kod` (content numbers),
`kod/object/passive/skill.kod` (`SuccessChance`, `CanPayCosts`),
`kod/object/passive/skill/parry.kod`, `dodge.kod`, `block.kod` (flag
gates), `kod/object/passive/skill/stroke.kod` (`CanParry/CanBlock/
CanDodge` defaults), `kod/object/active/holder/nomoveon/battler.kod`
(`TryAttack` hit/miss split, `AssessMiss` + `PFLAG_DODGED`,
`ResistanceCheck`, `GetDamageFromResistance`, `GetDefenseDesc`
weighting), `.../battler/player.kod` (`GetDefense`,
`GetParry/Block/DodgeAbility`, `GetDamageType/GetSpellType`,
`AssessDamage` order, `AdvancementCheck` defensive-improvement block),
`.../battler/monster.kod` (`AssessDamage` without armor loop),
`kod/include/blakston.khd` (`ATCK_*` bits, `NO/MAX/MIN_RESISTANCE`),
`blakserv/ccode.c` (`C_Random` inclusive endpoints, `C_Bound`
clamp order). No GPL KOD/C text is copied: mechanics only are
reimplemented. All combat integer division truncates toward zero (C
semantics); every T2 combat operand in the reduction/resistance path is
non-negative at its truncation points except the documented unified
resistance numerator, whose truncation coincides with floor because the
result is non-negative (see §9.2.17). Intermediate products use 64-bit
widths. T2 MUST NOT duplicate the T1 `PlayerDefense` formula (§9.2.3).

#### 9.2.1 Ownership: T2 owns vs defers

T2 OWNS: defensive contribution primitives consumed by `PlayerDefense`;
Parry/Block/Dodge eligibility (capability) inputs and resolvers;
Parry/Dodge/Block success-roll math (one shared formula, §9.2.6);
shield block-value calculation; defensive power modifiers;
armor/shield damage reduction; the pure-spell vs weapon+spell armor
rule; the damage resistance tag/domain model; resistance aggregation;
resistance clipping; the resistance damage transform; deterministic RNG
use; golden/property tests.

T2 does NOT own (and MUST NOT implement): weapon hit/damage core
(T1, §9.1); spell damage/casting (M5-T3); real HP/mana/vigor entity
storage (M5-T4); actual vigor mutation (M5-T4); `LoseHealth`/HP mutation
(M5-T4/T5 composition); death/corpse/respawn (M5-T5); actual
weapon/item inventory or equipped-item lookup (M7/M9); item durability
mutation (M7/M9 composition — see §9.2.19 hook); named armor/shield
catalog content (M9-T13); gateway attack wiring (later M5 integration);
protocol changes (NONE); PG/store/persist (NONE).

The live sim entity gains NO new fields in T2 (`entity.go` untouched):
no HP/MaxHP/vigor/flags/inventory/equipment pointers. Every formula
input that needs such numbers receives already-resolved immutable
values, never live state.

#### 9.2.2 Pipeline position and stage boundary

Normative conceptual order (source `player.kod AssessDamage`):

```text
T1 RawWeaponDamage (pre-mitigation physical weapon damage, §9.1.10)
  -> T2 armor/shield ModifyDefenseDamage (§9.2.10–§9.2.13)
  -> T2 ResistanceCheck/GetDamageFromResistance (§9.2.14–§9.2.17)
  -> future already-resolved post-resistance bonuses (attmods AFTER resist)
  -> T1 ApplyPlayerDamageCaps (§9.1.12)
  -> later vitals LoseHealth (M5-T4/T5 composition)
```

(Monster victims skip the armor stage — source `monster.kod
AssessDamage` applies resistance only — but share the T2 resistance
helpers. The monster-side floor-1 and bonus composition belong to
future integration, not T2.)

T2 MUST NOT apply the minimum-one rule, the one-third player cap, or
the 30/hit cap; T2 MUST NOT mutate HP or classify death. Armor and
resistance may legitimately produce 0 intermediate damage (notably
+100 resistance yields exactly 0); T2 production MUST NOT floor that
to 1. The later T1 final player-cap stage owns minimum 1 (§9.1.12).

#### 9.2.3 PlayerDefense composition boundary (no duplication)

T1 owns the `PlayerDefense` arithmetic (§9.1.4) and T2 MUST NOT
reimplement it. T2 resolves the defensive components that a future
runtime feeds into `PlayerDefenseInput`:

```text
Parry     <- ResolveParryComponent (§9.2.5)
Block     <- ResolveBlockComponent (§9.2.5)
Dodge     <- ResolveDodgeComponent (§9.2.5)
ExtraMods <- ResolveDefensePowerModifier (§9.2.8)
```

`Agility` (effective attribute) and `BaseMaxHP` pass through unchanged
from their owning systems. A mandatory composition test feeds
T2-resolved components into the REAL T1 `PlayerDefense` (§9.1.4) and
asserts the golden result; production never duplicates the formula.

#### 9.2.4 Capability inputs (exact source gates)

Source conditions (`player.kod GetParry/Block/DodgeAbility`;
`parry.kod`/`dodge.kod` `CanPayCosts`; base `skill.kod CanPayCosts`;
stroke/monster `CanParry/CanBlock/CanDodge` defaults TRUE with rare
FALSE overrides, e.g. `avchief.kod` unparryable):

- Parry component is 0 iff ANY holds: no weapon equipped; parry
  cost-gate fails (source gate is the `NO_FIGHT` player flag; vigor is
  NOT gated — `vbCheck_exertion = FALSE` — and forget-enchantment /
  range are future systems folded into the same boolean); the incoming
  attack advertises CanParry = false. Otherwise the component is the
  resolved Parry ability (source: weapon `GetParryAbility` returns
  `GetSkillAbility(PARRY)`; no weapon-type bonus exists — the "TODO:
  Define standard bonuses" comment was never implemented).
- Block component is 0 iff ANY holds: no shield equipped; block
  cost-gate fails (source has NO `NO_FIGHT`/`NO_MOVE` flag check for
  block — only the base skill gate: forget-enchantment/range, folded
  into the boolean by future runtime); the incoming attack advertises
  CanBlock = false. Otherwise the component is the shield block rating
  (§9.2.5). Content note (M9 wiring, not T2 math): a torch forces
  rating 0 and a back-slung soldier shield forces rating 0; T2 models
  these as "no effective shield".
- Dodge component is 0 iff ANY holds: dodge cost-gate fails (source
  gate is the `NO_MOVE` player flag; vigor NOT gated); the incoming
  attack advertises CanDodge = false. Dodge has NO equipment
  requirement in source. Otherwise the component is the resolved Dodge
  ability.

T2 receives these as already-resolved immutable booleans/numbers —
conceptually:

```go
type DefenseCapability struct {
    HasWeapon      bool // weapon equipped (parry eligibility)
    ParryCostOK    bool // parry CanPayCosts resolved (NO_FIGHT + future)
    AttackCanParry bool // incoming stroke/monster CanParry
    HasShield      bool // effective shield equipped (block eligibility)
    BlockCostOK    bool // block CanPayCosts resolved (future gates)
    AttackCanBlock bool // incoming stroke/monster CanBlock
    DodgeCostOK    bool // dodge CanPayCosts resolved (NO_MOVE + future)
    AttackCanDodge bool // incoming stroke/monster CanDodge
}
```

Exact Go shape is flexible but the boundary is normative: NO live
equipped-item lookup, NO live room/flag reads, NO live vigor storage
inside T2. If capability depends on systems not yet implemented, the
caller passes the already-resolved boolean.

#### 9.2.5 Component resolvers

```text
ResolveParryComponent(parryAbility, cap) =
    0 unless cap.HasWeapon AND cap.ParryCostOK AND cap.AttackCanParry,
    else parryAbility
ResolveDodgeComponent(dodgeAbility, cap) =
    0 unless cap.DodgeCostOK AND cap.AttackCanDodge,
    else dodgeAbility
ResolveBlockComponent(blockSkill, shieldBonus, cap) =
    0 unless cap.HasShield AND cap.BlockCostOK AND cap.AttackCanBlock,
    else bound(blockSkill + shieldBonus, 1, 120)
```

- Skill abilities are `GetSkillAbility` values: 0 when the skill is
  unknown, else 1..99. Negative ability inputs are deterministic
  domain errors (`ErrInvalidDefenseSkill`); zero is legal (yields
  component 0 for parry/dodge; for block the rating formula still
  applies when enabled — see below).
- Block rating (source `shield.kod GetBlockAbility`): `bound(BlockSkill
  + piDefense_bonus, 1, 120)`. The bonus is the shield's
  `piDefense_bonus` (default `viDefense_base`); the `piBlockBonus`
  property exists in source but is NEVER read (CORRECTED from the
  research summary which said only "shieldBonus"). The SAME bonus
  value feeds both the rating here and the block success roll
  (§9.2.7) — that is source behavior, not double-counting: rating
  feeds `PlayerDefense`, the roll gates damage reduction. T2 MUST keep
  these two uses on separate, explicitly-tested paths (the T1
  quality-mod overlap bug is the cautionary example).
- Block rating edge (source-faithful): an enabled shield with skill 0
  and bonus 0 yields `bound(0,1,120) = 1` (a rating contribution with
  no reduction — reduction additionally requires ability > 0,
  §9.2.7). Disabled (no shield / gates fail) yields component 0, NOT
  the 1..120 clamp. Negative skill/bonus are domain errors only when
  they make the SUM input negative-impossible: negative `blockSkill`
  is always `ErrInvalidDefenseSkill`; negative `shieldBonus` is a
  trusted resolved numeric (no content in T2 is negative, but future
  cursed shields compose here) and flows through the clamp normally.
- `Agility` requisite values for §9.2.6 are effective attributes;
  negative is `ErrInvalidDefenseSkill`.

#### 9.2.6 Defensive skill success formula (shared)

All three defensive skills use the GENERIC skill `SuccessChance`
formula (source `skill.kod`; parry/dodge/block define NO override —
frozen explicitly). Requisite stat is Agility for all three (no
`GetRequisiteStat` override exists in any of the three skill
classes — the base returns `GetAgility`):

```text
chance = ((100 - requisiteStat) * ability) / 100 + requisiteStat + modifier
success iff d100 <= chance,   d100 in 1..100 inclusive
```

- ONE truncation: `((100-req)*ability)/100` evaluates the product
  first (64-bit intermediate), then adds `requisiteStat`, then adds
  `modifier`. (CORRECTED from the research shorthand which omitted
  modifier placement and truncation points.)
- Source has NO clamp on `chance`: `chance > 100` always succeeds
  (d100 max 100), `chance < 1` always fails (d100 min 1). T2 preserves
  this exactly — no invented 5..95 spell-style clamp (that clamp lives
  in spell code, not `skill.kod SuccessChance`).
- Normative API (exact names frozen for auditability):
  `DefenseSkillChance(ability, requisiteStat, modifier) (int, error)`
  (pure arithmetic, unclamped) and `RollDefenseSkill(rng, ability,
  requisiteStat, modifier)` returning the deterministic trace
  `{Chance, Roll, Success}`. Parry, Dodge, and Block contexts all call
  this ONE function; table tests prove all three contexts against
  hand-computed vectors.
- d100 uses the existing sim `RNG` interface and T1's deterministic
  inclusive helper. No new randomness interface, no global
  `math/rand`, no `crypto/rand`, no wall clock.
- Modifier placement for Block: `modifier = shieldBonus`
  (`piDefense_bonus`), per `shield.kod ModifyDefenseDamage`
  (`SuccessChance(#modifier=piDefense_bonus)`).

#### 9.2.7 Defensive roll meaning (source-audited, mandatory)

- The T1 Offense-vs-Defense hit roll (`chance >= d100`, `battler.kod
  TryAttack`) is the ONLY roll that decides whether an attack lands.
  Parry and Dodge abilities contribute to landing ONLY through the
  Defense rating (§9.1.4); their `SuccessChance` is NEVER rolled during
  combat resolution (verified: no `SuccessChance` call on
  SKID_PARRY/SKID_DODGE exists anywhere in the combat path).
- On a miss, `AssessMiss` sets `PFLAG_DODGED` on a player victim and
  selects miss prose via `GetDefenseDesc` weighting
  (`random(0, parry+block+dodge+50)`); at kill time,
  `AdvancementCheck` may `ImproveAbility` on dodge/parry/block
  (weighted 30% parry-if-armed, then 30% block-if-shielded).
  Advancement is M6-owned: T2 MUST NOT implement `ImproveAbility`.
- On a hit, ONLY Block rolls: `shield.kod ModifyDefenseDamage`
  requires `GetSkillAbility(BLOCK) > 0 AND
  Block.SuccessChance(+piDefense_bonus)` before applying the shield's
  reduction through the standard defmod algorithm.
- Consequently T2 implements exactly one combat roll: the Block
  success roll. Normative API: `RollBlock(rng, blockAbility,
  requisiteStat, shieldBonus)` returning `{Chance, Roll, Attempted,
  Succeeded}` where `Attempted = (blockAbility > 0)` and `Succeeded =
  Attempted AND (Roll <= Chance)`. `RollParry`/`RollDodge` as combat
  evasion rolls MUST NOT exist — a test MUST prove that a successful
  generic defensive-skill trace does not negate a landed hit (i.e.
  there is no second-evasion composition in production).
- T2 exposes `Attempted/Succeeded` flags (conceptually
  `UsedBlock`/`SuccessfulDefensiveSkill`) as data for the future M6
  advancement hook; no mutation, no text.
- The `GetDefenseDesc` miss-text weighting (`BATTLER_AVOID_CHANCE =
  50`) is presentation-only with no gameplay consequence and is
  frozen OUT of T2: no prose tables, no English strings, no outcome
  enum. A future presentation task owns it.

#### 9.2.8 Defense-power modifiers

Source (`defmod.kod ModifyDefensePower`; `player.kod GetDefense`
loop; `shield.kod` identity override):

```text
runningDefense = T1 base formula result (§9.1.4 without ExtraMods)
for each worn defense modifier, oldest-to-newest equivalent*:
    runningDefense = runningDefense + modifier.DefensePower
(*source iterates plDefense_modifiers head-first where Cons-prepend
makes the head most-recently-worn; addition commutes so iteration
direction is unobservable — frozen as a plain sum)
then faction / piFlags3 percent terms (phase-2/future, 0 in T2)
then bound 1..1000 (T1 owns the clamp)
```

- Sign semantics are plain addition of a SIGNED bonus (source
  `defense_power + piDefense_bonus`): Leather +50 raises, Chain −50 /
  Scale −100 / Plate −200 / Nerudite −150 lower, Robe +20 / Helm +25
  raise. No per-item clamp exists in source; the ONLY clamp is T1's
  final 1..1000 bound.
- Multiple equipped modifiers ALL apply (every element of
  `plDefense_modifiers`).
- Shields contribute ZERO DefensePower (source `shield.kod
  ModifyDefensePower` returns `defense_power` unchanged — the shield
  bonus flows to Block rating/chance instead). CORRECTED from the
  research summary, which did not state the shield exclusion.
- Normative API: `ResolveDefensePowerModifier(mods
  []DefenseModifier) (int, error)` returns the plain sum, suitable as
  `PlayerDefenseInput.ExtraMods`. To prevent a T1-style overlap bug,
  an entry with `RequiresBlock == true` (shield) MUST carry
  `DefensePower == 0`; otherwise `ErrInvalidDefenseModifier`. T2 never
  calls `PlayerDefense` internally.

#### 9.2.9 Generic defense-modifier representation

```go
type DefenseModifier struct {
    DefensePower  int  // signed ModifyDefensePower bonus; 0 for shields
    DamageReduce  int  // piDamage_reduce r (>= 0); 0 = no reduction stage
    RequiresBlock bool // true for standard shields (block-gated reduction)
}
```

Exact Go shape is flexible but the contract is normative: generic
immutable value, NO named armor/shield classes, NO hard-coded Leather/
Chain/Plate/Gold-Shield content (M9-T13 owns prototypes; golden tests
may use their documented numbers as vectors without creating catalog
types). Negative `DamageReduce` is `ErrInvalidDefenseModifier`
(source behavior for r < 0 is a degenerate NIL trace; unreachable from
real content which carries 0..6).

#### 9.2.10 Armor/shield damage-reduction algorithm

Source (`defmod.kod ModifyDefenseDamage`; `soldshld.kod` identical
copy) frozen exactly:

```text
reduce = 0
if r != 0:
    reduce = randomInclusive(floor(r/3), r)   (C_Random: low + rand28%(high-low+1))
    reduce = clamp(reduce, 0, damage-1)        (C_Bound order: raise to 0, then lower to damage-1)
if spellBits != 0:
    if weaponBits != 0:
        reduce = (reduce * 2) / 3              (single truncation, 64-bit intermediate)
    else:
        reduce = 0                             (pure spell bypass)
return damage - reduce
```

- `r/3` uses integer division BEFORE the random draw (floor for r ≥
  0); the 2/3 scaling applies to the ROLLED+CAPPED reduction AFTER
  the draw (source order: bound first, then `*2/3`). A test MUST
  distinguish scale-before-random from scale-after-roll (e.g. r = 5,
  forced max roll 5: correct `(5*2)/3 = 3`; scale-before would draw
  from `random(1, 3)` — different distribution AND different max).
- Edge table (normative): r = 0 → reduction 0, damage unchanged;
  damage = 1 → reduction 0 (`clamp(roll,0,0)`), returns 1; damage = 0
  → returns 0 unchanged with NO roll (documented freeze: the literal
  source trace yields `bound(roll,0,-1) = -1` and returns 1, a
  degenerate artifact of unreachable input — T1 guarantees pre-mit ≥
  1 — and T2 MUST NOT invent a minimum, §9.2.2); damage < 0 →
  `ErrInvalidDamageValue`; r < 0 → `ErrInvalidDefenseModifier`.
- No panic on any input; deterministic under scripted RNG (min/max
  rolls forcible).

#### 9.2.11 Damage-class rule

Source branch is on the RAW bitvectors (`atype` = weapon bits,
`aspell` = spell bits), NOT on a precomputed enum:

```text
aspell == 0                -> full reduction (pure weapon, incl. atype == 0)
aspell != 0 AND atype != 0 -> reduction scaled 2/3 (weapon+spell)
aspell != 0 AND atype == 0 -> reduction 0 (pure spell)
```

Normative domain representation (exact Go shape flexible):

```go
type DamageClass uint8
const (
    DamageClassWeapon ...       // pure weapon (incl. degenerate zero-vector)
    DamageClassSpell ...        // pure spell
    DamageClassWeaponSpell ...  // mixed
)
func ClassifyDamageClass(weaponBits, spellBits uint32) DamageClass
```

Unknown enum values on entry points are `ErrInvalidDamageClass`.
`ClassifyDamageClass(0, 0)` returns `DamageClassWeapon` (matches the
source branch: `aspell == 0` takes the full-reduction path).

#### 9.2.12 Multiple defensive modifiers

Source (`player.kod AssessDamage` loop) applies EVERY worn modifier
sequentially in list order; each sees the ALREADY-REDUCED damage and
draws its own independent RNG roll; each caps against its own current
`damage-1`:

```text
current = preMitigationDamage
for each mod in canonical order:
    if mod.RequiresBlock AND NOT blockSucceeded: continue
    current = current - RollDamageReduction(rng, mod.DamageReduce, current, class)
```

- Canonical Voxilian order is caller slice order, first element
  applies first. Live runtime feeds most-recently-worn-first to match
  source `Cons` list order. No Go map iteration anywhere on this path.
- Order-independence (verified algebraically, frozen): for fixed
  rolls and damage ≥ 1, sequential application equals `max(damage −
  Σreductions, 1)` regardless of order (each step is `max(d−r,1)` and
  `max` absorbs), including under the mixed 2/3 per-item scaling and
  the pure-spell all-zero case. A property test proves
  order-independence with an independent oracle (NOT the production
  function), while a scripted-RNG test pins the canonical draw order
  (RNG consumption follows slice order deterministically).
- Normative API: `ApplyDefenseModifiers(rng, damage, class, mods,
  blockSucceeded)` returning `{FinalDamage, TotalReduced,
  ModifiersApplied}` where `ModifiersApplied` counts entries that
  produced nonzero reduction (durability hook for M7/M9, §9.2.19; no
  mutation here).

#### 9.2.13 Shield block damage-reduction composition

- Shield reduction uses the SAME defmod algorithm (§9.2.10) via the
  same code path (source `propagate`), gated on the §9.2.7 Block
  outcome: ability > 0 AND success roll with `modifier =
  shieldBonus`. Armor reductions apply IN ADDITION in the same
  sequential loop (§9.2.12) — canonical order is the single worn-order
  slice containing both armor and shield entries.
- The shield bonus MUST NOT leak into `DefensePower`
  (§9.2.8 guard); the rating (§9.2.5) and the chance modifier
  (§9.2.6) are the only two placements. A composition test composes
  the REAL `ResolveBlockComponent` + `RollBlock` + shield reduction
  and proves the bonus lands exactly twice-in-two-places, never
  twice-in-one.
- Soldier-shield exception (source `soldshld.kod` override applies the
  algorithm with NO Block check): frozen as integration wiring, not T2
  math — the integrator models it as `RequiresBlock: false` with its
  documented numbers. T2 unit tests cover both gate settings.

#### 9.2.14 Resistance tag domain

Source bits (`blakston.khd`; values preserved exactly):

```text
weapon domain (ATCK_WEAP_*):
ALL 0x00001, NONMAGIC 0x00002, MAGIC 0x00004, HIT 0x00008,
BLUDGEON 0x00010, PIERCE 0x00020, THRUST 0x00040, SLASH 0x00080,
WHIP 0x00100, CLAW 0x00200, BITE 0x00400, STING 0x00800, ACID 0x01000,
UNARMED 0x02000, PUNCH 0x04000, KICK 0x08000, NERUDITE 0x10000,
SILVER 0x20000
spell domain (ATCK_SPELL_*):
ALL 0x0001, FIRE 0x0002, SHOCK 0x0004, COLD 0x0008, HOLY 0x0010,
UNHOLY 0x0020, ACID 0x0040, QUAKE 0x0080, HUNTERSWORD 0x0100
```

Normative representation (exact Go shape flexible): typed tag
constants carrying the source bit values plus a domain selector —
conceptually `ResistanceEntry{ IsSpell bool; Tag uint32; Value int }`
(source stores spell entries as NEGATED type; T2 uses an explicit
boolean, never sign tricks). These are COMBAT-domain tags: NOT item
proto IDs, NOT protocol IDs, NOT PG catalog IDs. Nothing persists in
T2.

Attack signature (conceptually `DamageSignature{ Weapon uint32; Spell
uint32 }`): raw bitvectors as passed to source `AssessDamage`
(`atype`/`aspell`). Callers pass them through; the resolver performs
ALL matching internally (see §9.2.15). Source note: weapon signatures
do NOT include the ALL bit (axe = NONMAGIC+SLASH) while spell
signatures DO (fireball = ALL+FIRE) — both styles resolve identically
under §9.2.15, so T2 requires no caller normalization.

#### 9.2.15 Resistance matching (exact source rule)

Source `battler.kod ResistanceCheck` frozen exactly. A weapon entry
with type T matches iff `(sigWeapon & T) != 0` OR (`sigWeapon != 0`
AND `T == WEAP_ALL`). A spell entry with type T matches iff
`(sigSpell & T) != 0` OR (`sigSpell != 0` AND `T == SPELL_ALL`).
Each entry is evaluated at most once; family and subtype entries are
independent entries (no double application within one entry; e.g.
signature NONMAGIC+SLASH vs entries WEAP_ALL +5 and SLASH +20
considers both once each).

#### 9.2.16 Resistance aggregation (exact source rule)

Source frozen exactly (`NO_RESISTANCE = 0`, `MAX_RESISTANCE = 100`,
`MIN_RESISTANCE = -100`):

```text
best = 0; worst = 0
for each matching entry with value v:
    if v > best:  best = v      (strictly positive only)
    if v < worst: worst = v     (strictly negative only)
best = min(best, 100)           (bound(best, $, 100): upper clip only)
worst = max(worst, -100)        (bound(worst, -100, $): lower clip only)
effective = best + worst        (structurally in -100..+100)
```

(CORRECTED from the research shorthand "clipped [−100,100]": source
clips each SIDE separately, never the sum — the sum is
structurally bounded because best ∈ [0,100] and worst ∈ [−100,0].)
Matching zeros change nothing. Normative API:
`ResolveResistance(entries []ResistanceEntry, sig DamageSignature)
int`. Duplicate same-(domain,tag) entries are merged by SUMMATION
before matching (mirrors source `AddResistance`, which sums into one
list element, so live lists carry unique tags; merging keeps the
helper total for all inputs). T2 MUST NOT mutate the input slice.

Frozen matrix (hand-computed): no matches → 0; [+20] → +20;
[+20,+50] → +50; [−10,−30] → −30; [+50,−30] → +20; [+150] → +100;
[−150] → −100; duplicates [+30,+30 same tag] → +60 (merge, mirrors
source); [+150,−150 different tags] → +100 + −100 = 0.

#### 9.2.17 Resistance damage transform (exact source rule)

Source `GetDamageFromResistance` has two branches that are
bit-identical in integer arithmetic; T2 freezes the UNIFIED form
(CORRECTED from the research shorthand which implied two different
formulas):

```text
effective = bound(effective, -100, +100)   (defensive; ResolveResistance output is already in range)
result = (damage * (100 - effective)) / 100   (single truncation, 64-bit intermediate)
```

- `damage * (100-effective)` evaluates first (saturating/64-bit; no
  sign flip on large legal inputs), then ONE truncating division by
  100. Truncation coincides with floor (result non-negative for
  damage ≥ 0 and effective ≤ 100).
- Frozen vectors (hand-computed): damage 100: +0 → 100; +25 → 75;
  +50 → 50; +100 → 0; −25 → 125 (`100*125/100`); −100 → 200.
  Truncation probes: damage 7 +50 → 3 (`7*50/100 = 350/100`); damage
  13 −25 → 16 (`13*125/100 = 1625/100`); damage 29 +25 → 21
  (`29*75/100 = 2175/100`).
- `+100` yields EXACTLY 0 (no minimum-one inside T2, §9.2.2);
  negative damage input is `ErrInvalidDamageValue`; damage 0 yields 0.
- Normative API: `ApplyResistance(damage, effective int) (int,
  error)`.

#### 9.2.18 Armor/resistance ordering and spell bypass

Order is normative: armor/shield `ModifyDefenseDamage` FIRST, then
`ResistanceCheck` + transform (§9.2.2). Never reversed; no T1 caps
inside either helper. Pure spell bypasses armor `DamageReduce`
(§9.2.10–§9.2.11) but STILL uses `ResistanceCheck` unless the damage
is absolute: source `AssessDamage` skips BOTH stages only when
`absolute = TRUE` (Illusionary Wounds path). `Absolute` spell
semantics belong to M5-T3; T2 exposes NO absolute flag — T3 composes
by skipping T2 helpers. No Illusionary Wounds implementation here.

#### 9.2.19 Durability, spell modifiers, content (all OUT)

- Durability (`DefendingHit`: 50% armor wear chance, 75% Nerudite
  wear, shield wear, shatter, repair, CAS): OUT of T2. Real equipped
  item instances and CAS ownership are later systems. T2 exposes only
  data: `ModifiersApplied` + `TotalReduced` (§9.2.12) and the Block
  outcome flags (§9.2.7) for future durability logic. No item
  mutation, no `DefendingHit` roll.
- `Spell_modifier` (casting penalties on armor/shields): OUT (M5-T3
  owns casting; M9-T13 owns content numbers). T2 defines no casting
  penalty value.
- Named equipment (Leather/Chain/Scale/Plate/Nerudite/Robe/Disciple/
  Helm/SimpleHelm/Circlet/Metal/Gold/Knight/Orc/Guild/Soldier
  shields/Torch, …): OUT (M9-T13). Their documented numbers appear in
  tests ONLY as vectors.

#### 9.2.20 Stable domain errors

```text
ErrInvalidDefenseModifier  (negative DamageReduce; shield entry with nonzero DefensePower)
ErrInvalidDefenseSkill     (negative ability / requisite-stat inputs)
ErrInvalidDamageClass      (unknown DamageClass enum value)
```

plus reuse of existing T1 errors: `ErrNilRNG`, `ErrInvalidDamageValue`
(negative damage), `ErrInvalidCombatStat` where a negative stat slips
a T1-owned check. Matching MUST use `errors.Is`, never string
parsing. No `ErrUnknownResistanceTag` (bitwise matching is total;
unknown bits are inert) and no `ErrInvalidResistanceValue` (source
`AddResistance` never clips; any integer entry value is legal and the
aggregation clip handles it) — errors are not invented beyond need.

#### 9.2.21 Determinism and RNG

Every randomized T2 mechanic uses the existing sim `RNG` interface
and T1's deterministic inclusive helper. No `math/rand` global, no
`crypto/rand`, no `time.Now`, no goroutines, no timers. Scripted RNG
drives: minimum reduction, maximum reduction, defense-success exact
threshold (`roll == chance` succeeds), `chance+1` fails, d100 1 and
100 boundaries. Same scripted RNG + same immutable input → same
output; no helper mutates input slices (resistance merge copies).

#### 9.2.22 Golden vectors (normative minimum)

DefensePower (plain sums): [] → 0; [Leather +50] → +50; [Plate −200]
→ −200; [Leather +50, Chain −50, Helm +25] → +25; shield entry
`{0, r, RequiresBlock:true}` → +0. Shield entry with DefensePower ≠
0 → `ErrInvalidDefenseModifier`.

Block rating: disabled (no shield) → component 0; (skill 0, bonus 0,
enabled) → 1; (skill 40, Metal bonus 5) → 45; (skill 90, Orc bonus
20) → 110; (skill 115, bonus 20) → 120 (upper clamp); parry/dodge
capability matrices per §9.2.4 (each gate's enabled/disabled path).

Skill chance (hand-computed, `((100−req)*abil)/100 + req + mod`):
(req 25, abil 50, mod 0) → `(75*50)/100+25 = 37+25` = 62; (req 10,
abil 20, mod 0) → `(90*20)/100+10 = 18+10` = 28; (req 30, abil 0,
mod 15) → `0+30+15` = 45; (req 40, abil 99, mod 0) → `(60*99)/100+40
= 5940/100+40 = 59+40` = 99; over-100 (req 40, abil 99, mod 10) →
109 (unclamped, always succeeds); negative (req 0, abil 0, mod −5) →
−5 (always fails). Roll boundaries: roll == chance succeeds,
chance+1 fails, 1 always succeeds unless chance < 1, 100 always fails
unless chance ≥ 100. Block outcome: ability 0 → `Attempted=false`;
ability > 0 → attempted with the shared formula.

DamageReduce: r = 0 → 0 for any damage/class; r = 6, damage 20:
forced-min roll → `random(2,6) = 2` → 18; forced-max → 6 → 14; r =
30, damage 3, forced-max roll 30 → capped `damage−1 = 2` → 1;
damage 1, any r → 1; damage 0 → 0 (no roll). Pure-spell class zeroes
any roll (r = 6 max roll, damage 20 → 20). Mixed class scales AFTER
cap: r = 5 max roll 5 → `(5*2)/3 = 3` → damage 20 → 17; r = 4 max
roll 4 → `(4*2)/3 = 2` → 20 → 18. Multi-modifier: damage 20, class
weapon, mods [{r:6},{r:4}] with scripted max rolls → 20−6−4 = 10;
same with pure-spell class → 20. Shield composition: REAL
`ResolveBlockComponent` + `RollBlock` + `ApplyDefenseModifiers`
with Gold-shield numbers (bonus 10, r 1).

Resistance aggregation matrix (§9.2.16) plus wildcard proofs:
signature (NONMAGIC+SLASH, 0) vs entries [WEAP_ALL +5 (leather),
SLASH +10 (gold), BLUDGEON +10] → best +10 (unrelated BLUDGEON
ignored, each entry counted once); signature (0, ALL+FIRE) vs
[SPELL_ALL +15 (helm), SPELL_FIRE +20 (nerudite), SPELL_SHOCK +20]
→ +20; signature (0, ALL+FIRE) vs [SPELL_ALL −20 (knight),
FIRE −10 (plate)] → −20; knight-disciple style [+10 PIERCE,
−20 SPELL_ALL] vs (NONMAGIC+PIERCE, 0) → +10 (spell weakness
ignored); vs (0, ALL+HOLY) → −20 (weapon resist ignored).

Resistance transform vectors (§9.2.17) plus composition:
T2 zero (`damage 100, +100 → 0`) into T1 `ApplyPlayerDamageCaps` in
a TEST ONLY yields 1 (stage-ownership proof; production never
composes them).

At least one real armor number (Plate: DefensePower −200,
DamageReduce 6, resists FIRE −10 / SHOCK −15) and one real shield
number (Gold: block bonus 10, DamageReduce 1, resists SLASH/BLUDGEON/
THRUST +10) appear as test vectors without becoming content types.

#### 9.2.23 Frozen property invariants

Effective resistance always in −100..+100; +100 resistance never
yields negative damage (exactly 0 for damage ≥ 0); −100 never
amplifies above exactly 2× damage; positive resistance never
increases damage; negative resistance never decreases damage; armor
reduction never exceeds `currentDamage−1` per applied modifier (for
damage ≥ 1) and never amplifies (damage 0 → 0); pure-spell armor
reduction is exactly 0; Block rating always within 1..120 when
enabled, exactly 0 when disabled; same scripted RNG + same immutable
input → same output; no helper mutates input slices; T2 production
never calls `ApplyPlayerDamageCaps` (a test asserts the zero case
stays zero through T2 alone).

### 9.3 M5 spell combat: T3a generic core, T3b special archetypes, T7 runtime (frozen, v0.3.27)

M5 spell work is split into three tasks with a hard pure/runtime
boundary. Normative source for T3a: §9.3a. Research reference:
`docs/meridian59.md` §3 (success formula), §4.3 (vigor gates), §5
(spell bases), §7.5 (spell damage) — as corrected by the v0.3.27
source audit; corrections are noted inline below. Vendored sources
audited: `kod/object/passive/spell.kod` (`SuccessChance`,
`SpellFailed`, `CanPayCosts`, `CanPayManaVigor`, `CanPayReagents`,
`KarmaCheck`/`GetRequiredKarma`, `PayCosts`, `GetManaCost`,
`GetTranceTime`, `BeginCastingTrance`, `DoubleCheckAfterTrance`,
`TranceBroken`), `kod/object/passive/trance.kod`
(`BeginCastingTrance`, `EndEnchantment`, `BreakTrance`),
`kod/object/passive/spell/atakspel.kod` (generic `CastSpell`
damage/scaling/ManaFocus),
`kod/object/active/holder/nomoveon/battler/player/user.kod`
(`UserCast` payment-before-trance order),
`kod/object/active/holder/nomoveon/battler/player.kod`
(`GetLevel` = `GetBaseMaxHealth`, `IsOkayAttackTime`,
`HasVigor`, `AssessDamage` absolute path),
`kod/object/item/passitem/spelitem.kod` and
`kod/object/item/passitem/specwand/spelwand.kod` (item-cast paths),
`kod/object/passive/spell/persench/touchatk.kod`,
`kod/object/passive/spell/atakspel/illwound.kod`,
`kod/object/passive/spell/atakspel/vampdrn.kod`,
`kod/object/passive/spell/earthqua.kod`,
`kod/object/passive/spell/walspell.kod`,
`kod/object/active/wallelem.kod` (+ `wallfire.kod`,
`wallltng.kod`) — the last paragraph is T3b-boundary reference
only (§9.3b). `kod/include/blakston.khd`
(`SPELLPOWER_MINIMUM = 1`, `SPELLPOWER_MAXIMUM = 99`). No GPL
KOD/C text is copied: mechanics only are reimplemented. All spell
integer division truncates toward zero (C semantics); every T3a
operand at a truncation point is non-negative except the
already-resolved signed Hinder delta, whose addition precedes the
5..95 clamp so the clamped result is non-negative. Intermediate
products use 64-bit widths.

#### 9.3.0 Why T7 exists (architectural rationale, frozen)

The live `sim.entity` deliberately does NOT yet contain HP,
MaxHP, Mana, Vigor, spell/cast state, death state, or
inventory/reagent state. M5-T4 owns the authoritative vitals
model. Therefore M5-T3a/T3b MUST NOT create a temporary second
vitals model, mutate HP/Mana/Vigor, implement gateway 103/104,
or invent a parallel combat entity. T3a/T3b are pure/value
mechanics; M5-T7 performs the runtime composition only after
the required state exists (see §9.3c).

#### 9.3a M5-T3a generic spell core (normative)

T3a OWNS: spell-power domain validation; generic SuccessChance
math; the d100 spell-success roll; the ReagentRing
success-override contract (as an already-resolved boolean);
generic AttackSpell damage scaling; the generic Mana Focus
damage bonus; mana-cost arithmetic; spell exertion/vigor gate
arithmetic; the resource-payment result plan (full vs failed);
the reagent gate/substitute plan; karma required-value
arithmetic and eligibility; the BaseMaxHP minimum gate; the
post-cast cooldown primitive; cast/trance duration arithmetic;
the cost-before-trance ordering contract; the
trance-break/no-refund contract; item-cast generic behavior;
the absolute/resistance policy value; deterministic RNG use;
golden/property tests.

T3a does NOT own (and MUST NOT implement): live HP/Mana/Vigor
(M5-T4); HP damage application (M5-T7); death (M5-T5); actual
reagent inventory (M7/M9, with a T7 seam); the actual
ReagentRing item (later content/inventory); room rules
(T7/world); target acquisition (T7); line-of-sight queries
(T7/world); PK/safety legality (M5-T6/T7); Spellbane/Silence
enchantments (later spell/content runtime); Jala Hinder
implementation (phase 2 — T3a accepts only an
already-resolved delta); Deflect runtime (later/T7
composition); advancement (M6 — T3a exposes only a pure
successful-cast hook flag); named spell catalog (M9);
gateway opcode 104 (M5-T7); protocol changes (NONE);
Store/PG (NONE).

The live sim entity gains NO new fields in T3a (`entity.go`,
`engine.go`, `ingress.go` untouched): no HP/BaseMaxHP/MaxHP/
Mana/MaxMana/Vigor/Exertion/Stomach/TranceState/CastState.
Every formula input that needs such numbers receives
already-resolved immutable values, never live state.

##### 9.3a.1 Spell-power domain

Source `blakston.khd`: `SPELLPOWER_MINIMUM = 1`,
`SPELLPOWER_MAXIMUM = 99`. The normal production path
(`UserCast` → `GetSpellPower`) always returns clamped
`bound(power, 1, 99)`; source handlers merely warn on 0 and
proceed arithmetically, but that leniency is NOT reachable
through normal casting and T3a MUST NOT reproduce it: T3a
functions take spell power as an already-resolved immutable
input valid in `1..99` only. Power `0`, negative power, and
power `> 99` are deterministic domain errors
(`ErrInvalidSpellPower`), never silent clamps. `SPELLPOWER_
MAXIMUM` is frozen as the named divisor 99 in the damage
pipeline (§9.3a.11 of this spec — the AttackSpell scaling
section) — never 100.

##### 9.3a.2 Generic spell SuccessChance

Source `spell.kod SuccessChance` frozen exactly. Inputs are
already-resolved values; T3a performs NO world queries:

```text
base = ((100 - requisiteStat) * spellPower) / 100 + requisiteStat
chance = base + ResolvedHinderDelta
chance = bound(chance, 5, 95)
```

- ONE truncation: `(100-stat)*power` first (64-bit
  intermediate), `/100`, then `+ stat`, then `+
  ResolvedHinderDelta`. `requisiteStat` is the already-resolved
  division requisite (Mysticism/Stamina/Intellect by school);
  negative requisite stats are domain errors
  (`ErrInvalidCombatStat` reuse); spell power is §9.3a.1.
- `ResolvedHinderDelta` is the already-resolved signed Jala/
  Hinder alteration (source: same-school hinder subtracts
  `random(sp/2, sp*2/3)` of the *hinder song's* power; the
  Hinder implementation itself is phase 2). It applies BEFORE
  the 5..95 bound (source order: Hinder, then clamp). Zero in
  the MVP. No clamping of the delta itself.
- Bound placement: exactly once, after Hinder, before the
  no-LOS adjustment. Source `bound(num, 5, 95)`.
- No-LOS single-Battler adjustment (§9.3a.3) applies AFTER the
  bound. There is NO second clamp after it.
- Success is source-exact: `d100 <= chance` over the existing
  sim `RNG`/`RollD100` (no second RNG implementation). The
  `ReagentRing` in-use override arrives as the already-resolved
  boolean `ForceSuccess`: an ordinary failed roll with
  `ForceSuccess == true` succeeds; with false it fails. No
  ring lookup, no charges, no inventory in T3a. A
  ForceSuccess-rescued cast resolves the FULL-success payment
  path (§9.3a.7 of this spec — the payment section), not the
  failed path.

##### 9.3a.3 Exact no-LOS adjustment

Source frozen exactly — NOT conventional distance falloff.
Applies only when the already-resolved inputs state
`SingleBattlerTarget == true AND HasLineOfSight == false`
(source additionally requires `GetNumSpellTargets = 1`, first
target is `Battler`, caster not immortal DM — all folded into
these two booleans by the future runtime). `SquaredDistance`
is the already-resolved integer squared distance (`>= 0`;
negative is `ErrInvalidSquaredDistance`):

```text
distance = SquaredDistance / 4          (integer division)
if distance > chance/2:    chance = chance/2
else if distance < chance/2: chance = chance - distance
(else equal: chance unchanged)
```

- Both comparisons are STRICT `>` / `<` against `chance/2`
  (itself integer division). Equality leaves chance unchanged.
- Effects only decrease-or-keep: halve (`chance/2`, integer
  division) when far, subtract `distance` when near. The
  result may fall below 5 (even to 0/negative) — source has
  NO post-distance clamp and T3a MUST NOT add one.
- `SquaredDistance` needs no validation beyond
  non-negativity; division uses 64-bit intermediates.

##### 9.3a.4 Mana cost

Source `spell.kod GetManaCost` frozen exactly. `baseMana` is
the already-resolved `viMana` (`>= 0`; negative is
`ErrInvalidManaCost`):

```text
if baseMana == 0: return 0
cost = baseMana
if spellPower > 40: cost -= 1        (strict >, 40 gets nothing)
if spellPower > 80: cost -= 1        (strict >, 80 gets nothing)
cost -= ceil(cost * ManaReductionPercent / 100)
return bound(cost, 1, $)
```

- `ManaReductionPercent` is the already-resolved scalar
  equipment reduction (source: Princess Shield faction-rank
  5–25%; T3a MUST NOT hard-code Princess Shield). Valid
  `0..100`; outside is `ErrInvalidManaReduction`.
- Exact rounding: `(cost*percent + 99)/100` integer division
  = `ceil(cost*percent/100)` — any fractional reduction
  rounds UP (costs the player). 64-bit intermediate.
- Final nonzero cost is bounded to at least 1
  (`bound(cost,1,$)`); the `baseMana == 0` path bypasses it
  and returns 0 (source `DMSpell`-style zero-mana spells).
- Mana availability (source `CanPayManaVigor` mana leg):
  `currentMana >= cost` passes (equality passes; strict `<`
  fails). Pure helper, immutable inputs.

##### 9.3a.5 Karma requirement

```text
Qor:       required = -10 * spellLevel
Shalille:  required = +10 * spellLevel
other ordinary schools: required = 0
```

- `spellLevel` valid `1..6` (M59 spell levels); outside is
  `ErrInvalidSpellLevel`. `school` is the typed T3a domain
  `{SchoolQor, SchoolShalille, SchoolOther}` (callers map
  Kraanan/Faren/Riija/Jala/DM to `SchoolOther`; DM immortal
  bypass is runtime, not T3a); unknown values are
  `ErrInvalidSpellSchool`. No spell IDs, no faction/quest
  system.
- Eligibility (source `KarmaCheck`, equality passes both
  ways):

```text
required > 0:  casterKarma >= required  (fails only on strict <)
required < 0:  casterKarma <= required  (fails only on strict >)
required == 0: allowed
```

##### 9.3a.6 BaseMaxHP / piMinHitPoints gate

CORRECTED from the research summary (verified in source):
`CanPayCosts` gates `caster.GetLevel() < piMinHitPoints`, and
Player `GetLevel()` returns `GetBaseMaxHealth` — i.e. the
authoritative UNBUFFED BaseMaxHP, NOT current HP and NOT
buffed MaxHP. T3a freezes the generic gate over immutable
inputs:

```text
allow iff BaseMaxHP >= minimum     (equality passes; strict < denies)
```

`BaseMaxHP < 1` or `minimum < 0` is `ErrInvalidHitPointGate`.
`minimum == 0` (source default `piMinHitPoints = 0`) always
allows. Current HP MUST NOT appear in this function.

##### 9.3a.7 Spell vigor/exertion gate and charges

Source generic spell defaults: `vbCheck_Exertion = TRUE`,
`viSpellExertion` in `0..100` (default 2); outside `0..100`
is `ErrInvalidExertion`. All amounts are integer exertion;
10000 exertion = 1 vigor (shared T1 domain, no float vigor,
no live mutation):

- Availability mirrors source `HasVigor` with the STRICT
  threshold: `currentVigor > required` passes (equality
  DENIES). When the already-resolved `checkEnabled == false`
  (source `vbCheck_exertion = FALSE`), the gate is skipped
  (proceeds, full charge on success). Negative vigor input
  is `ErrInvalidExertion`.
- Full successful-cast charge: `10000 * viSpellExertion`
  (64-bit; default 20000 = 2 vigor).
- Failed-cast charge (source `SpellFailed` "half exertion"):
  `(10000 * viSpellExertion) / 2` with integer truncation.

##### 9.3a.8 Preflight reagent contract

T3a MUST NOT invent reagent item IDs. It represents an
already-resolved preflight state:

```text
ReagentAvailable    (inventory has required reagents)
ReagentSubstituted  (substitute/ReagentRing satisfies requirement)
ReagentMissing      (neither)
```

Source timing frozen: a missing-inventory requirement
satisfied by ReagentRing charges during the reagent preflight
check consumes/reserves that substitute charge BEFORE the
later SuccessChance roll. A later spell-roll failure does
NOT retroactively restore it. T3a exposes this as
DATA/transaction-plan output only (`SubstituteConsumed bool`
on the preflight plan); no inventory mutation, no charge
counters.

##### 9.3a.9 CanPayCosts ordering relevant to T3a

Source `CanPayCosts` order relevant to this milestone
(runtime/legal gates interleaved by T7 later):

```text
enabled/accessibility
BaseMaxHP minimum
rest/forget
post-cast cooldown check+arm
other runtime/legal gates (token, mana/vigor availability,
  reagent availability/substitute, karma, range/safety/target,
  target spell-resist check)
```

Critical timing invariant (source `IsOkayAttackTime` both
checks AND arms, called before the later gates, with no
disarm path): post-cast cooldown does NOT arm when an
earlier BaseMaxHP/rest/forget gate fails. Once the post-cast
cooldown check succeeds, it IS armed even if a later mana,
vigor, reagent, karma, range/safety/target gate fails. T3a
owns the timing primitive (§9.3a.10); T7 owns the complete
runtime ordering.

##### 9.3a.10 Post-cast cooldown primitive

Simulation ticks, not wall clock. Inputs
`(hasPriorAttempt, lastAttemptTick, nowTick, tickHz,
postCastSeconds)`:

```text
allowed iff NOT hasPriorAttempt
  OR unsigned mod-2^32 (nowTick - lastAttemptTick) >= postCastSeconds * tickHz
```

- On an allowed attempt the caller arms
  `lastAttemptTick = nowTick` immediately at the
  source-equivalent stage (§9.3a.9). Rejected too-early
  attempts do NOT re-arm. First attempt always allowed.
- `postCastSeconds == 0` (valid) is always allowed.
  Negative seconds, `tickHz` outside `1..120`, or
  `postCastSeconds * tickHz` overflowing int64 are
  `ErrInvalidCastTiming` / `ErrInvalidTickHz`. No
  goroutine/timer. Wrap-safe by unsigned arithmetic.

##### 9.3a.11 Payment occurs BEFORE trance; full vs failed payment

Source `UserCast` sequence frozen as binding:
`CanPayCosts`/preflight → `PayCosts` → if the payment roll
succeeds → `BeginCastingTrance`. Payment resolves BEFORE the
cast/trance timer begins. T3a returns a value/result plan; it
does NOT mutate resources.

- Successful spell roll (or ForceSuccess rescue):

```text
mana charge = full resolved mana cost (§9.3a.4)
exertion charge = 10000 * viSpellExertion
normal reagents consumed = YES (plan flag ConsumeReagents)
substitute charge = as already resolved in preflight (§9.3a.8)
trance may begin
```

- Failed spell roll without override (source `SpellFailed`
  "half mana, half exertion, no reagents"):

```text
mana charge = resolved mana cost / 2      (integer truncation)
exertion charge = (10000 * viSpellExertion) / 2
normal reagents consumed = NO
substitute charge already consumed in preflight REMAINS consumed
no trance begins
```

##### 9.3a.12 Target spell-resist cost behavior

Generic `SpellResist` of an enchantment target happens during
the source preflight. When it resists, source deliberately
invokes the ordinary `PayCosts` path to simulate a cast with
no effect, then aborts before trance. Frozen composable T3a
contract: `TargetResisted == true` → still resolve the
ordinary spell-payment roll → full or half cost per that
roll → no effect → no trance. Do NOT confuse this
enchantment-resist gate with T2 `ResistanceCheck` for numeric
damage. No SpellResist algorithm in T3a; T7/later spell
runtime supplies the resolved `TargetResisted` decision.

##### 9.3a.13 Trance duration and sim ticks

Source `GetTranceTime` frozen exactly:

```text
if baseCastMs == 0: tranceMs = 0
else: tranceMs = (baseCastMs * (150 - spellPower)) / 100
```

- ONE truncation (`*` first, 64-bit intermediate, then
  `/100`). Normal power 1..99 yields 149%..51%. Negative
  base is `ErrInvalidCastTiming`; spell power is §9.3a.1.
  (Source immortal-DM zero-trance is runtime, not T3a.) No
  Warp Time implementation; a future resolved modifier may
  wrap this stage.
- Milliseconds → sim ticks (no wall-clock timer goroutines
  in sim): `ticks = ceil(durationMs * tickHz / 1000)` so a
  cast never completes earlier than the source duration.
  64-bit intermediate; negative ms, `tickHz` outside
  `1..120`, or product overflow are domain errors. No hidden
  floating point. Boundary vectors (§9.3a.20) pin 0/1/600/
  1000/1500/5000/30000 ms at 20/60/120 Hz.

##### 9.3a.14 Trance interruption and completion

Resources were already spent before trance (§9.3a.11), so:
trance interrupted → no spell effect, NO refund (source
`TranceBroken` is message+sound only). The runtime event
that breaks trance is NOT T3a; T3a exposes the value
`TranceRequired bool` (derived from `tranceMs > 0`) and owns
no enchantment/timer state. At natural trance completion
source revalidates targets/legality (may Deflect, then
`CastSpell`) and does NOT pay costs again — frozen
no-second-payment contract; revalidation, Deflect, and live
effects belong to T7/later systems.

##### 9.3a.15 Generic AttackSpell base damage and Mana Focus

Source `atakspel.kod CastSpell` frozen exactly:

```text
damage = inclusive Random(min, max)     (both endpoints reachable)
```

For a normal PLAYER cast, not an item cast:

```text
damage = (damage * (50 + spellPower/2)) / SPELLPOWER_MAXIMUM
```

- Truncation order: `spellPower/2` truncates FIRST, then
  multiply, then `/99` truncates (64-bit intermediate).
  Divisor is `SPELLPOWER_MAXIMUM = 99`, never 100. Power
  is §9.3a.1 (`min > max` is `ErrInvalidRange`; negative
  bounds are `ErrInvalidDamageValue`).
- Mana Focus (ordinary player non-item AttackSpell with the
  focus flag set; inputs are resolved scalars
  `ManaFocusActive bool`, `ManaFocusPower`,
  `ManaFocusBonus` — no enchantment implementation):

```text
if ManaFocusActive:
    damage += ((ManaFocusPower * ManaFocusBonus) / SPELLPOWER_MAXIMUM) + 1
```

  Multiply-then-divide (single truncation), then
  unconditional `+1` (source: the `+1` applies even when
  the bonus scalar is 0). Negative focus inputs are
  `ErrInvalidCombatStat`.

##### 9.3a.16 Player / monster / item-cast damage and resource differences

Source-audited, frozen via the explicit origin domain
`CastOrigin {OriginPlayer, OriginItem, OriginMonster}`:

```text
OriginPlayer  (normal player cast):
    spell-power scaling (§9.3a.15) + Mana Focus allowed;
    full mana/vigor/reagent payment (§9.3a.11);
    karma gate applies.
OriginItem    (player item/scroll/wand cast, bItemCast=TRUE):
    NO spell-power scaling, NO Mana Focus (raw roll to AssessDamage);
    NO mana/vigor/inventory-reagent payment;
    karma gate STILL applies unless the resolved ItemSkipsKarma
    policy input is true (source bCheckKarma, default enforced).
    Item charge consumption itself is later inventory, not T3a.
OriginMonster (non-player cast):
    NO scaling, NO Mana Focus; NO costs of any kind
    (source CanPayCosts/PayCosts no-op for non-players).
```

Unknown origin is `ErrInvalidCastOrigin`. T3a implements no
item consumption and no monster AI.

##### 9.3a.17 Generic attack-spell result and absolute policy

T3a produces only PRE-APPLICATION spell damage and
metadata: `{Damage, Origin, Policy}`. It does NOT call
`ApplyDefenseModifiers`, `ApplyResistance`,
`ApplyPlayerDamageCaps`, HP mutation, or death. Runtime
composition is later (§9.3a.18, §9.3c).

T3a defines the narrow policy value
`DamagePolicy {PolicyOrdinary, PolicyAbsolute}`
representing source `absolute`: ordinary spells take the
normal resistance pipeline (pure-spell armor bypass per
§9.2.18 still applies inside T2); absolute spells bypass
numeric resistance and bypass ordinary player damage caps
where source requires (source player `AssessDamage` skips
defense+resistance+bonus+floor-1+both-caps when absolute;
monster `AssessDamage` skips resistance only). T3a
implements NO absolute damage formula itself (Illusionary
Wounds is T3b); the representation exists so T3b/T7 compose
without ad-hoc booleans. Unknown policy is
`ErrInvalidDamagePolicy`.

##### 9.3a.18 T1/T2/T3 pipeline boundary

Full eventual damage order frozen (no premature universal
`ResolveDamage()` that erases these differences):

```text
Weapon attack:
  T1 raw weapon damage -> T2 defense modifiers -> T2 resistance
  -> resolved bonuses -> T1 player caps -> T4 HP mutation -> T5 death
Ordinary AttackSpell (armor DamageReduce bypassed by T2's pure-spell rule):
  T3 raw spell damage -> T2 damage-class defense stage -> T2 resistance
  -> resolved bonuses -> applicable T1 player caps
  -> T4 HP mutation -> T5 death
Absolute special spell:
  T3b special raw/absolute calculation
  -> bypass source-defined resistance/caps -> T4/T7 exact special HP rule
```

A T3a test composes generic AttackSpell raw damage through
the REAL T2 pure-spell defense stage + resistance to prove
no armor DamageReduce but full resistance; T3a production
never calls T1 caps.

##### 9.3a.19 Stable domain errors

`errors.Is`-compatible sentinels for public-domain errors
(no string parsing; no dozens of hyper-specific errors):

```text
ErrInvalidSpellPower       (power outside 1..99)
ErrInvalidSpellSchool      (unknown CastSchool value)
ErrInvalidSpellLevel       (spell level outside 1..6)
ErrInvalidManaCost         (negative base mana)
ErrInvalidManaReduction    (percent outside 0..100)
ErrInvalidExertion         (exertion outside 0..100, or negative vigor)
ErrInvalidHitPointGate     (BaseMaxHP < 1, or minimum < 0)
ErrInvalidCastTiming       (negative durations, overflow)
ErrInvalidSquaredDistance  (negative squared distance)
ErrInvalidCastOrigin       (unknown CastOrigin value)
ErrInvalidDamagePolicy     (unknown DamagePolicy value)
```

plus reuse of existing T1/T2 errors: `ErrNilRNG`,
`ErrInvalidRange`, `ErrInvalidHitRoll`,
`ErrInvalidCombatStat`, `ErrInvalidDamageValue`,
`ErrInvalidTickHz`, `ErrInvalidVictimSnapshot` where the
same domain condition applies. Deterministic under
scripted RNG; identical RNG + identical inputs yield
identical results.

##### 9.3a.20 Golden vectors and property invariants (normative minimum)

Success base `((100-req)*power/100)+req`: (req 10, power 1)
→ `(90*1)/100+10 = 0+10` = 10; (req 25, power 50) →
`(75*50)/100+25 = 37+25` = 62; (req 50, power 99) →
`(50*99)/100+50 = 49+50` = 99 → bound 95; (req 10, power
99) → `(90*99)/100+10 = 89+10` = 99 → 95; low clamp: (req
1, power 1) → 1 → 5. No-LOS: chance 60, squaredDistance 0
→ distance 0 `< 30` → 60; squaredDistance 120 → distance
30 `== 30` → unchanged 60; squaredDistance 200 → distance
50 `> 30` → 30; odd chance 61, squaredDistance 120 →
distance 30, `61/2 = 30`, equal → unchanged 61. d100:
`1`, `chance`, `chance+1`, `100` boundaries with
`d100 <= chance` success. ForceSuccess flips a scripted
failed roll to success with full-payment plan.

Mana: base 0 → 0 at any power; base 8 power 40 → 8, power
41 → 7, power 80 → 7, power 81 → 6; base 8 power 81 pct
0 → 6; pct 25 → `6-(150+99)/100 = 6-2` = 4; pct 100 →
`6-6` = 0 → bound 1; base 1 power 99 pct 100 → 1 (floor).
Karma: Qor L1 → −10, Qor L6 → −60, Shalille L1 → +10,
Shalille L6 → +60, other → 0; caster exactly threshold
allows, one point wrong-side denies. BaseMaxHP gate:
`Base < min` denies, `==`/`>` allows. Exertion: disabled
check proceeds; `vigor == required` denies (strict),
`required+1` allows; full `10000*e`, failed half with odd
truncation (`e = 3` → 30000/15000). Cooldown: first
attempt allows; one tick early rejects; exact boundary
allows; u32 wrap correct; 0 postcast seconds allows.
Trance: base 600 ms power 1 → `(600*149)/100` = 894 ms;
base 1000 power 50 → 1000 ms; base 5000 power 99 →
`(5000*51)/100` = 2550 ms; base 30000 power 99 → 15300 ms;
base 0 → 0 at any power. Ticks `ceil(ms*Hz/1000)`: 1 ms @
20 Hz → 1; 600 ms @ 20 Hz → 12; 1000 ms @ 60 Hz → 60;
1500 ms @ 20 Hz → 30; 5000 ms @ 120 Hz → 600.
AttackSpell (Fireball-like 8..12 scripted min/max): power
1 → `(8*(50+0))/99 = 400/99` = 4 .. `(12*50)/99 =
600/99` = 6; power 50 → `(8*75)/99 = 600/99` = 6 ..
`(12*75)/99 = 900/99` = 9; power 99 → `(8*99)/99` = 8 ..
12 (a `/100` implementation fails the power-50 vectors).
ManaFocus (bonus 5): inactive → unchanged; active focus
power 1 → `+((1*5)/99)+1 = +1`; focus 99 → `+(495/99)+1
= +6`; bonus 0 active → `+1`; monster/item origins ignore
focus. Origin matrix: identical raw roll + power proves
player-scaled vs item-raw vs monster-raw.

Property invariants: success base before the no-LOS stage
respects the frozen 5..95 bound only at that stage (the
post-distance value is intentionally unclamped);
nonzero-base mana cost stays `>= 1`; full payment `>=`
failed payment componentwise; failed normal casts consume
no normal reagents; trance duration deterministic in
(power, base); postcast timing wrap-safe; identical
RNG/input → identical result. Monotonicity is asserted
only where source guarantees it (no invented monotonicity
across the strict `>`/`>=` tier edges).

#### 9.3b M5-T3b special spell-damage archetypes (normative, v0.3.28)

T3b remains a PURE/VALUE sim-domain layer: deterministic mechanics
over immutable scalar/value inputs plus the injected RNG. Normative
source: this section. Research reference: `docs/meridian59.md` §7.5
(as corrected by the v0.3.28 audit). Vendored sources audited:
`kod/object/passive/spell/persench/touchatk.kod` (+ `touchatk/
zap.kod`, `icyfing.kod`, `acidtch.kod`, `holytch.kod`,
`flametch.kod`), `kod/object/passive/spell/persench.kod`
(identity `ModifyHitRoll`), `.../battler/player.kod`
(`GetOffense`, `TryAttack` cost gates, touch wield rule),
`kod/object/passive/spell/atakspel/illwound.kod`
(`CastSpell` override, `GetHPLoss`, `GetDuration`,
`EndEnchantmentEffects`), `kod/object/passive/spell/atakspel/
vampdrn.kod` (`DoSideEffect`), `kod/object/passive/spell/
earthqua.kod` (`CastSpell` severity, `ComputeDamage`,
item-self, environmental), `kod/object/passive/spell/
walspell.kod` (+ `walspell/firewall.kod`, `ltngwall.kod`,
`ifirewal.kod`), `kod/object/active/wallelem.kod`
(`CheckForEffect`, `PeriodicEffect`, affected dedup, gates),
`kod/object/active/wallelem/wallfire.kod`,
`wallltng.kod`, `kod/object/passive/pfirewll.kod`,
`pltngwll.kod`. No GPL KOD/C text is copied: mechanics only
are reimplemented. All integer division truncates toward zero
(C semantics); intermediate products use 64-bit widths, with
overflow-safe SIGNED arithmetic wherever a signed operand
(negative karma, `HP-1`) can occur — never a non-negative-only
helper on a signed operand.

T3b OWNS: TouchAttackSpell combat composition values, touch
base-damage scaling, touch duration, the source-audited Holy
Touch damage modifier; Illusionary Wounds HP-loss formula,
duration/refund contract; Vampiric Drain heal-from-damage
side-effect formula; Earthquake severity, squared-distance
falloff, normal/environmental/item-self damage formulas; wall
max-damage arithmetic, element lifetime arithmetic, periodic
jitter, ordinary fire/lightning rolls, illusionary-wall
damage/refund calculation; special-spell damage
policy/signature values; golden/property/fuzz tests.

T3b does NOT own (and MUST NOT implement): authoritative HP
mutation or healing (M5-T4/T7); death (M5-T5/T7); real cast
routing (M5-T7); 103/104 gateway handling (M5-T7); world
target enumeration, room object creation, wall placement
geometry (later runtime/world); wall goroutines/timers
(NEVER — later deterministic sim/runtime owns scheduling);
per-target wall affected-set runtime state (later
deterministic sim/runtime; T3b documents the contract only);
LOS queries, room flags, safety/PK checks (world/runtime,
M5-T6/T7); kill attribution (M5-T5/T7); advancement (M6);
named spell/item catalog (M9); inventory/reagents (M7/M9/T7
seam); Store/PG (NONE); protocol changes (NONE).

The live sim entity gains NO new fields in T3b
(`entity.go`, `engine.go`, `ingress.go` untouched): no
HP/MaxHP/Mana/Vigor/Stomach/regen/healing state.

Damage pipeline boundaries (no universal `ResolveDamage`):

```text
Ordinary special spell (quake, ordinary walls, vamp raw):
  T3b raw/special damage -> T2 defense-class handling -> T2 resistance
  -> future resolved bonuses -> applicable T1 player caps
  -> T4 HP mutation -> T5 death
Touch attack (COMBAT-STROKE spell, weapon AND spell domains):
  T3b touch raw damage -> T2 mixed weapon+spell defense handling
  -> T2 resistance -> future resolved bonuses -> T1 player caps
  -> T4 HP mutation
Illusionary Wounds / illusionary wall (absolute):
  T3b absolute loss calculation -> bypass T2 numeric resistance
  -> bypass ordinary T1 player hit caps -> T4/T7 exact HP application
```

##### 9.3b.1 Touch offense components

Touch is a combat-stroke spell: the touch spell ability is the
Stroke, and proficiency is (source `touchatk.kod GetProf`):

```text
MysticismContribution = (Mysticism * 3) / 2
Proficiency = max(PunchAbility, MysticismContribution)
```

Integer order is binding: `Mysticism * 3` first (64-bit),
then `/ 2` — NOT `Mysticism * (3/2)`. `Mysticism` is the
already-resolved effective attribute; `PunchAbility` the
already-resolved Punch skill (0 when unknown). Negative
inputs are `ErrInvalidCombatStat`. Normative API conceptually
`TouchProficiency(punchAbility, mysticism int) (int, error)`.

Future composition uses the REAL T1 functions (no second
offense/hit formula): Touch Stroke + Touch Proficiency +
resolved Aim + resolved BaseMaxHP + resolved attack modifiers
→ T1 `PlayerOffense` → T1 `HitChance`/`RollHit`. A test MUST
compose T3b with the real T1 functions and MUST fail if a
hit-factor bonus is added, if Mysticism 1.5 rounds wrong, or
if the Punch/Mysticism max is reversed.

`viHit_Factor` audit conclusion (mandatory anti-footgun,
verified by exhaustive consumer grep): touch subclasses
carry `viHit_Factor` classvars (generic 80, Zap 50, Icy 60,
Acid 10, Holy 15, Flame 25) but the current live Player
`GetOffense` path (GetStroke/GetProf/Aim/BaseMaxHP/weapon
`ModifyHitRoll`/attack modifiers; touch `ModifyHitRoll` is
identity) NEVER reads them. Voxilian MUST NOT add a
hit-factor bonus merely because the classvar exists.

Touch attack-modifier behavior (source `touchatk.kod`): the
generic TouchAttackSpell reports `GetParryAbility() = 0`,
`CanBlock() = TRUE`, `CanParry() = TRUE`, `CanDodge() =
TRUE`. Meaning: an incoming touch attack CAN be defended
against with the victim's ordinary defensive capabilities
(T2 owns defense semantics; no additional evasion rolls),
while a touch spell as the caster's effective weapon
contributes zero parry ability.

##### 9.3b.2 Touch damage base

Source `touchatk.kod FindDamage` frozen exactly:

```text
r = inclusive Random(minDamage, maxDamage)
half = r / 2                  (integer truncation BEFORE power multiply)
damage = half + (half * spellPower) / 99 + 1
damage = DamageFactors(damage)   (generic identity; §9.3b.3 overrides)
damage = bound(damage, 1, $)
```

- Divisor is `SPELLPOWER_MAXIMUM = 99`. Generic
  `DamageFactors` is identity. Final floor is 1
  (`bound(damage,1,$)`); no upper cap here (later
  `AssessDamage` caps belong to T1/T7 composition).
- No Might bonus, no weapon quality, no weapon proficiency
  flat bonus, no generic T1 `RawWeaponDamage`: touch has its
  OWN source formula. Spell power is the T3a valid `1..99`
  domain; `min > max` is `ErrInvalidRange`; negative bounds
  are `ErrInvalidDamageValue`.

##### 9.3b.3 Touch damage signature

Touch attacks carry BOTH domains (source defaults
`viAttackType = ATCK_WEAP_UNARMED+ATCK_WEAP_PUNCH =
0x2000+0x4000`, subclass `viSpellType` overrides; source
bits preserved): T3b takes already-resolved
`WeaponAttackBits`/`SpellAttackBits` (or reuses the T2
`DamageSignature`) — NO named spell IDs. The default/source
family pairs unarmed/punch weapon bits with one spell
subtype (SHOCK/COLD/ACID/HOLY/FIRE `+ SPELL_ALL 0x0001`)
supplied by the touch spell. A touch with both domains
nonzero MUST classify through the existing T2 mixed
weapon+spell rule (`ClassifyDamageClass`); neither domain
is counted twice. T3b implements no resistance itself.

##### 9.3b.4 Touch duration

Source `touchatk.kod GetDuration` frozen exactly:

```text
secondsUnit = inclusive Random(spellPower/3, spellPower/2)
secondsUnit = bound(secondsUnit, 10, 75)
durationMs = secondsUnit * 6 * 1000
```

Truncation points: integer `spellPower/3` and
`spellPower/2` BEFORE the random draw; `*6*1000` after the
10..75 bound (64-bit; product overflow is a domain error).
Spell power is T3a `1..99`. Value-only: no timers. Future
runtime composes with the existing T3a `CastTicks`
conversion; no duplicate tick conversion.

##### 9.3b.5 Touch per-hit resource cost

Source `player.kod TryAttack` frozen: the CanPayCosts gate
and the PayCosts charge apply ONLY to `Skill` strokes
("spells have already been cast" / "Only check skills,
because spells are already cast"). A touch spell, already
cast, pays NO mana, NO spell exertion, NO skill exertion,
NO reagents per swing. T3b charges nothing per hit. Normal
combat swing timing remains T1/T7 runtime ownership.

##### 9.3b.6 Touch subclass audit and Holy Touch modifier

Source-audited: Zap, Icy Fingers, Acid Touch, Touch of
Flame override ONLY damage signature (spell subtype),
range, mana/cost, the dead `viHit_Factor` classvar,
presentation, and reagents — NOT the damage formula. ONLY
Holy Touch overrides `DamageFactors`. Frozen explicitly
(source `holytch.kod DamageFactors`; victim-undead and
victim-karma are already-resolved inputs — no victim
object, no `IsUndead`/`GetKarma` callbacks, no HolyTouch
catalog/proto ID):

```text
undead victim:  damage = damage * 2
non-undead:     damage = damage + ((-victimKarma) * damage) / 200
```

- C integer truncation toward zero on the `/200`
  (64-bit SIGNED intermediate; negative karma is an
  ordinary resolved input, NOT an error).
- Consequences: negative karma → more damage, zero karma
  → unchanged, positive karma → less damage
  (≈ ±50% at ±100 karma); undead → exactly double with
  the karma path skipped. No karma lookup in T3b.

##### 9.3b.7 Illusionary Wounds victim and base formulas

Immutable victim snapshot (conceptually
`IllusionaryVictim{Kind PlayerOrMonster, Intellect,
Difficulty, MaxHP, HP}`; only the selected kind's fields
are consumed; no live entity pointer):

- Player: `MaxHP` = source `GetMaxHealth` (BUFFED max
  health, NOT BaseMaxHP); `Intellect` = already-resolved
  effective Intellect within the source-valid domain
  (hostile huge integers MUST NOT overflow silently —
  validate or bound before multiplying).
- Monster: `MaxHP` = source `ReturnMaxHitPoints`;
  `Difficulty` = already-resolved difficulty.
- Living target only: `HP >= 1`, `MaxHP >= 1`;
  otherwise `ErrInvalidSpecialVictim`.

Source `illwound.kod GetHPLoss` frozen exactly:

```text
Player:   baseDamage = 17 + (50 - Intellect) / 10
Monster:  baseDamage = 30 - bound(Difficulty * 2, 1, 20)
loss = (baseDamage * spellPower) / 100
```

- Divisor is literally `100`, NOT 99. `Difficulty*2`
  uses 64-bit signed math before the `bound(...,1,20)`.
  Spell power is T3a `1..99`.

##### 9.3b.8 Illusionary Wounds caps, policy, duration, refund

Binding cap order (source: MaxHP/3 first, then HP−1):

```text
loss = bound(loss, 0, MaxHP/3)     (floor division)
loss = bound(loss, 0, HP-1)
```

Thus: never lethal (HP=1 → loss 0); CAN return 0 (low
power, high Intellect/Difficulty, low HP, floor
division). Do NOT call `ApplyPlayerDamageCaps`,
`ApplyResistance`, or `ApplyDefenseModifiers`: this is
the absolute path (`pbAbsolute = TRUE`; source player
`AssessDamage` skips defense+resistance+bonus+floor-1+
both-caps; monster `AssessDamage` skips resistance).
T3b produces the loss value with `PolicyAbsolute` only;
T4/T7 own HP application.

Source `GetHPLoss` exposes an optional final `iFactor`
division (`if iFactor > 1 { loss = loss / iFactor }`
after both caps). Exhaustive caller audit: NO live
MVP-relevant caller passes `iFactor > 1` (both call
sites — direct cast and illusionary wall — omit it).
Frozen: Voxilian T3b implements the reachable factor-1
behavior ONLY (division skipped); no generic public
factor parameter mirrors unreachable source API.

Duration (source `GetDuration`):

```text
durationMs = 20000 + spellPower * 750
durationMs = bound(durationMs, 20000, 80000)   (20 s..80 s)
```

64-bit intermediate; spell power T3a `1..99`
(power 99 → 94250 → capped 80000). Value-only, no timer.

Refund (source `StartEnchantment #state=iDamage` +
`EndEnchantmentEffects`): the INITIALLY APPLIED loss
becomes enchantment state; on expiration, if the victim
is alive restore that STORED applied amount, else
restore 0. Never a re-roll, never a re-computation.
T3b exposes conceptually
`IllusionaryRefund(appliedLoss int, victimAlive bool)
int` (or encodes it in a result value): no healing
mutation, no timer state, no enchantment map.

Source randomly chooses an apparent elemental spell for
presentation/messages; this does NOT affect the absolute
arithmetic. T3b MUST NOT implement random fake-spell
selection, localized text, sound, or animation.

##### 9.3b.9 Vampiric Drain side effect

Vampiric Drain uses the GENERIC T3a AttackSpell pipeline
(source `vampdrn.kod`: `piDamageMin/piDamageMax =
12/18`, `piManaFocusBonus = 0` — the focus `+1` still
applies when focused per §9.3a.15; no `CastSpell`
override). T3b owns ONLY the heal number, computed from
the POST-application damage result (source `DoSideEffect`
receives `iDamage` AFTER `AssessDamage`; `$` = killed).
Future runtime order: T3a raw → T2 mitigation/resistance
→ T1 applicable caps → T4 apply damage → T3b heal
formula from the applied result → T4 apply healing.

Source `DoSideEffect` frozen (divisor constant
`DAMAGE_FACTOR_TO_HEAL = 2`):

```text
nonlethal appliedDamage:  heal = bound(appliedDamage / 2, 1, $)
lethal (killed):          heal = bound(resolvedBaseDamageMax / 2, 1, $)
```

- Voxilian uses an explicit `killed bool` (never nil
  magic). Integer truncation: applied 0→1, 1→1, 2→1,
  3→1, 4→2, 17→8. The lethal path IGNORES the applied
  scalar and uses the caller-supplied resolved prototype
  max (source Vampiric Drain `piDamageMax = 18` → heal 9;
  `18` is a TEST vector only, never production catalog
  content). No HP state, no `GainHealth`, no T3a raw
  damage duplication in T3b.

##### 9.3b.10 Earthquake severity and squared-distance falloff

Source normal cast (`earthqua.kod`): `viMin_damage = 5`,
`viMax_damage = 9` (mechanics constants for this
archetype, not a catalog spell ID).

```text
severity = 1 + spellPower / 25        (integer division)
```

Spell power T3a `1..99`; no invented clamp. Golden
boundaries: 24→1, 25→2, 49→2, 50→3, 74→3, 75→4, 99→4.
Invalid severity inputs to downstream helpers are
`ErrInvalidEarthquakeSeverity` (severity < 1).

Source constants: full-damage distance 8, zero-damage
distance 20; input is already-resolved SQUARED distance
(no sqrt, no float; negative is
`ErrInvalidSquaredDistance`):

```text
if squaredDistance <= 64:   percent = 100
else if squaredDistance > 400: percent = 0
else: percent = 100 * (400 - squaredDistance) / (400 - 64)
```

- Integer truncation AFTER the `100*(...)` multiplication
  (64-bit). Exactly 400 yields 0 via the interpolation
  branch; above 400 is also 0. Full table: 0→100,
  64→100, 65→interpolated, mid literal required, 399→,
  400→0, 401→0. Tests MUST include vectors that fail if
  linear distance is used instead of squared distance.

##### 9.3b.11 Earthquake damage modes

Caster mode (source `ComputeDamage`), operation order
binding:

```text
roll = inclusive Random(5, 9)
damage = (roll * severity) * percent / 100
```

Left-to-right: `(roll*severity)` first (64-bit), then
`*percent`, then ONE truncation at `/100`. Zero percent
may produce zero intermediate damage — do NOT floor to
1 in T3b (T2/T1/runtime own later stages).

Environmental mode (source, no caster position):

```text
damage = inclusive Random(5, 9) * severity
```

Item-cast self damage (source scroll-punishment rule):
for a PLAYER using an Earthquake item, caster
self-damage is `MaxDamage * severity` with `MaxDamage =
9` (mechanics constant, not a catalog ID) — NO RNG for
this self-hit. Normal non-item player self-damage uses
caster-mode `ComputeDamage` at squared distance zero
instead. Freeze the distinction; represent
caster/environmental modes explicitly. No room object or
blame target in T3b.

Signature/policy: `viAttack_spell = SPELL_ALL +
QUAKE` (0x0001+0x0080); weapon domain none; policy
ORDINARY (all source `AssessDamage` calls omit
`#absolute=TRUE`). Therefore T2 armor DamageReduce is
bypassed as pure spell, T2 resistance still applies,
and normal player caps may later apply. No absolute
behavior.

World behavior OUT (lives in source, NOT ported): room
target enumeration, guildhall foyer filtering, boss
exceptions, NPC/shopkeeper filtering, rumble/cast
disruption, messages, kill attribution, player flags.
T3b returns damage math only.

##### 9.3b.12 Wall mechanics domain

Pure mechanics for three source wall archetypes only —
ordinary fire, ordinary lightning, illusionary fire —
via a small mechanics enum (conceptually
`WallDamageKind{WallFire, WallLightning,
WallIllusionaryFire}`). This is NOT a spell/proto/item/
database/protocol ID; no named catalog table in sim; no
names/descriptions/resources. Additional formations
(e.g. Ring of Flames) may later reuse these generic
primitives with content-supplied values; do NOT expand
this task into every WallSpell subclass.

Placement arithmetic (source spell side):

```text
Fire:       maxDamage = spellPower / 6,  bound(maxDamage, 1, 16)
Lightning:  maxDamage = spellPower / 4,  bound(maxDamage, 1, 25)
```

Pin fire vectors power 1/5/6/95/96/99 (truncation +
clamps) and lightning low/ordinary/upper-bound vectors.

Illusionary Firewall does NOT convert power to
ordinary wall `maxDamage`: it passes `spellPower`
DIRECTLY to the illusionary WallOfFire element, later
consumed as Illusionary-Wounds spell power. Never run
`power/6` on the illusionary wall (§9.3b.14 reuses IW).

Base lifetimes (placement; NOT yet final element
lifetime):

```text
Fire/Illusionary:  baseDurationSeconds = spellPower * 2 + 30,
                   bound(..., 30, 180)
Lightning:         baseDurationSeconds = spellPower * 2 + 20,
                   bound(..., 20, 120)
```

Element final lifetime (active fire/lightning AND both
passive fillers apply the constructor jitter; source
`GetDuration`/inline constructor):

```text
seconds = inclusive Random(baseDurationSeconds - 20,
                           baseDurationSeconds + 20)
durationMs = seconds * 1000
durationMs = bound(durationMs, 30000, 200000)
```

Pure function over injected RNG; no timer, no
`time.Now`. Note the 30 s floor matters at the low
end (spell-side durations reach 20 s).

Periodic interval (active elements; source
`EFFECT_INTERVAL = 1500 ms`): every period draws a fresh
`percent = inclusive Random(90, 110)` and returns
`delayMs = (1500 * percent) / 100` — exact range
1350..1650 ms with integer source arithmetic. No
scheduler, no ticker, no goroutine: return the next
delay value only. Each source random operation gets
exactly one RNG draw (lifetime/period/damage draws are
never combined or pre-rolled).

Ordinary wall damage (fire/lightning active element
effect):

```text
rawDamage = inclusive Random(0, maxDamage)
```

Future runtime applies ordinary T2 spell resistance
(Fire → FIRE signature, Lightning → SHOCK signature);
policy ORDINARY, no absolute flag. Zero is a legitimate
pre-application value — T3b MUST NOT floor it to 1. Do
not run T2 inside the wall primitive; cross-stage tests
compose it separately.

Active vs passive elements: source 9-element placement
alternates 5 active damaging elements + 4 passive
filler elements (`PassiveWallofFire`,
`PassiveWallofLightning`); passives provide
appearance/lifetime only and NEVER run the active
periodic damage path. Freeze the distinction; do NOT
implement eight-direction placement geometry, rows/
cols, angles, or world objects.

Once-per-period contract (for future runtime; T3b
documents it and exposes only pure policy values —
NO `map[EntityID]`, mutex, timer queue, scheduler, or
wall registry in T3b): an active wall element affects a
target at most once per wall-element period;
movement-triggered effect and periodic scan share that
suppression domain; the affected set clears at the
beginning of each periodic cycle.

Wall targeting policy is DEFERRED runtime (documented,
not implemented, no live room/player objects in any
wall math function): active walls do not affect their
caster by default; target must be in range + LOS;
NO_COMBAT/NO_MOB_COMBAT can suppress; the player
moved-since-entry gate applies; player safety/
AllowPlayerAttack can suppress harmful effects; a
suppressed player is still considered affected for
that cycle.

##### 9.3b.13 Illusionary wall damage

Source element threshold (exact):

```text
if spellPower < 35:  no illusionary damage effect
```

Eligible at exactly 35. Test 34 → no effect, 35 →
effect path.

When eligible:

```text
maxIllusionaryLoss = IllusionaryWoundsLoss(victim, spellPower)
if maxIllusionaryLoss <= 0:  no damage/enchantment effect
else: rawLoss = inclusive Random(0, maxIllusionaryLoss)
```

- Policy ABSOLUTE (source `#absolute=TRUE`):
  ordinary numeric resistance/caps bypassed.
- MANDATORY stage ownership: the illusionary wall MUST
  call/reuse the production IW loss primitive — no
  copy/paste of the IW formula inside wall code (a test
  proves the shared path).
- The refund-state amount derives from the ACTUALLY
  APPLIED absolute loss (the rolled `rawLoss` as passed
  to future application), never from the maximum
  possible loss. Use the regular IW duration for that
  spell power. No enchantment is started in T3b.
- Non-lethal by construction (`maxIllusionaryLoss <=
  HP-1`, `rawLoss <= maxIllusionaryLoss`): prove the
  property; do NOT add a second arbitrary non-lethal
  cap.

Wall presentation OUT: burn/shock text, sounds, light
source, animation, outlaw warning prose, dissipate
prose. Domain results only.

##### 9.3b.14 Stable domain errors

Reuse existing errors where ownership is exact:
`ErrInvalidSpellPower`, `ErrInvalidCombatStat`,
`ErrInvalidSquaredDistance`, `ErrInvalidDamageValue`,
`ErrInvalidRange`, `ErrNilRNG`, `ErrInvalidCastTiming`.
Narrow T3b additions only where genuinely needed:

```text
ErrInvalidSpecialVictim      (impossible IW victim snapshot:
                              unknown kind, MaxHP < 1, HP < 1)
ErrInvalidWallKind           (unknown WallDamageKind value)
ErrInvalidEarthquakeSeverity (severity < 1)
ErrInvalidWallLifetime       (impossible wall lifetime input:
                              negative base seconds)
```

`errors.Is` matching; no string parsing. Exact names
flexible but frozen once implemented.

##### 9.3b.15 Golden vectors and property invariants (normative minimum)

Touch: proficiency Punch-wins / Mysticism-wins /
equality / odd-Mysticism truncation (`(m*3)/2`
before max); damage min/max rolls at power 1/50/99
plus an odd raw roll proving half-before-multiply;
one REAL `TouchProficiency → PlayerOffense →
RollHit` composition; one REAL touch raw →
`ClassifyDamageClass` (mixed) →
`ApplyDefenseModifiers` (existing T2 2/3 behavior) →
resistance composition. Holy Touch: undead 2x;
karma negative/zero/positive; one /200-truncation
vector; overflow-safe signed proof.

Illusionary Wounds: player Intellect 50 / lower
Intellect at power 1/50/99; monster low/ordinary/
high-clipped difficulty; caps MaxHP/3 boundary,
HP−1 tighter, HP=1 → 0; duration power 1 /
80 s-cap threshold / 99; refund alive→exact,
dead→0. Properties: loss ≥ 0, ≤ floor(MaxHP/3),
≤ HP−1, never lethal; duration 20 s..80 s.

Vampiric Drain: applied 0→1, 1→1, 2→1, 3→1, 4→2,
17→8; lethal base-max 18→9 with applied scalar
ignored. Heal ≥ 1 on a valid side-effect event.
Cross-stage test: T3a raw → T2 resistance →
test-only applied → T3b heal, with a raw-direct
control proving order matters.

Earthquake: severity 24→1, 25→2, 49→2, 50→3, 74→3,
75→4, 99→4; squared 0/64→100, 65→interpolated,
mid literal, 399, 400→0, 401→0 (with linear-distance
killers); damage forced rolls 5/9, zero-percent
result, environmental mode, normal self at sq=0,
item self `9*severity`. Properties: percent 0..100;
sq≤64→100; sq≥400→0; monotonic non-increasing in
distance. One REAL quake raw → T2 pure-spell class
→ quake resistance composition (armor bypassed,
resistance applies; no T3b cap).

Walls: fire maxDamage power 1/5/6/95/96/99;
lightning low/ordinary/upper; base durations
fire/lightning/illusionary; final lifetime forced
min/max jitter + 30 s clamp + upper behavior;
period 90→1350, 100→1500, 110→1650; ordinary
damage forced 0 and forced max; illusionary power
34/35, maxLoss 0, forced random 0/maxLoss.
Properties: delay 1350..1650; ordinary raw
0..maxDamage; illusionary raw ≤ IW max; illusionary
never lethal; same inputs + same scripted RNG →
same output.

T3a/T3b math MUST NOT introduce room goroutines, wall
timers, world-object goroutines per effect,
`time.Sleep`, or per-spell `time.Ticker`. Later
runtime/world integration uses deterministic sim
ownership.

#### 9.3c M5-T7 authoritative attack/cast runtime integration

T7 owns: real C→S 103 attack routing; real C→S 104 cast
routing; typed sim-owner combat commands; composition of
T1/T2/T3a/T3b mechanics; authoritative T4 HP/mana/vigor
mutation; T5 death handoff; T6 safety/personal-state
interaction where required; runtime cooldown ownership;
spell/weapon/loadout resolver seams; actual mana/exertion
charging; reagent transaction/inventory seam; damage
application; hit/cast result events; gateway result
transport; scripted-duel integration proof. Depends on
M5-T1, M5-T2, M5-T3a, M5-T3b, M5-T4, M5-T5, M5-T6. Opcode
ownership: 103/104 attack/cast → M5-T7; T1/T2/T3a/T3b own
pure mechanics only and MUST NOT implement 103/104
handlers. The M5 exit gate sits after T7.

### 9.4 M5-T4a authoritative player-vitals state/mutation core (normative, v0.3.29)

T4a OWNS: the canonical sim-domain player-vitals value; HP/BaseMaxHP/MaxHP
mutation primitives; ordinary and over-max/vamp healing semantics; mana/
max-mana mutation primitives; initial-mana and node-mana arithmetic;
Vigor/rest-threshold/exertion accumulator semantics; pure health/mana/rest
interval calculations; pure lazy stomach-decay calculation; validation and
stable errors; the durable-vitals JSON compatibility contract; golden/
property/fuzz tests. T4a is pure/value: no timers, no goroutines, no clock,
no wall-clock timestamps, no entity fields, no gateway, no Store.

T4a does NOT own (M5-T4b owns ALL of the following, deferred): attaching
vitals to live sim entities; owner-local entity mutation APIs; health/mana
timer scheduling; rest start/stop scheduling; moved-since-entry regen
gating; runtime timer/due-tick metadata; handoff preservation;
deterministic tick/manual-clock integration; dirty/snapshot notification;
inspection/event hooks required by later T7. T4a MUST leave
`internal/sim/entity.go`, `internal/sim/engine.go`, `internal/sim/ingress.go`
and `internal/sim/saver.go` (plus `internal/persist`, `internal/store`,
migrations, queries, generated sqlc) byte-identical. No death/corpse/
respawn (M5-T5); no rest/eat opcodes, no Second Wind execution (M5-T6);
no 103/104 runtime (M5-T7).

Normative source: `kod/object/active/holder/nomoveon/battler/player.kod`
(`NewVigor`, `SetVigorRestThreshold`, `AddExertion`, `RestAddExertion`,
`UpdateStomach`, `HasVigor`, `HealthTimer`, `ManaTimer`,
`CalculateHealthTime`, `CalculateManaTime`, `ReqEatSomething`,
`EatSomething`, `LoseHealth`, `GainHealth`, `GainHealthNormal`,
`NewHealth`, `GainBaseMaxHealth`, `GainMaxHealth`, `GetInitialMaxMana`,
`NewMaxMana`, `ComputeMaxMana`, `LoseMana`, `GainMana`, `NewMana`,
`StartResting`, `StopResting`, `GetRestTime`, `RestTimer`,
`GetStamina`/`GetMysticism`, creation reset),
`kod/object/passive/mananode.kod` (`GetManaAdjust`),
`kod/object/passive/mananode/feynode.kod` (double override),
`kod/object/passive/mananode/avarnode.kod` (no override — standard),
`kod/object/active/portal/corpnode.kod` (standard formula),
`kod/object/passive/spell/jala/restorat.kod` (`AdjustHealthTime`),
`kod/object/passive/spell/jala/rejuven.kod` (`AdjustManaTime`),
`kod/object/passive/spell/jala/invigor.kod` (`AdjustVigorTime`),
`kod/object/passive/spell/focus.kod` (`AdjustManaTime`),
`blakserv/ccode.c` (`C_GetTime`) + `blakserv/btime.h` (`time_t GetTime()`).
Research reference: `docs/meridian59.md` §3–§4 as corrected by the v0.3.29
audit. No GPL KOD/C text is copied: mechanics only are reimplemented. All
integer division truncates toward zero (C semantics); intermediates use
64-bit widths and MUST be overflow-safe; no floats anywhere.

##### 9.4.1 Canonical state and units (frozen)

Conceptually (exact Go types are an implementation choice, but the
constraints are normative):

```text
HP            signed int     current health, >= 0, NO upper invariant
BaseMaxHP     signed int     unbuffed base, 20..150
MaxHP         signed int     buffed max, >= 20, NO upper invariant
Mana          signed int     current mana, >= 0, NO upper invariant
MaxMana       signed int     mana max, >= 1 (T4a validation; source has no
                              explicit bound — see §9.4.3)
Vigor         signed int     visible whole points, 1..200
RestThreshold signed int     10..100
Exertion      signed int64   1/10000-vigor residual, -20000..20000
Stomach       signed int     0..100 at rest (1..100 after any update)
```

- `10000` exertion = 1 vigor. Vigor is whole points only, never
  float/fixed-point. Copying the value MUST produce an independent
  snapshot: no pointers/maps/slices required.
- FORBIDDEN in the vitals value: CharacterID, PG revision, EntityID,
  NetEntityID, session ID, timer handles, `time.Time`, wall-clock
  timestamps, persisted timer deadlines, `last_stomach_update`.
- Effective Stamina/Mysticism arrive as already-resolved immutable inputs
  valid in `1..70` (source `bound(base+mod,1,70)`, `MAXIMUM_STAT=70`);
  outside is a domain error. T4a performs NO attribute lookup and owns NO
  attribute buffs.

##### 9.4.2 Durable JSON compatibility (frozen)

Creation (`internal/character.NewVitals`) persists exactly:

```text
hp, base_max, max, mana, max_mana, vigor, threshold, stomach
```

T4a MUST preserve those exact semantic field names. The authoritative
residual `piExertion` freezes the one canonical extension field:

```text
exertion
```

with `missing exertion -> semantic zero`, so every character already
created decodes without migration (`characters.vitals` is already JSON;
NO Store/schema/query changes in T4a). T4a MUST NOT change the creation
package to force an explicit zero field; omission stays
backward-compatible. JSON tags live on the sim-domain value or a narrow
`internal/sim` codec. No new persisted fields.

##### 9.4.3 Validation domain and REJECTED false invariants (frozen)

Source behavior is intentionally asymmetric. The following are NOT global
invariants and T4a MUST NOT assert them: `HP <= MaxHP`; `HP <= 2*MaxHP`
at all times; `MaxHP >= BaseMaxHP` at all times; `Mana <= MaxMana`.
Vamp/over-max health may exceed MaxHP; changing MaxHP never auto-clamps
HP; uncapped mana gains may exceed MaxMana; MaxHP modifiers move
independently of BaseMaxHP.

`Validate` (or equivalent) rejects impossible/corrupt values:

```text
HP >= 0                        (no upper bound)
BaseMaxHP 20..150
MaxHP >= 20                    (no upper bound; HP untouched by checks)
Mana >= 0                      (no upper bound)
MaxMana >= 1                   (T4a corrupt-reject: source states no bound,
                               but GetInitialMaxMana yields >= 15 and no
                               source path legitimately reaches <= 0;
                               no upper bound imposed)
Vigor 1..200
RestThreshold 10..100
Exertion -20000..20000         (canonical post-mutation residual range)
Stomach 0..100                 (0 only pre-first-update; §9.4.14)
```

##### 9.4.4 Base max HP (frozen)

Source `GainBaseMaxHealth` exactly (`effectiveStamina` already resolved):

```text
newBase = bound(oldBase + amount, 20, 100 + effectiveStamina)
newBase = bound(newBase, <no lower bound>, 150)
```

Returns the new state plus the ACTUAL delta (`newBase - oldBase`); the
delta may be 0 at a floor/ceiling. No advancement decision lives here
(M6 decides when to request +1). The source follow-on
(`GainMaxHealth(amount=actualDelta)`) is runtime composition, NOT part of
this primitive: callers apply `AdjustMaxHP(actualDelta)` separately, and
T4a tests prove that composition. Goldens: `+1` ordinary; negative change;
`20` floor; `100+Stamina` ceiling (Stamina edge values, e.g. 1 → 101);
`150` hard ceiling (e.g. high Stamina); delta-0 cases.

##### 9.4.5 Max HP modifier (frozen)

Source `GainMaxHealth` exactly: `MaxHP = bound(MaxHP + amount, 20, $)`
(lower bound 20 only, no upper). Changing MaxHP does NOT clamp, shift, or
otherwise touch current HP — this preserves existing over-max health (the
commented-out alternatives in source were deliberately rejected upstream).
Returns the actual delta. No enchantment/content lookup. Goldens: increase;
decrease to floor 20 (delta clips); decrease that leaves HP above the new
MaxHP (e.g. HP 25, Max 30 → −15 → Max 20, HP still 25).

##### 9.4.6 Lose health (frozen)

Source `LoseHealth` exactly, minus the trance break (T7 owns "damage
breaks trance"; T4a owns NO live trance state). Requested loss MUST be
non-negative (`ErrInvalidHealthAmount` otherwise):

```text
after = max(before - amount, 0)
applied = before - after
ZeroHP = (after == 0)
```

Returns before/after/applied/ZeroHP (exact API flexible). No death
transition, no corpse, no inventory, no ledger (M5-T5). Decay-vs-damage
classification is a value only where needed (§9.4.7): the timer decay path
MUST be distinguishable from combat damage because it must never break
trance later.

##### 9.4.7 Normal healing (frozen)

Source `GainHealthNormal` exactly. Negative amount is a domain error
(`ErrInvalidHealthAmount`; source merely returns, but T4a validates
explicitly):

```text
if HP > MaxHP: gain = 0, HP unchanged
else: HP += amount, capped at MaxHP
```

Returns the actual gained amount. Goldens: `10/20 +5 → 15 (5)`;
`18/20 +5 → 20 (2)`; `20/20 +5 → 20 (0)`; `25/20 +5 → unchanged (0)`.

##### 9.4.8 Over-max / vamp healing (frozen)

Source `GainHealth` exactly, NEVER merged with §9.4.7. Ceiling `2*MaxHP`
(overflow-safe doubling):

```text
if 2*MaxHP < HP + amount: HP = 2*MaxHP
else: HP += amount
```

Negative amount is `ErrInvalidHealthAmount`. The already-above-`2*Max`
corner (possible after a MaxHP reduction) resolves per source even though
unintuitive: the condition is true, so HP is SET DOWN to `2*MaxHP`; the
reported actual delta (`after - before`) is then negative. Pin it in a
test. No Vampiric Drain formula here (T3b already returns the requested
heal number; T4a only applies it). Goldens: `20/20 +10 → 30`;
`30/20 +20 → 40 (cap)`; the above-corner reduction.

##### 9.4.9 Health timer one-step value (frozen)

Pure one-event decision, NO scheduling (moved-since-entry gating is T4b;
source `HealthTimer` also gates on `PFLAG_MOVED_SINCE_ENTRY`, and
`NewHealth` deletes the timer at exact equality):

```text
HP < MaxHP  -> ordinary +1 (via §9.4.7 GainHealthNormal path)
HP == MaxHP -> no change (timer deleted in source)
HP > MaxHP  -> decay -1 (via §9.4.6 decay path, NOT combat damage)
```

Over-max decay MUST be distinguishable from damage (decay flag/value).

##### 9.4.10 Health regen interval (frozen)

Source `CalculateHealthTime` exactly, operation order and truncation
preserved. Inputs already resolved (`effectiveStamina`,
`factionRegenBonus`, optional Restorate power — see below):

```text
time = ((200 - Vigor)^2 / 6) + 1000
time = ((125 - effectiveStamina) * time) / 100
maxForRate = bound(MaxHP, 40, 100)
time = (time * 100) / maxForRate
time = time - factionRegenBonus
```

 faction bonus is phase 2: T4a accepts it as an already-resolved scalar
(default 0 in tests) and MUST NOT implement factions. Then source room/Jala
handling: iff a Restorate song is active, return
`AdjustHealthTime(time, power)` (source `restorat.kod`:
`time = bound(time,1000,60000)`,
`out = (time * (400 - (40 + power))) / 400`, return
`bound(out,670,60000)`; power is the already-resolved `iSpellPower`).
With no Restorate, return `bound(time,1000,60000)`. RESTORATE constants
`SPELL_POWER_INTERCEPT = 40`, `SPELL_POWER_SLOPE = 400` are frozen as pure
helper inputs, NOT named-spell lookups: T4a exposes e.g.
`ApplyRestorateAdjust(timeMs, spellPower)` with power validated `1..99`
(T3a domain). AUDIT CONCLUSION (frozen): there is NO over-max HP branch in
`CalculateHealthTime` — over-max decay reuses this same interval;
`BOOST_DECAY_TIME = 30000` ms is mana-only (§9.4.12 of this spec — the mana
interval section). No timer creation. Goldens (faction 0, no Jala):
`V100/S25/Max40 → 6665`; low vigor `V1 → 19000`; high vigor `V200 → 2500`;
`Max20 → 6665` (uses 40); `Max150 → 2666` (uses 100); final min
(`V200/S70/Max100 → 550 → 1000`); over-max (`HP30/Max20/... → 6665`,
same interval).

##### 9.4.11 Initial mana (frozen)

Source `GetInitialMaxMana` exactly, no lookup:

```text
InitialMaxMana = 15 + effectiveMysticism / 5     (integer truncation)
```

`effectiveMysticism` already resolved, `1..70`. Goldens: Myst `1 → 15`,
`5 → 16`, `25 → 20`, `50 → 25`.

##### 9.4.12 Node mana (frozen)

Source `mananode.kod GetManaAdjust` exactly:

```text
StandardNodeMana(mysticism) = ((5 + mysticism) / 10) + 3
```

Source `feynode.kod` override exactly (the ONLY double):

```text
DoubleNodeMana = 2 * StandardNodeMana
```

AUDIT CONCLUSION (frozen): `avarnode.kod` does NOT override
`GetManaAdjust` (karma gating only), and `corpnode.kod` repeats the
standard formula — there is NO second independent multiplier. Research
wording that said "Fey/Vale double" is corrected: the special variant is
Fey-only. T4a encodes at most a small mechanics enum
(`Standard`/`Double`); NO node IDs, room IDs, karma rules, ownership, or
meld state (M9/content owns the catalog). Mysticism is the already-resolved
effective value at meld time. Goldens: Myst 25 → standard `+6`, double
`+12`.

##### 9.4.13 Compute max mana (frozen)

Source `ComputeMaxMana` value semantics exactly, over already-resolved
inputs (NO inventory/enchantment/node-list lookups in T4a):

```text
MaxMana = InitialMaxMana(mysticism) + sum(nodeBonuses) + otherResolvedBonus
```

AUDIT CONCLUSION (frozen): source states NO bound on the result
(`NewMaxMana` adds blindly; `ComputeMaxMana` recomputes blindly) — T4a
imposes none on the pure calculation (overflow-safe 64-bit sum). A
separate `AdjustMaxMana(amount)` primitive (signed amount, no bound,
returns actual delta) covers the `NewMaxMana` add path. The node-list
bitmask is EXCLUDED from T4a (M9/content owns node identity; T4b owns
runtime attachment).

##### 9.4.14 Lose mana (frozen)

Source `LoseMana` value semantics exactly: for non-negative requested loss
(negative is `ErrInvalidManaAmount`), `Mana -= amount`, clamped at 0
(source clamps in `NewMana`; T4a clamps in the primitive so the returned
value is always valid). Returns the ACTUAL mana lost
(`amount - max(-(before-amount),0)`; source's uninitialized-nil path when
nothing clamps is NOT reproduced — T4a always returns a number). No spell
gate here: T7 first decides legality, then routes the T3a payment plan
through this primitive.

##### 9.4.15 Gain mana (frozen)

Source `GainMana(amount, bCapped)` exactly, both modes. Negative amount is
`ErrInvalidManaAmount`:

```text
capped=false:   Mana += amount              (may exceed MaxMana; no upper
                                            bound unless source proves one —
                                            audit finds none)
capped=true:    Mana += amount, clamp to MaxMana
```

Returns the actual gained amount (capped path: `amount - (Mana - MaxMana)`
overflow-safe). Goldens: loss `10 -3 → 7 (3)`; `2 -5 → 0 (2)`; capped gain
near max (`18/20 +5 → 20 (2)`); uncapped above max (`18/20 +5 → 23 (5)`).

##### 9.4.16 Mana timer one-step value (frozen)

Pure one-event behavior (source `ManaTimer`; `NewMana` deletes the timer
at exact equality), NO scheduling:

```text
Mana < MaxMana  -> +1 (uncapped §9.4.15 path)
Mana == MaxMana -> no change
Mana > MaxMana  -> -1 (NOT spending)
```

##### 9.4.17 Mana regen interval (frozen)

Source `CalculateManaTime` exactly, order preserved. Over-max first:

```text
if Mana > MaxMana: return BOOST_DECAY_TIME (30000 ms; no modifiers, no bounds)
```

else, over already-resolved inputs (`effectiveMysticism`,
`factionRegenBonus`, optional Rejuvenate/ManaFocus powers):

```text
time = BASE_REGEN_TIME + (25 - effectiveMysticism) * 1000     (BASE = 150000)
time = time * 200 / bound(Vigor, 1, $)        (lower bound ONLY — no upper)
time = time / bound(MaxMana, 1, $)            (lower bound ONLY — no upper)
time = time - factionRegenBonus               (phase 2; resolved scalar, 0 in tests)
time = bound(time, 1000, 60000)
iff Rejuvenate active: time = (time * (200 - power)) / 200    (no clamp in helper)
time = bound(time, 500, 60000)                (only when a room owner exists;
                                              T4a always applies this bound —
                                              frozen simplification: the
                                              poOwner<>$ path is the only one
                                              with content, and the bound is
                                              idempotent on the no-Jala path)
iff Mana Focus active: time = bound((time * (200 - power)) / 200, 500, 60000)
return time
```

Pure helpers with validated `1..99` powers, no spell lookup:
`ApplyRejuvenateAdjust`, `ApplyManaFocusAdjust` (with its `500..60000`
bound), matching `rejuven.kod`/`focus.kod`. Goldens (faction 0, no
enchantments): `Myst25/V100/MM20 → 15000`; low vigor `V1 → 60000`
(clamped from 1500000); high vigor `V200 → 7500`; divisor edge `MM1 →
60000`, `MM200 → 1500`; min edge (`Myst70/V200/MM200 → 525 → 1000`);
over-max → `30000` exactly. Every expected number independently
hand-computed (see §9.4.10/§9.4.17 vectors above).

##### 9.4.18 Has vigor (frozen)

Source exactly: `Vigor > required` — STRICT `>`, never `>=`
(`Vigor10 required9 → true`; `Vigor10 required10 → false`). This is the
authoritative-state counterpart for later T7/T6; T1/T3a cost-plan
arithmetic is NOT duplicated.

##### 9.4.19 General exertion (frozen)

Source `AddExertion` accumulator semantics exactly, AFTER already-resolved
external reductions/blocks. T4a consumes an already-resolved signed amount
plus a generic policy flag; faction percentage reduction, Second Wind
blocking/auto-invocation, and skill lookup are EXCLUDED (M5-T6 owns Second
Wind; factions are phase 2). `MIN_VIGOR_CHANGE = 20000` frozen:

```text
Exertion += amount
if abs(Exertion) > 20000 OR SetToThreshold:
    if SetToThreshold AND Vigor < RestThreshold:
        Vigor = RestThreshold; Exertion = 0
    else:
        vigorLost = Exertion / 10000        (signed, trunc toward zero)
        Vigor -= vigorLost
        Exertion -= vigorLost * 10000       (sub-10000 residual PRESERVED)
    Vigor = bound(Vigor, 1, 200)
```

Critical: `abs(exertion) == 20000` does NOT trigger conversion (strict
`>`). If a `RecoveryAllowed=false`-style generic block is needed it stays
a value-only boolean; no skill lookup. Test `±19999/±20000/±20001`,
residual preservation both signs, large multi-point debits, recovery,
`1`/`200` clamps, and both `SetToThreshold` cases (below threshold snaps
to threshold with residual cleared; already `>=` threshold takes the
ordinary conversion path — e.g. vigor 100, exertion 5000,
SetToThreshold → `vigorLost = 0`, unchanged). Go/C signed truncation
toward zero is explicit in tests.

##### 9.4.20 Rest threshold (frozen)

Source default `80`; source setter `Bound(value,10,100)` with a Second
Wind force-to-10 path (T6 owns the skill; NOT implemented here). T4a
validates explicitly: raw input outside `10..100` is
`ErrInvalidRestThreshold` (no silent clamp — source fidelity does not
require clamping at this value layer; T6 may clamp-then-set at its own
layer if source parity demands it). Goldens pin `10`, `80`, `100`.

##### 9.4.21 Rest-specific exertion (frozen)

Source `RestAddExertion` exactly — a SEPARATE path from §9.4.19 with three
frozen distinctions: (a) no-op while `Vigor > RestThreshold`; (b) a
RESOLVED room multiplier on negative (recovery) amounts — sanctuary `2x`,
triple-heal `3x`, with source assignment order (sanctuary first, then
triple-heal overwrites) so BOTH flags set means `3x`; T4a receives the
multiplier as an already-resolved value (`1`/`2`/`3`; room lookup is OUT);
(c) conversion CLEARS the residual (`Exertion = 0`) instead of preserving
it, and overshoot clamps UP to the threshold:

```text
if Vigor > RestThreshold: no-op (state untouched)
Exertion += amount * resolvedMultiplier   (multiplier applies to the amount;
                                          positive amounts are unmultiplied
                                          per source — flags require amount<0)
if abs(Exertion) > MIN_VIGOR_CHANGE:       (strict >, same constant)
    Vigor -= Exertion / 10000              (signed, trunc toward zero)
    if Vigor > RestThreshold: Vigor = RestThreshold
    Exertion = 0
    Vigor = bound(Vigor, 1, 200)           (via NewVigor)
```

Goldens: above-threshold no-op; ordinary `1x`; sanctuary `2x`; triple `3x`;
strict `20000` boundary (two `-10000` ticks convert nothing; the third
converts); overshoot clamps to threshold; conversion clears residual.

##### 9.4.22 Rest interval (frozen)

Source `GetRestTime` base exactly, from resolved inputs:

```text
timeMs = 1000 + 30 * (51 - effectiveStamina)
```

Source Jala Invigorate handling becomes a pure resolved seam:
`ApplyInvigorateAdjust(timeMs, spellPower) = (time * (200 - power)) / 200`
(`invigor.kod`; no clamp in helper; power validated `1..99`). AUDIT
CONCLUSION (frozen): source states NO final bound on the rest interval —
T4a adds none. No timer, no resting boolean, no Start/Stop runtime state
(T4b owns scheduling; T6 owns opcode 115). Goldens over effective Stamina:
`1 → 2500`, `25 → 1780`, `50 → 1030`, `70 → 430`.

##### 9.4.23 Lazy stomach decay + food preflight (frozen)

Source `UpdateStomach` as a pure function over `(currentStomach,
elapsedWholeSeconds)` — NO clock, NO stored timestamp in T4a (T4b/T6
supply elapsed time deterministically). `FOOD_USE_RATE = 12` frozen.
`GetTime()` is seconds-based server time (`time_t`; the KOD-visible
constant offset cancels in differences), hence whole-second inputs:

```text
decayed = stomach - (elapsedSeconds * 12) / 100    (multiply BEFORE divide)
result = bound(decayed, 1, 100)
```

Negative elapsed is `ErrInvalidElapsedTime`; multiplication is
overflow-safe (64-bit). `stomach=0, elapsed=0` on update yields `1` —
pinned as a regression test (initial-zero vs post-update distinction).
Goldens: `(0,0) → 1`; `(100,0) → 100`; `(100,8) → 100`; `(100,9) → 99`;
`(100,100) → 88`; `(100,833) → 1`; `(1,long) → 1`. Monotonicity
properties: decay never increases; greater elapsed never increases result;
result always `1..100`.

T6 owns eat intent; T4a exposes ONLY the pure capacity check over the
post-update stomach (source `ReqEatSomething` value rule):

```text
allow iff stomach + filling <= 100     (100 passes, 101 fails)
```

No inventory/item/message logic; nutrition→exertion composition is T6.

##### 9.4.24 Creation compatibility (frozen)

`internal/character.NewVitals` emits `HP/BaseMax/Max 20`,
`Mana/MaxMana 15+Myst/5`, `Vigor 100`, `Threshold 80`, `Stomach 0`, no
exertion field. T4a MUST prove (fixture or external-package test, NO
import cycle) that this shape decodes into a valid canonical vitals with
`Exertion = 0`, and that a new encode/decode round-trip preserves a
non-zero residual. The creation package itself is UNTOUCHED.

##### 9.4.25 Damage/heal composition boundary (frozen)

T1/T2/T3b produce values; T4a applies final requested numbers. Future T7
order: attack/spell raw → T2 mitigation/resistance → T1 caps where
applicable → T4 health loss → T5 death iff HP reached zero. Illusionary
Wounds: T3b computes the absolute non-lethal loss → T4 applies it
(non-lethality preserved and proven in a composition test). Vampiric
Drain: T4 applies target loss → actual applied returned → T3b
`VampiricDrainHeal(applied, ...)` → T4 applies caster over-max heal (real
T3b helper in tests). Spell payment: T3a `ResolveSpellPayment` → T4a
`LoseMana` + exertion application, as a TEST composition only — no cast
runtime is implemented.

##### 9.4.26 Stable errors (frozen)

Narrow `errors.Is` sentinels (exact Go names flexible; reuse existing sim
sentinels where semantically exact — `ErrInvalidExertion` is reused for
exertion-amount domain errors): `ErrInvalidVitals`, `ErrInvalidHealthAmount`,
`ErrInvalidManaAmount`, `ErrInvalidExertion` (reuse), `ErrInvalidRestThreshold`,
`ErrInvalidElapsedTime`, `ErrInvalidNodeKind` (only if the enum needs it).
No string parsing.

##### 9.4.27 Test minimums (frozen)

Pure value tests only: no sleep, no goroutine, no timer, no fake clock
(the old M5-T4 "timer tests" wording moves to T4b). Required goldens:
§9.4.3 creation/validation vectors (Myst `1 → 15`, `5 → 16`, `25 → 20`,
`50 → 25`; `HP/BaseMax/Max 20`, `Vigor 100`, `Threshold 80`, `Exertion 0`,
`Stomach 0`; old-JSON-missing-exertion and round-trip); §9.4.4–§9.4.5
base/max vectors; §9.4.6–§9.4.8 loss/heal vectors incl. the
already-above-`2*Max` corner; §9.4.11–§9.4.16 mana vectors; §9.4.18–§9.4.19
`HasVigor` strictness and `±19999/±20000/±20001` boundaries with residual
proofs; §9.4.20–§9.4.22 threshold/rest vectors incl. `1x/2x/3x` and
Stamina `1/25/50/70`; §9.4.10/§9.4.17 regen-time vectors (every number
hand-computed above); §9.4.23 stomach vectors + capacity `100/101`.
Property invariants: loss never yields `HP < 0`; normal heal from
`<= Max` never exceeds Max and never lowers over-max HP; base stays
`20..min(100+Stamina,150)`; vigor mutations end `1..200`; threshold
`10..100`; residual in range; mana never negative; stomach update
`1..100` and monotone; intervals positive and bounded; determinism
(same input → same result). NO false-invariant assertions (`HP<=MaxHP`
etc.). Fuzz SEEDS (no long campaign) for the cheap primitives with
no-panic/no-overflow/stable-error/bounds properties.

### 9.4b M5-T4b runtime vitals integration + scheduling (normative v0.3.30, T4b2 composition freeze v0.3.31)

This section freezes the T4b runtime: attaching the §9.4 vitals value to
live sim entities, owner-local mutation composition over the T4a
primitives, and the deterministic health/mana/rest/stomach runtime. It
splits the old single broad T4b row into TWO tasks (v1.14):

```text
M5-T4b1 — live player-vitals entity integration (§9.4b.2–§9.4b.9,
          §9.4b.18–§9.4b.20; §9.4b.8/§9.4b.9 are the T4b1 proof base
          that T4b2 extends)
M5-T4b2 — deterministic vitals scheduling/runtime (§9.4b.1, §9.4b.10–
          §9.4b.17, §9.4b.19, §9.4b.21)
```

Normative source audited for this freeze (mechanics only, no GPL text
copied): `player.kod` (`HealthTimer`, `NewHealth`, `CalculateHealthTime`,
`ManaTimer`, `NewMana`, `CalculateManaTime`, `StartResting`, `StopResting`,
`IsResting`, `RestTimer`, `GetRestTime`, `RestAddExertion`, `UpdateStomach`,
`NewOwner`, logon flag reset), `player/user.kod` (`UserMove`, `UserTurn`,
`NotifyMonstersOfPresence`, `VIGOR_RUN_THRESHOLD`), `blakserv/timer.c`
(`CreateTimer`, `AddTimerNode`, `TimerActivate`),
`blakserv/ccode.c` (`C_GetTime`).

#### 9.4b.1 Runtime architecture (frozen)

T4b stays inside the existing single-writer simulation architecture
(§5.2/§5.2.10): one Run goroutine owns ALL mutation; health/mana/rest
progress is sim-owned deterministic runtime metadata processed by
`Engine.Step`. FORBIDDEN in T4b: goroutine per player, ticker per player,
`time.Timer` per player, wall-clock gameplay deadlines, background regen
worker, lock per entity. The existing engine policy is authoritative: one
delivered engine tick executes exactly one `Step`; no wall-clock catch-up
burst (§5.2.1). Gameplay timer progress follows simulation ticks, never
elapsed production wall time. `Run`/`Step` remain the ONLY step cores; no
second timer-driven simulation path may exist.

#### 9.4b.2 Player-entity classification [T4b1]

- The internal entity gains player-owned state ONLY: a player
  classification flag plus (for players) one authoritative `PlayerVitals`
  VALUE (§9.4.1). A generic entity created through the existing M4 path
  (registry `AddEntity`/`EnqueueAddEntity`) remains byte-for-byte generic:
  no vitals, no classification, unchanged behavior. No timer, rest, or
  acted-since-entry state exists yet in T4b1 (T4b2 adds the §9.4b.10
  deadline slots, §9.4b.15 stomach anchor, and §9.4b.16 acted flag as
  further player-owned fields on the SAME entity object).
- `EntityID` remains the opaque §5.2.5 domain: T4b1 MUST NOT reinterpret it
  as a CharacterID, and MUST NOT add CharacterID, PG revision, session ID,
  NetEntityID, or persistence ownership to `PlayerVitals` or the entity.
- `EntitySnapshot` gains an `IsPlayer` classification boolean (additive;
  default false preserves every existing construction site). Immutable
  vitals inspection is a separate value-returning API (§9.4b.4).

#### 9.4b.3 Player attach/add/load path [T4b1]

- T4b1 provides an explicit owner-local player-entity creation path,
  conceptually `AddPlayerEntity(pos, vitals) (EntitySnapshot, error)`:
  validates the vitals (`Validate`), computes the cell, allocates a fresh
  EntityID exactly like the generic add (same all-or-nothing semantics,
  same invalid-position/ID-exhaustion errors), and installs a VALUE COPY of
  the vitals plus the player classification. The caller's copy is never
  aliased: later caller mutation cannot affect live state, and live
  mutation cannot leak through returned values. T4b1 creates NO timers,
  NO rest state, NO acted-since-entry state.
- T4b1 also provides owner-local attachment to an existing generic entity,
  conceptually `AttachPlayerVitals(id, vitals) error`: same validation and
  value-copy rules; unknown IDs return the existing `ErrEntityNotFound`;
  attaching to an entity that is already a player returns a stable
  `ErrEntityAlreadyPlayer` with zero mutation (re-load/re-attach is NOT a
  T4b1 concept; respawn composes remove+add later). Attaching during
  MIGRATING ownership fails with zero mutation (the migration record owns
  the quiesced entity; §5.4.2 forbids source-side gameplay mutation).
- Ingress boundary: T4b1 adds NO new ingress command kind. The mailbox
  keeps exactly add/remove/move (§5.2.10). A typed concurrent
  player-add/attach command is deferred to the later gateway world-entry
  composition task that actually holds durable vitals (M5-T6/T7 era);
  when added it MUST be a typed command carrying a `PlayerVitals` value,
  never a `func(*Engine)` escape hatch.

#### 9.4b.3a T4b2-complete atomic player initialization [T4b2, v0.3.31]

At the T4b2-complete boundary a newly attached live player MUST NOT
exist in an accidentally-unscheduled state: the §9.4b.9 initial state
is installed ATOMICALLY with attach. The production-facing semantics
are equivalent to the add/attach paths taking the §9.4b.14a runtime
inputs alongside the vitals:

```text
AddPlayerEntity(pos, vitals, runtimeInputs)
AttachPlayerVitals(id, vitals, runtimeInputs)
```

(or one equally atomic replacement API — the requirement is that
production world-entry composition can never yield a player between
steps with vitals attached but runtime metadata uninitialized).

Rules:

- BOTH the vitals AND the runtime inputs validate BEFORE a new
  EntityID is consumed (same all-or-nothing contract as §9.4b.3; an
  invalid runtime-input value allocates no ID and mutates nothing).
- NO default Stamina/Mysticism is invented (e.g. no implicit 25): the
  caller supplies resolved values (§9.4b.14a domain 1..70).
- Initial runtime state at the current simulation tick:
  `vitals` = supplied validated value; `runtimeInputs` = supplied
  validated value; `actedSinceEntry = false`; rest deadline absent;
  `stomachAnchorTick = current sim tick`; health deadline armed iff
  `HP != MaxHP && HP > 0` (NewHealth create semantics applied
  immediately); mana deadline armed iff `Mana != MaxMana` (NewMana
  create semantics applied immediately). Deadlines arm from the
  current tick using the supplied runtime inputs.
- No runtime metadata is persisted (§9.4b.9). Remove/re-add/re-attach
  re-anchors at the then-current tick; there is no offline digestion
  or offline regen.

#### 9.4b.4 Immutable inspection [T4b1]

- Conceptually `PlayerVitalsOf(id) (PlayerVitals, bool, error)`: unknown
  ID -> (`ErrEntityNotFound`); known generic entity -> (zero value, false,
  nil); known player -> (value COPY, true, nil). The bool distinguishes
  "not a player" from a VALID player whose vitals legitimately contain
  zero-valued fields (e.g. creation `Stomach 0`, `Exertion 0`): zero
  fields MUST NOT be treated as absent vitals. No mutable pointer into
  the registry escapes.

#### 9.4b.5 Owner-local mutation surface [T4b1]

T4b1 exposes the minimum coherent owner-local mutation families later
T5/T6/T7/T4b2 compose over; exact Go grouping may differ but the families
are frozen. EVERY mutation: (a) executes only on the sim owner goroutine
(owner-local, same contract as `SubmitMove`); (b) resolves the entity,
requiring a player — a generic entity returns stable `ErrEntityNotPlayer`,
an unknown ID `ErrEntityNotFound`, zero mutation in both cases; (c) calls
the EXISTING T4a production helper — formulas are never reimplemented or
shadowed; (d) writes the resulting value back ONLY on success — a failed
validation/domain error leaves the entity unchanged; (e) returns the real
T4a result values (applied/delta/result structs) plus the post-mutation
immutable vitals copy; (f) emits at most one §9.4b.6 event.

```text
HP:            PlayerLoseHealth(id, amount, decay)  -> LoseHealth result
               PlayerGainHealthNormal(id, amount)   -> actual gained
               PlayerGainHealthOvercap(id, amount)  -> actual delta
               PlayerAdjustBaseMaxHP(id, amount, effectiveStamina) -> delta
               PlayerAdjustMaxHP(id, amount)        -> actual delta
Mana:          PlayerLoseMana(id, amount)           -> actual lost
               PlayerGainMana(id, amount, capped)   -> actual gained
               PlayerAdjustMaxMana(id, amount)      -> actual delta
Exertion:      PlayerApplyExertion(id, amount, setToThreshold)
               PlayerApplyRestExertion(id, amount, roomMultiplier)
Threshold:     PlayerSetRestThreshold(id, threshold)
```

T4a error sentinels propagate predictably (wrapped `%w`, matched with
`errors.Is`). T4b1 owns NO death transition, NO timer scheduling, NO rest
runtime, NO spell/weapon resolver, NO gateway.

#### 9.4b.6 Dirty/event seam [T4b1]

- One narrow observer seam, conceptually
  `PlayerVitalsObserver{ OnPlayerVitalsChange(PlayerVitalsEvent) }`,
  an OPTIONAL `EngineDeps` member (nil = no-op, mirroring
  Movement/Anomaly). The event carries ONLY immutable values:
  `EntityID`, `Before`, `After` (two `PlayerVitals` copies).
- Fired iff the mutation produced a REAL state change (`Before !=
  After` — the struct is a comparable plain value). A T4a no-op result
  (e.g. `GainHealthNormal` gain 0, over-cap heal delta 0,
  `AdjustMaxHP` delta 0) MUST NOT fire. A failed mutation MUST NOT fire.
- The observer owns NO persistence and MUST be non-blocking/bounded on
  the sim owner (same contract class as `MovementSink`). Durable
  CharacterID/revision mapping happens OUTSIDE the vitals value in later
  composition (T7/saver); T4b1 imports NO `store`/`persist`/pgx/sqlc and
  adds NO Prometheus metrics.

#### 9.4b.7 Player run gate [T4b1]

- Source `VIGOR_RUN_THRESHOLD = 10`: running is denied iff
  `GetVigor() < 10`, i.e. `CanRun := Vigor >= 10`. This is NOT
  `HasVigor(10)` (§9.4.18 is strict `>` and would wrongly deny vigor
  exactly 10). The constant is frozen once in the sim package (e.g.
  `VigorRunThreshold = 10`) and reused; no second copy.
- Movement selection consults, per entity: player entity -> its
  authoritative current Vigor via the frozen rule; generic entity -> the
  injected M4 `RunGate` UNCHANGED. Run denial still only falls back to
  walk (§5.3.3); no rejection, no vigor mutation in the gate.

#### 9.4b.8 Handoff preservation [T4b1 proof base, T4b2 extension]

- M4 handoff transfers the SAME entity object (§5.4.5), so all
  player-owned state rides along by construction. T4b1 proves for a
  player crossing a cell boundary: identical `PlayerVitals` (deep value
  equality), retained player classification, no copy/reset/alias of
  vitals, single ownership generation bump. T4b2 additionally proves the
  §9.4b.10/§9.4b.16 runtime metadata survives with no timer duplication
  and no same-tick double firing (a migrated-in entity is outside the
  tick-start worklist, §5.4.3, and due processing is per-tick-per-slot).

#### 9.4b.9 Attach/logon initial state [T4b1 for fields, T4b2 for timers]

At attach/logon of a loaded player the runtime state initializes to:

```text
PlayerVitals       loaded value, Validate()d (attach rejects invalid)
resting            false           [T4b2]
actedSinceEntry    false           [T4b2] (source: logon flag reset)
health deadline    per NewHealth from loaded HP/MaxHP   [T4b2]
mana deadline      per NewMana from loaded Mana/MaxMana [T4b2]
stomach anchor     current simulation time             [T4b2]
```

Rest/timer/acted/stomach-anchor metadata is NEVER persisted merely to
simplify runtime code; only the §9.4.2 durable JSON fields exist.

#### 9.4b.10 Runtime timer metadata model [T4b2]

- Health/mana/rest progress is represented as sim-owned per-player
  deadline slots on the entity, conceptually three optional due-tick
  fields (healthDue, manaDue, restDue) in the `uint32` tick domain. No
  goroutine, no heap, no global timer list, no wall-clock timestamp.
- v0.3.31: slot ABSENCE MUST NOT be encoded as `due == 0` — a due tick
  of `0` is a valid future deadline after uint32 wrap (§5.2.2 has no
  "tick 0 is invalid" rule). Each slot carries an explicit
  armed/present bit (or an equivalent small optional-deadline value).
  `restArmed` IS the resting state; no redundant independent resting
  boolean may exist that can disagree with the deadline's presence.
  Runtime metadata fields are plain values (no pointers/maps/slices,
  no `time.Time`, no timer handle, no durable ID/revision/session ID)
  riding on the SAME entity object through cell handoff.
- ONE canonical ms->tick conversion exists, the §9.3a.13 `CastTicks`
  semantics: `delayTicks = ceil(intervalMs * tickHz / 1000)` with
  integer-only arithmetic, `tickHz` domain `1..120`, overflow and
  `> MaxInt32` rejected, never firing earlier than the source interval.
  T4b2 reuses this ONE conversion (calling the existing helper or
  promoting it to a shared name) and MUST NOT introduce a second
  subtly-different ms->tick conversion anywhere.
- When a slot is newly created or re-armed from an absent/cancelled
  state: `due = currentSimTick + delayTicks` (`uint32` addition; wrap is
  normal §5.2.2 behavior). The new deadline is based on the tick at
  which creation/re-arm occurs — NOT the previous deadline and NOT wall
  clock. Due comparison uses the existing canonical `serial32`
  arithmetic (`After(due, currentTick)`), unambiguous because
  `CastTicks` bounds every delay to `< 2^31` ticks; no second comparator
  may be invented.
- At most ONE event per slot per Step: processing clears the slot FIRST
  (the source timer.c removes the timer node before dispatching, and the
  KOD handlers null their handles on entry), applies at most one §9.4b
  step, then applies create/cancel/keep semantics. NO catch-up loop may
  execute multiple missed regen events in one Step; if Steps were not
  delivered, the deadline simply compares as due on the next executed
  Step (single event).

#### 9.4b.11 Health timer lifecycle [T4b2]

`NewHealth` semantics frozen exactly (source):

```text
no deadline AND HP != MaxHP AND HP > 0 -> create (CalculateHealthTime inputs)
existing deadline AND HP == MaxHP      -> cancel
existing deadline AND HP != MaxHP      -> KEEP the existing deadline
```

Changing Vigor, effective stats, MaxHP/BaseMaxHP, faction/Jala/Focus
inputs, etc. MUST NOT silently restart a running deadline: changed
inputs affect the NEXT create. At a health deadline (after clearing the
slot):

```text
if actedSinceEntry:
    HP < MaxHP  -> +1 health via the source-faithful heal path
                   (§9.4.7 normal heal; +1 below max is identical to the
                   source GainHealth(1) call site)
    HP > MaxHP  -> decay -1 via §9.4.6, Decay = true (never breaks
                   trance later; distinct from combat damage)
    HP == MaxHP -> no mutation
else:
    no health mutation
```

Then apply NewHealth create/cancel/keep. Source-faithful consequence: an
idle (not-acted) player's health deadline KEEPS re-arming without healing
while HP != MaxHP and HP > 0. Health at zero MUST NOT spontaneously
schedule healing (`HP > 0` create guard); the zero-HP/death boundary is
M5-T5 — T4b2 only guarantees no self-scheduling from zero.

#### 9.4b.12 Mana timer lifecycle [T4b2]

`NewMana` semantics frozen exactly (source; note NO acted-since-entry
gate — mana regen is not action-gated in source):

```text
no deadline AND Mana != MaxMana -> create (CalculateManaTime inputs)
existing deadline AND Mana == MaxMana -> cancel
existing deadline AND Mana != MaxMana -> KEEP existing deadline
```

At a mana deadline (after clearing the slot): `Mana < MaxMana -> +1`
(uncapped gain), `Mana > MaxMana -> -1 decay`, `Mana == MaxMana -> no
mutation` (§9.4.16 one-step). Then apply NewMana create/cancel/keep. The
over-max branch of `CalculateManaTime` (BOOST_DECAY_TIME) naturally
governs the decay re-arm.

#### 9.4b.13 Rest lifecycle [T4b2]

Frozen exactly (source):

```text
Start:  already resting -> no-op (plus source trance break owned by T6/T7)
        not resting    -> create first rest deadline (GetRestTime inputs)
Stop:   cancel deadline if present; resting becomes false
Firing: clear deadline
        if Vigor < RestThreshold: apply ONE RestAddExertion recovery
                                  event (resolved room multiplier)
        ALWAYS create the next deadline from then-current resolved inputs
```

Reaching the threshold does NOT stop resting; the deadline continues and
produces no recovery while `Vigor >= RestThreshold` until explicitly
stopped. `IsResting` == rest deadline present. Opcode 115 start/stop
semantics, messages/animation, trance breaking, Second Wind
execution/recovery blocking remain M5-T6; T4b2 only exposes the
authoritative owner-local lifecycle hooks.

#### 9.4b.14 Resolved runtime regen inputs [T4b2]

Health/mana/rest interval calculations consume ONLY already-resolved
numeric runtime values (§9.4): effective Stamina, effective Mysticism,
faction regen scalar (phase 2, default 0), Restorate power / absent,
Rejuvenate power / absent, Mana Focus power / absent, Invigorate power /
absent, rest recovery multiplier 1/2/3. T4b2 implements NO live faction,
item, Jala song, enchantment, node, or spell-catalog lookup. The resolved
values are supplied as explicit owner-local inputs at each create/re-arm
(computed by the caller of the timer hook — initially T4b2's own
scheduling code with static/config-level defaults, later enriched by
T6/T7/world tasks); no caching layer may serve stale values across a
create. Room policy remains resolved OUTSIDE the sim vitals layer:
sanctuary -> 2x, triple-heal -> 3x, both -> 3x (not 6x) — the caller
resolves the multiplier; T4b2 invents NO `ROOM_*` flag IDs or
`world.VolumeFlags` bit assignments (content/world mapping belongs to its
own later task).

#### 9.4b.14a Runtime-input ownership value [T4b2, v0.3.31]

v0.3.30 says interval calculations consume current already-resolved
values; v0.3.31 freezes WHERE the authoritative current snapshot lives:
one small plain-value runtime input type in sim, conceptually:

```go
type PlayerVitalsRuntimeInputs struct {
    EffectiveStamina   int
    EffectiveMysticism int

    RestoratePower  int // 0 absent, else 1..99
    RejuvenatePower int // 0 absent, else 1..99
    ManaFocusPower  int // 0 absent, else 1..99
    InvigoratePower int // 0 absent, else 1..99

    RestRecoveryMultiplier int // exactly 1, 2, or 3
}
```

Rules:

- Effective Stamina/Mysticism domain `1..70` (source
  `bound(base+mod,1,70)`); power `0` means absent and nonzero means
  `1..99`; the rest recovery multiplier is exactly `1..3`. Validation
  rejects anything else with the existing stable error sentinels
  (§9.4.26 reuse; no string matching).
- Faction regen remains phase 2 and contributes `0` in T4b2; T4b2
  invents NO faction state or API. No named-spell lookup, no room flag
  lookup, no `world.VolumeFlags` bit assignment, no pointers/maps/
  slices, no durable IDs/revisions/session IDs. Runtime inputs are
  ephemeral sim state and are NOT persisted (§9.4b.9).
- The stored value is the authoritative CURRENT resolved snapshot used
  by T4b2: every health/mana/rest create/re-arm and every rest
  recovery event reads the entity's current value; NO stale secondary
  cache may exist. Later tasks update it when stat modifiers, Jala
  songs, or room policy change, through one owner-local update API,
  conceptually `PlayerSetVitalsRuntimeInputs(id, inputs)`, which
  validates BEFORE storage (hostile/invalid values are rejected before
  any state change; the combination of Validate-valid vitals,
  Validate-valid runtime inputs, and TickHz 1..120 makes every
  interval calculation + CastTicks total, so `Step` can never receive
  an error it cannot return).
- SOURCE TIMING RULE: changing runtime inputs MUST NOT reset or
  restart an already-running health, mana, or rest deadline. New
  values affect ONLY the NEXT health create/re-arm, the NEXT mana
  create/re-arm, the NEXT rest create/re-arm, and the CURRENT rest
  recovery event's room multiplier — the multiplier is read at FIRE
  time because source `RestAddExertion` checks then-current room
  state.

#### 9.4b.15 Stomach sim-time anchor [T4b2]

- T4a owns only `DecayStomach(current, elapsedWholeSeconds)`. T4b2 adds
  ONE ephemeral deterministic per-player anchor: the sim tick of the last
  stomach update (conceptually `uint32 stomachAnchorTick`), initialized
  at attach/logon to the current simulation tick. No wall-clock
  timestamp in `PlayerVitals`, no persisted timer deadline, no DB
  migration, no background stomach timer.
- Lazy update (owner-local, explicit): derive elapsed whole seconds from
  the fixed-step tick domain — `elapsedTicks = currentTick - anchorTick`
  (`uint32` modular subtraction; unambiguous while `< 2^31`, guarded),
  `wholeSeconds = elapsedTicks / tickHz` (floor, exact for fixed steps) —
  then call T4a `DecayStomach`, write the result, and advance the anchor
  by EXACTLY the consumed whole seconds of ticks
  (`anchorTick += wholeSeconds * tickHz`), so repeated updates within
  one simulated second accumulate fractional-tick progress instead of
  discarding it. Wrap behavior is deterministic `uint32` arithmetic in
  the §5.2.2 modulo domain.
- MVP offline behavior (explicit, matches source `Load()`): the anchor
  is NOT durably persisted; unload/restart/offline periods simply
  re-anchor at re-attach, so NO offline digestion is invented or
  applied. Actual opcode 116 eat flow remains M5-T6.

#### 9.4b.16 actedSinceEntry [T4b2]

- The source `PFLAG_MOVED_SINCE_ENTRY` + `NotifyMonstersOfPresence`
  mechanism means FIRST ACTION since room entry — including turning
  (`UserTurn` fires it with zero translation) and many non-movement
  actions (attacks, casts, etc.) — NOT "physical displacement occurred".
  Voxilian names the runtime concept truthfully: `actedSinceEntry`
  (player-owned bool on the entity). T4b2 invents NO wire/room flag bit
  numbers.
- Frozen architecture: fresh player attach/logon starts false; a
  qualifying owner-local player action sets it true through one narrow
  owner-local hook (conceptually `MarkActedSinceEntry(id)`); movement
  integration sets/routes it at the source-faithful point (an ACCEPTED
  processed player movement input — including a zero-translation/
  turn-like accepted input — qualifies, per `UserMove`/`UserTurn`);
  future T6/T7 actions call the same narrow hook; ordinary technical
  32 m CELL handoff PRESERVES it (CELL handoff is NOT Meridian room
  entry); future actual world/room/portal entry may reset it ONLY
  through an explicit hook consuming an ALREADY-RESOLVED reset policy.
- Safe-room boundary (source `NewOwner`): the source resets the flag on
  room entry only when the destination room is NOT no-combat / sanctuary
  / safe-death (and not chaos night). Voxilian `world.VolumeFlags` is
  intentionally opaque with no assigned sanctuary/safe bits, so T4b2
  MUST consume an already-resolved boolean reset decision (or expose the
  narrow hook for the later content-owning task) and MUST NOT assign
  ROOM_SANCTUARY / ROOM_TRIPLE_HEAL / ROOM_NO_COMBAT / ROOM_SAFE_DEATH
  to arbitrary Voxilian bits. `NotifyMonstersOfPresence`'s monster-aggro
  side effect is M7 scope; only the vitals gate is consumed here.

#### 9.4b.17 Deterministic ordering [T4b2]

Source audit (`timer.c`): timers are deadline-ascending; equal
millisecond deadlines fire in creation order (insertion after existing
`<=` nodes, monotonic timer IDs); one timer per activation. Voxilian
freezes the deterministic equivalent: due processing runs as its own
Step phase in canonical engine order (tick-start worklist order: CellCoord
X/Z then EntityID ascending — the same canonical order as movement), and
WITHIN one player the slot order is fixed: health, then mana, then rest.
DOCUMENTED DIVERGENCE: tick quantization collapses distinct millisecond
deadlines onto one sim tick and does not reproduce global cross-entity
creation order; the frozen replacement (canonical entity order + fixed
intra-entity slot order) is deterministic, depends on NO map iteration /
memory address / scheduler order, and is the smallest representation
preserving per-entity source ordering (health-before-mana creation
precedence at attach matches the per-entity slot order). Each slot fires
at most once per Step (§9.4b.10), so equal-tick processing cannot
cascade.

v0.3.31 pins the timer phase's position relative to movement. The
final per-entity Step order is FROZEN as:

```text
1. verify tick-start resident ownership epoch (existing worklist)
2. consume/process movement input
3. integrate movement/collision/handoff
4. finalize + emit MovementUpdate if applicable
5. process the T4b2 player runtime for THIS SAME entity:
       health due, then mana due, then rest due
6. append the position-history sample
```

This remains ONE canonical tick-start worklist in CellCoord/EntityID
order — NO second global map iteration and no timer map walk; the
runtime phase is one small private per-player step called from
`Engine.Step` after movement output and before history sampling, only
when the entity is a player. Consequences (documented AND tested):

1. An ACCEPTED pending player movement input marks
   `actedSinceEntry = true` when that input is CONSUMED in the
   movement phase, before the same Step's due processing — including
   zero-translation/turn-like accepted input (heldDirs may resolve to
   no displacement; it still counts as the first action). Therefore,
   if the first action and a health deadline occur on the same tick,
   the health deadline sees `actedSinceEntry = true`.
2. Movement/run selection happens BEFORE rest recovery: a player at
   Vigor 9 requesting run on the same tick that a rest event raises
   Vigor to >= 10 still WALKS that tick and may run from a later
   tick. This frozen movement-before-vitals ordering is Voxilian's
   explicit replacement for source per-millisecond deadline
   interleaving.
3. Technical cell handoff occurs before timer processing, but the
   SAME entity object is still processed exactly once from its
   tick-start work item: runtime metadata survives, each due event
   fires exactly once, and the re-arm is one deadline (no duplicate
   destination processing — §5.4.3/§9.4b.8).
4. Movement output happens before any vitals event produced by the
   timer phase for that entity on the same Step.
5. A slot newly re-armed during processing is not revisited until a
   later Step (§9.4b.10); a due slot fires once, never N catch-up
   times.

#### 9.4b.18 Run-gate wiring in Step [T4b1]

The per-entity run decision in movement integration consults the player
authoritative gate for players and the injected `RunGate` for generic
entities (§9.4b.7). The gate is consulted ONLY for genuinely moving
controls (existing behavior preserved); no movement code path may call
`HasVigor`.

#### 9.4b.19 Snapshot/inspection boundary (frozen)

`internal/sim` continues to import NO `internal/store`, `internal/persist`,
pgx, or sqlc output. The §9.4b.6 event is the ONLY vitals notification
seam; it carries immutable values and performs no blocking work on the
sim owner. Durable identity/revision mapping and saver composition
remain outside `PlayerVitals` (T7/M4-T4 composition).

#### 9.4b.20 T4b1 test minimums (frozen)

No sleeps, no wall clock, manual clock only where tick delivery is
needed. At minimum: generic entity remains generic (behavior + snapshot);
player attach accepts valid vitals; attach rejects invalid vitals with
zero mutation (no ID consumed for the add form); caller mutation after
attach cannot alias live state; snapshot/inspection copies cannot alias
live state; zero-valued Stomach/Exertion are player vitals, not
"no vitals"; every §9.4b.5 family returns the REAL T4a results
(composition against the production helpers, no formula re-derivation in
tests) including the over-cap negative-delta corners and strict `>20000`
exertion boundary; failed mutation leaves the entity unchanged; generic
entity passed to a player mutation -> `ErrEntityNotPlayer`; unknown
entity -> `ErrEntityNotFound`; vigor 9 walks on a run request / vigor 10
and 11 run / generic entity still delegates to the injected M4 gate;
cross-cell handoff preserves exact vitals and classification; ordinary
generic handoff regression stays green; dirty seam: real change -> exactly
one immutable event, T4a no-op -> no event, failure -> no event.

#### 9.4b.21 T4b2 test minimums (frozen, for the later task)

Manual-tick/manual-clock tests: deadline creation/cancel/keep per
NewHealth/NewMana (including input changes NOT restarting a running
deadline); acted/idle health gating (idle re-arm without healing);
health-at-zero never schedules; mana ungated; rest lifecycle (start
no-op, stop cancel, always re-arm, below-threshold-only recovery,
threshold does not stop rest); due-tick arithmetic incl. u32 wrap and
`< 2^31` delay bounds via the ONE conversion; deterministic ordering
(canonical entity order, fixed slot order, at-most-once per Step);
stomach anchor (fractional-second preservation across repeated lazy
updates, wrap, re-attach re-anchor); handoff preserves all runtime
metadata with no double firing; logon initialization snapshot; the
§9.4b.14a runtime-input validation/ownership matrix; the §9.4b.22
post-commit guard corners; and the §9.4b.17 movement-before-vitals
phase-ordering pin (Vigor-9 run-request-same-tick walk).

#### 9.4b.22 Live post-commit validity guard [T4b2, v0.3.31]

T4a pure/value mechanics stay UNCHANGED: in particular NO bound is
added to the source-faithful pure `AdjustMaxMana`/`ComputeMaxMana`
(the source adds blindly). But a live player entity is canonical
runtime state, so T4b2 freezes: a `PlayerVitals` value may be
committed to a live entity ONLY IF `after.Validate()` succeeds. The
guard is ONE narrow commit check at the §9.4b.6 seam, not scattered
special cases. Consequences:

- every successful T4a output is post-validated before storage;
- if post-validation fails, live state stays bit-identical, NO dirty
  event fires, and the caller receives the validation error;
- this primarily hardens the source-unreachable hostile corner where a
  signed `AdjustMaxMana` request would make `MaxMana < 1` (pinned:
  `MaxMana 20 + (-19) -> MaxMana 1` allowed; `MaxMana 20 + (-20) ->
  rejected`, live MaxMana remains 20);
- this guarantees T4b2 scheduling never receives a live player with an
  invalid MaxMana, so no user-controlled input can create a panic path
  through invalid stored vitals.

### 9.5 M5-T5 death pipeline (normative freeze, v0.3.33)

Source basis: `player.kod` `Killed`/`ApplyDeathPenalties`/`GetDeathCost`/
`SetDeathCost`/`CreateCorpse`/`ChangeSpellAbility`/`ChangeSkillAbility`,
`user.kod` `UserGotoDeadRoom`, `uworld.kod` `LeaveHold`/`ZaptoCorpse`,
`body.kod`, `portlife.kod`, `item.kod` `DropOnDeath`, `settings.kod`
`GetDefaultDeathCost` — audited 2026-09-08 against upstream commit
`095c07b69e957fb5c49593e6ad488b4c64ba088d`; reconciled in
`meridian59.md` §9.5. Source wins over older paraphrases.

#### 9.5.1 Ownership split and the two-phase lifecycle

 M5-T5 is TWENTY-THREE tasks (this section is their shared boundary;
 the former single T5c is split into T5c1–T5c4, frozen v0.3.39 in
 §9.5.1a, T5c2 is further split into T5c2a+T5c2b, frozen
 v0.3.40 in §9.5.1b, T5c3 is further split into
 T5c3a+T5c3b+T5c3c+T5c3d, frozen v0.3.43 in §9.5.1d, T5c3c is
 further split into T5c3c1+T5c3c2+T5c3c3, frozen v0.3.45 in
 §9.5.1f, T5c3c3 is further split into
 T5c3c3a+T5c3c3b+T5c3c3c, frozen v0.3.48 in §9.5.1h, the
 c3c3b recovery contract is frozen v0.3.49 in §9.5.1h,
 T5c3c3c is further split into T5c3c3c1+T5c3c3c2, frozen
 v0.3.50 in §9.5.1i, the c3c3c2 gameplay contract is
 frozen v0.3.51 in §9.5.1j, T5c3d is further split into
 T5c3d1+T5c3d2+T5c3d3, frozen v0.3.52 in §9.5.1k,
  T5c3d2 is further split into T5c3d2a+T5c3d2b, frozen
  v0.3.53 in §9.5.1k, T5c3d2b is further split into
  T5c3d2b1+T5c3d2b2, frozen v0.3.54 in §9.5.1k, and the
   d2b2 Portal persistence execution contract is frozen
   v0.3.55 in §9.5.1k, and T5c3d3 is further split into
   T5c3d3a+T5c3d3b, frozen v0.3.56 in §9.5.1k, and the d3a
   retry/health correction is frozen v0.3.57 in §9.5.1k):

- **T5a — pure/source-faithful death mechanics and immutable plans**
  (§9.5.4–§9.5.14 pure surface; §9.5.17 non-scope).
- **T5b1a — durable death schema + SQL primitives** (§9.5.8a): ONE
  narrow goose migration (`pending_deaths` + `item_pk_protections`)
  plus low-level sqlc primitives. No Store transaction, no sim.
- **T5b1b — durable immediate death-entry transaction** (§9.5.8a,
  §8.1/§8.3 rules): one atomic critical Store operation conceptually
  `CommitDeathEntry(ctx, plan)` covering pending-death recovery state,
  character immediate death state, corpse row, droppable item relocation,
  PK-drop metadata, advancement immediate reset/halve, and the existing
  kills audit row when the resolved killer fits the existing
  character/mob identity domain. NO death/drop ledger row is written:
  T5b1b invents no ledger kind (§9.5.8a is binding) —
  plus stale/crash/commit-ambiguity proof. Depends on T5b1a.
- **T5b2a — durable Portal-of-Life state transition** (§9.5.10,
  §8.1/§8.3 rules): one SEPARATE atomic critical Store operation
  conceptually `CommitPortalOfLife(ctx, req)` covering ONLY the
  character-root CAS plus the pending-death lowers-only cost update
  with the once-per-corpse flag. Depends on T5a + T5b1b.
- **T5b2b — exactly-once Underworld-exit penalty consumption**
  (§9.5.11–§9.5.13): one SEPARATE atomic critical Store operation
  conceptually `CommitDeathPenalties(ctx, plan)` covering the complete
  already-resolved post-penalty character snapshot, pending-death
  verification against the planned effective cost, child state
  persistence, and pending-row deletion in the same transaction.
  Depends on T5a + T5b1b + T5b2a.
- **T5c1 — multi-root critical Saver coordination** (§8.3.17):
  the generic Store-agnostic `internal/sim` Saver primitive that
  atomically advances MULTIPLE already-tracked aggregate roots
  through ONE caller-supplied critical persistence callback.
  Depends on the existing Saver/persistence foundation only.
- **T5c2a — materialized death recovery reads + reload adapters**
  (§9.5.1b): Store read-only recovery loaders returning the
  COMPLETE death-relevant aggregate state (character root + full
  spells/skills + pending-death child; item root + full location +
  PK-protection child) inside ONE `REPEATABLE READ, READ ONLY`
  transaction each, plus `persist` staged `sim.ReloadFunc`
  adapters bridging them into the existing `ReconcileSaver`.
  Depends on T5b1b + T5b2a + T5b2b. No new migration, query, or
  generated code.
- **T5c2b — critical death persistence adapters** (§9.5.1c): the
  `persist` write adapters executing `CommitDeathEntry` /
  `CommitPortalOfLife` / `CommitDeathPenalties` through
  `sim.Saver.WriteCriticalSet`, mapping execution-time Saver
  revisions into Store request `ExpectedRevision` fields. Depends
  on T5c1 + T5c2a + the existing T5b1b/T5b2a/T5b2b Store
  transactions.
- **T5c3a — player runtime identity + typed owner ingress**
  (§9.5.1d): durable `CharacterID` association on a live player
  entity, the one-live-entity-per-`CharacterID` invariant, typed
  player initialization, and the typed concurrent
  `EnqueueAddPlayerEntity` owner command. `internal/sim` only. No
  death state, no relocation, no persistence, no gateway wiring.
- **T5c3b — death-safe relocation + runtime quiesce/
  reinitialization** (§9.5.1d + §9.5.1e): the owner-local primitives future
  death transitions require — resolved placement acceptance as
  `world.Vec3` input (no hard-coded Underworld/newbie-home
  coordinates), atomic explicit same-/cross-cell relocation under
  the existing ownership-generation rules, movement quiescence,
  rest/health/mana deadline cancellation for death, and
  deterministic runtime reinitialization after accepted post-death
  state. `internal/sim` only; depends on T5c3a + T5a + T4b2. No
  PG/persist/store/gateway/proto work.
- **T5c3c1 — immediate-death lifecycle gate + attempt correlation**
  (§9.5.1f): the owner-local player life-state gate (`Alive` /
  `DeathPersisting` / `AwaitingRespawn`), one correlated
  immediate-death persistence attempt at a time (per-entity ephemeral
  death epoch + immutable `DeathAttemptToken`), the owner-local
  begin-death transition over the existing `PlayerQuiesceForDeath`
  semantics, the correlated owner-local post-death
  completion/install wrapper over the existing
  `PlayerInstallPostDeathState` (applied vs duplicate-idempotent),
  ordinary gameplay mutation/input rejection while death is in
  progress or awaiting respawn, and retry-safe duplicate completion
  handling. `internal/sim` only. Depends on T5c3a + T5c3b. No T5a
  immediate plan composition, no double-death time calculation, no
  complete durable Character/Item capture, no Store-domain types, no
  Saver, no `CommitDeathEntry`, no PG, no workers/goroutines, no
  completion ingress, no zero-HP automatic dispatch, no
  gateway/protocol.
- **T5c3c2 — complete immutable immediate-death capture +
  Store-domain persistence mapping** (§9.5.1f): the still-missing
  complete immutable persistence-content boundary — a
  store-independent sim-domain capture sufficient to build the
  complete `store.DeathEntryRequest` (complete current character
  aggregate content required by death + complete affected item
  aggregate content, T5a plans mapped onto that captured content,
  sim-domain → Store-domain mapping inside `internal/persist`)
  without importing `store` into `sim`, without re-reading older PG
  state and silently discarding newer in-memory state, and without
  exposing raw sim `CriticalSetWrite`. Depends on T5c3c1 + T5a +
  T5c2b. The exact capture API is deferred to T5c3c2's own
  pre-implementation audit/spec freeze.
- **T5c3c3a — authoritative immediate-death owner completion +
  typed completion ingress** (§9.5.1h): one complete
  authoritative immediate-death completion value plus the
  owner-local atomic installation of placement, post-death
  vitals, runtime inputs, and the post-death durable shadow with
  the existing `DeathAttemptToken` correlation (Applied vs
  Duplicate), plus the typed bounded owner-ingress command for
  that completion. `internal/sim` only. Depends on T5c3b +
  T5c3c1 + T5c3c2. No `CommitDeathEntry`, no Saver, no Store, no
  PG, no recovery, no worker, no zero-HP dispatch, no
  gateway/protocol.
- **T5c3c3b — bounded off-owner CommitDeathEntry + materialized
  recovery executor** (§9.5.1h, frozen v0.3.49): bounded off-owner
  execution (no goroutine-per-death) of
  `persist.CommitDeathEntry`, exact callback expected-revision
  observation, explicit T5c2a character + affected-item recovery
  on stale/ambiguous results (no blind replay), reconciliation of
  every Saver participant, conservative exact-`expected+1` plus
  semantic content proof before any completion, and construction
  of the authoritative c3c3a completion value with
  retry/redelivery of the typed owner completion when owner
  ingress is temporarily unavailable. Depends on T5c3c3a +
  T5c2a + T5c2b. A persistence worker MUST NEVER mutate a live
  sim entity: any T5c2a `ReloadCandidate.Apply` used off-owner
  may mutate only worker-local staged values, and live entity
  replacement occurs ONLY through the typed c3c3a owner
  completion. No gateway/protocol.
- **T5c3c3c1 — guaranteed bounded executor reservation +
  prepared activation seam** (§9.5.1i): reservation of one
  bounded executor queue-capacity slot BEFORE any owner
  lifecycle mutation, the one-shot reservation state machine
  (reserved → prepared → activated / cancelled), prepare /
  freeze / map of the complete death work BEFORE
  `PlayerBeginDeathPersistence`, activation that cannot fail
  with queue-full because the held permit already owns the
  capacity, cancellation/release, exact queue-permit
  accounting, and preservation of the existing `TrySubmit`
  behavior. `internal/persist` plus one narrow
  store-independent interface in `internal/sim`. Depends on
  T5c3c3b. No `PlayerLifeState` mutation, no zero-HP routing,
  no double-death timestamps, no `Killed` sequencing, no T5a
  composition, no `DeathContext` resolution, no item/drop
  policy resolution, no Token handling, no placement
  selection, no gateway/protocol.
- **T5c3c3c2 — zero-HP resolved T5a orchestration + double-death
  runtime gate** (§9.5.1i, future): zero-HP `Killed`
  orchestration, the source-order double-death runtime gate,
  ephemeral last-death-seconds state, the resolved whole-second
  death-time input, Avoided / Cheap / Normal routing, resolved
  T5a planning, the actual Token ItemID + restored rest
  threshold, complete per-item resolved drop/content facts,
  resolved newbie-home vs Underworld placement, construction of
  `ImmediateDeathCapture`, the owner transition to
  `DeathPersisting` ONLY after reservation work has
  successfully prepared, and activation of that
  already-prepared reserved work. No gateway/protocol. Depends
  on T5c3c3a + T5c3c3b + T5c3c3c1 + T5a + T5c3c2. The exact
  gameplay API is deferred to c3c3c2's own Phase-A source
  freeze.
 - **T5c3d1 — authoritative pending-death owner state +
   immediate-completion handoff + respawn-release primitive**
   (§9.5.1k): the store-independent `PendingDeathRuntime`
   value, owner-local pending state on the player entity,
   the extended immediate-death completion carrying
   authoritative pending state (normal-success construction
   from `DeathEntryResult`, proven-lost-ack construction
   from the recovered pending snapshot), atomic owner
   install, pending inspection, the authoritative
   recovery/hydration seam, and the owner-local
   respawn-release transition `AwaitingRespawn -> Alive`.
   `internal/sim` + the narrow `internal/persist`
   recovery mapper. Depends on T5c3c3a + T5c3c3b +
   T5c3c3c2 + T5c2a. No Portal calculation/commit, no
   Portal async worker, no Underworld `LeaveHold`, no
   `PlanDeathPenalties` / `CommitDeathPenalties`, no
   penalty RNG, no pending deletion, no gateway opcode
   120, no 214 / 215 transport.
  - **T5c3d2a — Portal-of-Life owner attempt +
    immutable current-state capture + typed owner
    completion/abort** (§9.5.1k): the store-independent
    `PortalOfLifeResolvedInput` value, the per-entity
    ephemeral Portal-attempt epoch + `PortalAttemptToken`
    (NOT the `DeathAttemptToken` epoch, NOT a Store
    revision, NOT an OpID), per-entity Portal in-flight
    state, `PlanPortalOfLife` + `ReducePendingDeathCost`
    composition (proposed 5..80 vs lowers-only expected
    effective cost), the immutable complete current
    character capture (`PortalOfLifeCapture`: current
    position + current vitals + complete deep-frozen
    durable shadow + deep-frozen pending-before + target
    corpse + proposed/expected costs), the
    store-independent sim-domain Portal work-reservation
    interface (`PreparePortalOfLifeWork` /
    `ActivatePortalOfLifeWork` /
    `CancelPortalOfLifeWork`; non-blocking; no persist/
    Store/revision/PG/result-channel/closure), the
    Prepare-before-attempt ordering (validate, plan,
    reduce, freeze capture with the predicted
    `portalEpoch + 1` token, Prepare, ONLY then
    `portalEpoch++` + install attempt + same-turn
    Activate), the canonical owner-local orchestration
    operation, once-per-pending attempt serialization
    (`ErrPortalAttemptInFlight`), epoch exhaustion
    (`ErrPortalAttemptExhausted`), the typed success
    completion (`PortalOfLifeCompletion`: token +
    authoritative pending with `PortalUsed == true`) with
    Applied vs Duplicate (duplicate-before-payload-
    validation) owner apply, the definitive owner abort
    primitive (exact abort clears in-flight with pending
    unchanged; never undoes a success; repeated exact
    abort idempotent; late success after abort is
    `ErrPortalAttemptMismatch`), the same-mailbox typed
    completion/abort ingress, and the hydration guard
    (in-flight Portal rejects
    `PlayerInstallRecoveredPendingDeath` with
    `ErrPortalAttemptInFlight`). `internal/sim` only.
    Depends on T5c3d1 + T5a. No Store/PG/Saver/persist
    work: no Portal executor, no Store mapper, no
    `CommitPortalOfLife` call, no Saver calls, no PG
    recovery, no lost-ack proof, no `ReconcileSaver` /
    `ResolveReconciled`, no worker/goroutine/queue, no
    world `CorpsePortal` object, no caster mana charging,
    no spell targeting, no gateway/proto/session, no
    Underworld `LeaveHold`, no `PlanDeathPenalties` /
    `CommitDeathPenalties`, no pending deletion. Valid
    resident life states are `PlayerLifeAwaitingRespawn`
    OR `PlayerLifeAlive` (`DeathPersisting` rejected;
    `MIGRATING` keeps `ErrCellHandoffRequired`); an
    `Alive` player stays `Alive` with ordinary gameplay
    accepted while Portal persistence is in flight.
  - **T5c3d2b1 — reserved Saver critical slot /
    generation seam for active-player Portal persistence**
    (§9.5.1k, frozen v0.3.54): ONE generic Store-independent
    `internal/sim` Saver reservation primitive (no Store, no
    persist, no PG, no Portal executor, no recovery). It
    reserves the EXISTING per-key Saver gate(s) plus one
    already-allocated critical dirty generation per
    participant at Reserve time, executes later with
    execution-time expected revisions, and keeps normal
    CriticalSet success/error semantics with newer-pending
    retention. Depends on T5c1 + T5c3d2a. No d2a Portal
    owner behavior change.
  - **T5c3d2b2 — bounded off-owner Portal executor +
    Store mapping + in-critical-callback lost-ack proof**
    (§9.5.1k, frozen v0.3.55): the Store-domain Portal
    mapper (`MapPortalOfLifeCapture` with zero request on
    error, deep-frozen before queue publication), the
    bounded Portal executor (fixed workers, bounded queue,
    explicit one-shot `Run`, non-blocking capacity
    reservation, DeathExecutor shutdown semantics),
    the concrete `PortalOfLifeWorkReservation`
    (reserved/prepared/activated/cancelled one-shot state
    machine owning the queue permit + frozen work + the
    d2b1 reserved Character Saver critical slot from
    successful Prepare), off-owner `CommitPortalOfLife`
    through exactly one reserved `CriticalSetReservation`
    `Execute` (no ordinary `Saver.WriteCriticalSet`, no
    Store replay), the exact callback expected revision E,
    the in-callback read-only lost-ack materialized proof
    (character `E+1` + semantic content equality +
    pending-row proof with nil `CorpseID` valid; success
    returns `E+1` preserving newer `MarkDirty` snapshots;
    failure returns `ErrPortalCommitUnproven` fail-closed
    with no owner abort once Store was invoked), normal +
    proven-lost-ack owner completion (pending-only,
    `Applied` vs idempotent `Duplicate`, `ErrSimIngressFull`
    redelivery on the same worker), the
    definite-no-execution owner abort (typed abort ONLY
    when Store was never invoked; Store-crossed paths
    never abort), and bounded owner ingress redelivery.
    Depends on T5c3d2a + T5c3d2b1 + T5b2a + T5c2a + T5c2b.
    No Underworld-exit penalties. After a PROVEN Portal
    lost-ack d2b2 MUST NOT call `ReconcileSaver` /
    `ResolveReconciled` (that would discard newer
    character snapshots captured while the Portal Store
    operation was in flight for a still gameplay-active
    character). The existing public `persist`
    `CommitPortalOfLife` T5c2b adapter behavior is
    unchanged and stays off the reservation path.
  - **T5c3d3a — authoritative Underworld-exit penalty
    owner attempt + gameplay quiesce + frozen retryable
    post-penalty capture + typed owner
    completion/retryable transition** (§9.5.1k):
    the actual authoritative Underworld `LeaveHold`
    event, the current pending cost snapshot, narrowly
    resolved penalty inputs (`DefaultDeathCost` +
    `FrenzyActive` only; pending cost, still-newbie,
    murderer, stamina, and spell/skill inputs are
    derived from the live entity, never
    caller-supplied), source flag interpretation
    (`MURDERER = 0x000002`, `OUTLAW = 0x000008`,
    `HAUNTED = 0x000100`, `TUTORIAL = 0x000800`;
    still-newbie means `Flags & 0x000800 == 0`),
    exactly one `PlanDeathPenalties` call with
    deterministic owner RNG per live attempt, the exact
    complete post-penalty `PlayerVitals` +
    `PlayerDurableState` (outlaw/haunted clears +
    ability losses only; `ReevaluatePK`/`QuitGuild`
    stay classification-only hooks), the new player
    life state `PlayerLifeDeathPenaltyPersisting`
    (gameplay-quiesced: no movement translation, no
    health/mana/rest timer mutation, ordinary
    Player* mutation rejected), the frozen retryable
    penalty capture (complete POST-penalty
    vitals/durable plus PRE-consumption `PendingBefore`;
    future Store mapping MUST use
    `PendingBefore.EffectiveCost`, never
    `Plan.ScaledCost`), the penalty attempt
    token/epoch, the Store-independent
    `DeathPenaltyWorkProvider` / `DeathPenaltyWorkReservation`
    interfaces with Reserve-before-RNG ordering
    (infrastructure capacity failure consumes zero
    RNG and mutates nothing), epoch++/attempt-install/
    life-lock BEFORE Prepare then Activate in the same
    owner turn (frozen v0.3.57; supersedes
    Prepare-while-Alive), lock-on-Prepare/Activate-failure
    (no unlock, no reroll), exact-plan retry without
    consuming RNG again, the definitive pre-Store
    retryable owner notification (`Applied` vs
    idempotent `Duplicate`), the typed same-mailbox
    completion/retryable ingress, and the owner-only
    final apply (exact Vitals+Durable install plus
    owner-local `reconcileHealth`, then pending clear;
    frozen v0.3.57). `internal/sim` only:
    no Store, no PG, no Saver implementation, no queue/worker,
    no `CommitDeathPenalties`, no recovery, no
    lost-ack proof, no gateway/proto/session. Depends
    on T5c3d1 + T5c3d2a + T5c3d2b2 + T5a.
    T5c3d3a Underworld `LeaveHold` MUST NOT consume
    pending penalties while a Portal attempt against that
    pending death remains in flight.
  - **T5c3d3b — bounded penalty persistence executor +
    Store mapping + in-critical-callback
    pending-deletion/lost-ack proof** (§9.5.1k,
    future): the concrete bounded `PenaltyExecutor`
    implementing `DeathPenaltyWorkProvider` (Reserve
    synchronously owns one bounded queue permit PLUS
    one Saver `ReserveCriticalSet` slot BEFORE owner
    RNG rolls), the CPU-only Prepare (map + freeze,
    no Saver/queue acquisition, no Store I/O), the
    Store mapper (complete capture post-penalty
    character with `ExpectedRevision = 0` placeholder;
    `ExpectedPendingCost =
    PendingBefore.EffectiveCost`), exactly one
    `CommitDeathPenalties` inside exactly one reserved
    `Execute` callback, the in-callback materialized
    proof (recovered revision `== E+1` exactly, semantic
    post-penalty content equality, `Pending == nil`
    as the exactly-once deletion proof; proven path
    returns `E+1` as ordinary reserved success with no
    replay/reconcile; unproven path is
    `ErrDeathPenaltyCommitUnproven` fail-closed), the
    pre-Store-only typed retryable owner notification
    (never after the critical callback begins), and
    owner success completion/redelivery. Depends on
    T5c3d3a + T5c3d2b1 + T5b2b + T5c2a + T5c2b. No
    gateway.
   C→S 120 `respawn_ack` is NOT the synonym for
   Underworld `LeaveHold` / `ApplyDeathPenalties`: T5c4
   owns opcode 120 transport/state routing while T5c3d3a
   owns the gameplay event "player actually leaves the
   Underworld".
   - **T5c4 — gateway death wire/state integration + reconnect E2E**:
     gateway/state-machine routing, rate-gated C→S 120 handling, critical
     S→C 214 / 215 delivery, session/Presence/NetEntityID composition,
     reconnect/end-to-end proof reusing the existing 120/214/215 codecs
     (no second protocol). Depends on T5c3a + T5c3b + T5c3c1 + T5c3c2 +
     T5c3c3a + T5c3c3b + T5c3c3c1 + T5c3c3c2 + T5c3d1 + T5c3d2a + T5c3d2b1 + T5c3d2b2 + T5c3d3a + T5c3d3b + the existing M4 gateway/presence/fanout foundation.

    M5-T5-complete is `T5a + T5b1a + T5b1b + T5b2a + T5b2b + T5c1 + T5c2a + T5c2b + T5c3a + T5c3b + T5c3c1 + T5c3c2 + T5c3c3a + T5c3c3b + T5c3c3c1 + T5c3c3c2 + T5c3d1 + T5c3d2a + T5c3d2b1 + T5c3d2b2 + T5c3d3a + T5c3d3b + T5c4` (TWENTY-THREE tasks).

Ledger contract (binding on T5b2a/T5b2b): Portal-of-Life writes ZERO
ledger rows. Underworld-exit death penalties write ZERO ledger rows.
§8 ledger is the append-only money/item movement audit
(trade/bank/vault/loot); no death-penalty ledger kind is frozen.
§8.1 requires ledger/audit rows to share the critical transaction
WHEN an operation produces such rows — it does not require every
critical state mutation to invent an audit row. No death-penalty
ledger kind is invented. Death history remains the existing `kills`
row written during T5b1b where the killer was auditable. Recovery is
always materialized state, never ledger replay.

Ability persistence (binding): there is NO spell-row or skill-row
revision/CAS root. `characters.revision` is the sole character
aggregate CAS root. `character_spells` and `character_skills` are
child rows guarded by the successful character-root CAS and replaced
transactionally as part of the complete CharacterSnapshot. T5b2b
reuses `saveCharacterSnapshotTx`; no separate ability CAS exists.

Death is TWO durable phases mirroring source. Phase 1 (immediate
real-death entry) and phase 2 (Underworld exit) are separate atomic
critical transactions; NO database transaction remains open between them.
The old phrase "single-txn state+ledger" means each phase's own mutation
is atomic with its audit rows (§8.1) — never one transaction spanning the
lifecycle.

Newbie-home exception (binding, frozen v0.3.42, §9.5.8b): a real
death with `NewbieHomeRespawn == true` (death room in the resolved
newbie range, direct teleport to the newbie home, no Underworld
entry) has NO delayed Underworld-exit penalty phase, so its Phase-1
death entry commits the character post-death snapshot, item
relocations if any, corpse, and optional kill with NO
`pending_deaths` row. Only `NewbieHomeRespawn == true` suppresses
the pending row; cost zero alone never does.

#### 9.5.1a M5 death runtime integration layers (T5c split, frozen v0.3.39)

The former single T5c crossed four distinct ownership layers, so it
is split into T5c1–T5c4 with the dependencies frozen in §9.5.1.
This section freezes the persistence-coordination contract (T5c1)
and the high-level boundaries of T5c2–T5c4. T5c1 performs NO PG
I/O directly, adds NO Store/persist production code, NO
PostgreSQL, NO migration, NO sqlc change, NO gateway/proto work,
NO `CharacterID` on `sim.entity`, NO death lifecycle state, and
NO snapshot load/recovery APIs — those belong to T5c2–T5c4.

T5c1 ownership (binding): T5c1 adds the generic Saver primitive
required for a critical PG transaction that atomically advances
MULTIPLE already-tracked aggregate roots (e.g. a death entry
touching one character root plus zero-or-more item roots). It
belongs in `internal/sim` because the Saver owns tracked
aggregate identities, known persisted revisions, per-key write
gates, dirty generations, pending snapshot ownership, and
reconcile-blocked state. The primitive itself is Store-agnostic:
`internal/sim` MUST NOT import `store`, `persist`, `pgx`,
`sqlc/gen`, or Prometheus. A caller-supplied callback performs
the actual critical persistence. No death-specific logic belongs
in the Saver.

Why ordinary WriteThrough is insufficient (binding): running the
multi-root Store transaction (e.g. `CommitDeathEntry` atomically
CASing the character root plus item A/B roots) outside Saver
ownership would race periodic/manual/critical single-root Saver
writes, while calling single-root `WriteThrough` separately per
root would destroy the atomic Store transaction. Therefore all
participating Saver gates MUST be owned simultaneously while ONE
caller callback executes the underlying critical transaction.

Canonical multi-root gate ordering (binding): all participant
keys are sorted using the existing `AggregateKey.Less` ordering
(Kind ascending, ID ascending, Scope lexical ascending) before
gates are acquired. Input order never determines lock order. The
caller's input slice is never reordered in place. Duplicate
participant keys are invalid. Each per-key gate is acquired in
canonical order and every acquired gate is released on every exit
path (preferably reverse order), so overlapping critical sets
cannot deadlock.

Execution-time revisions (binding): the Saver remains the
revision owner. The caller MUST NOT supply expected revisions.
Only after ALL participant gates are owned does the Saver
snapshot each participant's current authoritative known persisted
revision and supply those revisions to the callback — the
multi-root equivalent of existing single-root `WriteThrough`.
Expected revisions are never captured before gate ownership.

Critical generation / pending-snapshot semantics (binding): once
all gates are owned and all participants are revalidated, the
Saver allocates one new dirty generation per participant (its
critical generation) before invoking the callback. On success,
`pending.gen <= critical generation` is superseded by the
committed critical full state while `pending.gen > critical
generation` is retained — mirroring ordinary `WriteThrough`, so
a `MarkDirty` arriving while the callback runs survives. The T5c
runtime carries the additional caller contract that the owning
gameplay layer serializes/freezes the affected gameplay
aggregates from capture of the critical full-state request until
the critical callback completes. The Saver itself does NOT become
a gameplay mutex; no entity/item locks are invented in T5c1.

Critical error rule (binding): once the caller callback has been
INVOKED, an error cannot in general be classified by the generic
Saver as definitely-rolled-back vs
commit-acknowledgement-lost-after-commit. The generic safe rule
is therefore: ANY callback error after invocation advances NO
known revision, clears NO pre-existing pending snapshot, clears
inflight markers, reconcile-blocks ALL participants, and returns
an error preserving the callback's original cause AND
discoverable with `errors.Is(..., ErrSaverReconcileRequired)`
(including when the cause contains `ErrSnapshotStale`, context
cancellation, or operation-specific semantic errors). This
conservative rule is deliberate: a later owner performs complete
materialized-state reconciliation for every affected participant
before mutation resumes. No transaction retry occurs inside the
Saver; no outbox, no guessed rollback, no guessed commit.

Errors before callback invocation (binding): failures BEFORE the
callback runs (malformed/duplicate/empty key set, nil callback,
unknown participant, already reconcile-blocked participant,
context cancellation while acquiring gates or after gates but
before the callback, dirty-generation exhaustion,
`known == math.MaxInt64`) run NO callback, attempt NO
transaction, and do NOT blanket reconcile-block otherwise
healthy participants merely because no critical persistence was
attempted. Existing error domains are preserved where sensible.

Callback contract (binding), conceptually:

```go
type AggregateRevision struct {
    Key      AggregateKey
    Revision int64
}

type CriticalSetWrite func(
    ctx context.Context,
    expected []AggregateRevision,
) ([]AggregateRevision, error)
```

`expected` is canonical by `AggregateKey.Less` (a fresh slice;
callback mutation of it cannot alter Saver state). The callback
result may arrive in arbitrary order but MUST contain EXACTLY
one result per participant (no missing/extra/duplicate key) with
`returnedRevision == expectedRevision + 1` for every
participant. Malformed success results after callback invocation
are commit-ambiguous: reconcile-block ALL participants, advance
nothing, retain pending, and return zero/empty success output
with an error discoverable as BOTH `ErrSaverRevisionInvariant`
AND `ErrSaverReconcileRequired`. On fully valid results, under
one short metadata mutex, every participant advances to its
returned revision with `inflight = false`, pending cleared iff
`pending.gen <= critical generation` (retained otherwise), so no
participant temporarily appears advanced while another keeps its
old revision; the public success result is normalized to
canonical key order. No new metric is added in T5c1 and existing
`vox_saver_lag_seconds` semantics are unchanged.

T5c2a ownership (frozen in §9.5.1b): Store read-only recovery
loaders plus `persist` staged reload adapters. The ONLY T5c layer
that may add Store read APIs if required — never T5c1, and T5c2a
itself needs none (existing generated queries suffice).

T5c2b ownership (frozen in §9.5.1c): the `persist` write
adapters executing `CommitDeathEntry` / `CommitPortalOfLife` /
`CommitDeathPenalties` through `sim.Saver.WriteCriticalSet`.
Portal and DeathPenalties are one-root critical transactions but
still use `WriteCriticalSet` with a one-key participant set so
the conservative post-callback commit-ambiguity rule applies
uniformly. T5c2a MUST NOT implement them; the existing Store
write transactions are unchanged.

T5c3 ownership (frozen boundary only; split into T5c3a–T5c3d in
§9.5.1d, v0.3.43): T5c3a owns durable `CharacterID` association
with player runtime, typed player initialization, and the typed
player-add owner command (`internal/sim` only, no death
lifecycle); T5c3b owns the owner-local death-safe relocation +
runtime quiesce/reinitialization primitives over resolved
 placement (no hard-coded Underworld coordinates); T5c3c1+T5c3c2+T5c3c3 own the
 immediate-death lifecycle gate, complete immutable capture, and
 bounded persistence/recovery split (see §9.5.1f, v0.3.45);
 T5c3d owns the pending-death / Portal /
Underworld-exit async lifecycle (same off-owner rule;
opcode 120 transport stays T5c4).

T5c4 ownership (frozen boundary only; exact transport/reconnect
contract frozen v0.3.58 in §9.5.1l): gateway/state-machine
routing, rate-gated C→S 120 handling, critical S→C 214 / 215
delivery, session/Presence/NetEntityID composition,
reconnect/end-to-end proof reusing the existing 120/214/215
codecs. No second protocol.

#### 9.5.1b M5 materialized death recovery (T5c2a, frozen v0.3.40)

T5c2 is split because recovery correctness must be established
before write orchestration can safely depend on it, and because
the existing write snapshots are NOT by themselves complete
recovery shapes: `pending_deaths` is mutable CHILD STATE of the
character aggregate and `item_pk_protections` is mutable CHILD
STATE of the item aggregate. Recovery of those roots for
death/runtime purposes MUST therefore include those children; a
`CharacterSnapshot`-only or `ItemSnapshot`-only reload is
forbidden for the death reconciliation path.

Character death-recovery shape (binding), conceptually:

```go
type PendingDeathSnapshot struct {
    CharacterID      int64
    EffectiveCost    int16
    DeathTimeSeconds int64
    CorpseID         *int64
    PortalUsed       bool
}

type DeathCharacterRecoverySnapshot struct {
    Character CharacterSnapshot
    Pending   *PendingDeathSnapshot
}
```

`Character` is the COMPLETE mutable character aggregate snapshot
already defined (ID, persisted revision in `ExpectedRevision`,
Karma, PosX/Y/Z, Vitals, Advancement, Flags, complete Spells,
complete Skills — no name/face/hometown/base-stats/account/
session/NetEntityID/regen-metadata expansion; T5c2a is not a
world-entry loader redesign). `Pending` nil means no
`pending_deaths` row; non-nil is the exact currently
materialized pending-death child state. `pending_deaths.created_at`
is operational only and is NOT included. `CorpseID` non-nil is
the current FK association; nil means the pending death survives
while the corpse has expired/been deleted. The corpse ROW is
never loaded into the character recovery shape: corpse is not a
CAS child of the character aggregate and remains independently
mutable through expiry.

Item death-recovery shape (binding), conceptually:

```go
type ItemPKProtectionSnapshot struct {
    ItemID            int64
    VictimCharacterID int64
    ExpiresAt         time.Time
}

type DeathItemRecoverySnapshot struct {
    Item         ItemSnapshot
    PKProtection *ItemPKProtectionSnapshot
}
```

`Item` is the complete item root (persisted revision in
`ExpectedRevision`, Qty, Hits, Enchants, complete
`ItemLocationSnapshot`). `PKProtection` nil means no
`item_pk_protections` row; non-nil is the exact materialized
protection child. No killer identity is invented; no expiry
interpretation or enforcement happens here — an
expired-but-not-yet-cleaned protection row still round-trips
exactly. This is a pure materialized-state read: no death
mechanics, no Portal/penalty calculation, no corpse/protection/
pending mutation, no auto-creation.

Point-in-time consistency (binding): each complete recovery read
executes inside ONE PostgreSQL `REPEATABLE READ, READ ONLY`
transaction — character recovery spans `characters`,
`character_spells`, `character_skills`, `pending_deaths`; item
recovery spans `item_instances`, `item_locations`,
`item_pk_protections`. A plain `READ COMMITTED` multi-statement
read could observe mixed committed snapshots and is unacceptable
for aggregate replacement. No `FOR UPDATE`, no advisory lock, no
mutation, no stale metric. The transaction returns either one
internally coherent committed aggregate snapshot or an error
with zero recovery result — never partially loaded state.

Live-row and child semantics (binding): recovery is for a live
gameplay character, and `GetCharacterByID` also sees soft-deleted
rows, so `characters.deleted_at IS NOT NULL` is not loadable for
gameplay recovery — it fails with the repository's existing
missing-row convention (an error wrapping `pgx.ErrNoRows`),
never a zero-valued snapshot and never a resurrection. Missing
character root, missing item root, or missing item location
likewise fail the whole load with zero result: an item root with
no location is an incomplete/corrupt materialized aggregate and
no `Kind = 0` location is fabricated. Optional-child absence is
not an error: no `pending_deaths` row yields `Pending = nil`; no
`item_pk_protections` row yields `PKProtection = nil`.

Query reuse (binding): T5c2a composes the existing generated
queries `GetCharacterByID`, `ListCharacterSpells`,
`ListCharacterSkills`, `GetPendingDeathByCharacter`,
`GetItemInstanceByID`, `GetItemLocationByItemID`,
`GetItemPKProtection`. No new migration, no new SQL query, no
generated sqlc change, no raw production SQL (tests may use raw
SQL for fixture corruption/concurrency proof, as elsewhere).
`ExpectedRevision` in each returned root snapshot MUST equal the
actual persisted root revision, making the snapshots
authoritative/candidate-revision-bearing for reconciliation.

`persist` reload adapters (binding): narrow loader interfaces
(structurally satisfied by `*store.PGStore`) plus staged reload
factories returning `sim.ReloadFunc` for each family. SELECT/load
runs first into temporary Store-domain values with NO live
gameplay mutation during the load; `ReloadCandidate.Revision` is
the loaded `Character.ExpectedRevision` / `Item.ExpectedRevision`;
`ReloadCandidate.Apply` performs the caller's complete in-memory
replacement only AFTER `sim.ReconcileState` validates the
candidate revision. The staged candidate MUST own immutable
copies (reusing the exact deep-copy rules of
`NewCharacterSnapshotJob` / `NewItemSnapshotJob`: Vitals,
Advancement, Spells, Skills, Enchants, every location pointer
target, the optional pending struct + `CorpseID` target, the
optional protection struct) so a hostile/fake loader mutating
its buffers after return cannot alter what `Apply` receives. The
existing `persist.ReconcileSaver` is reused unchanged as the
Saver + `ReconcileState` bridge. No `DeathReconcileState`, no
multi-root reconciliation primitive, no automatic polling, no
 background reload worker — T5c3c3/T5c3d serialize the gameplay
participants while performing all required per-aggregate
reconciliation.

Corpse-race boundary (binding): a recovered non-nil
`Pending.CorpseID` is a point-in-time snapshot; the corpse may
expire immediately afterward. Recovery never locks or pins the
corpse. Future Portal execution stays authoritative via the
existing Store transaction (corpse mismatch / NULL, portal
already used, no pending death).

#### 9.5.1c M5 critical death persistence adapters (T5c2b, frozen v0.3.41)

T5c2b is the `internal/persist` composition layer between
`sim.Saver.WriteCriticalSet` (§8.3.17, §9.5.1a) and the
already-frozen Store transactions `Store.CommitDeathEntry` /
`Store.CommitPortalOfLife` / `Store.CommitDeathPenalties`
(§9.5.8a, §9.5.10a, §9.5.11a). Dependency direction is binding:
`sim` imports neither `store` nor `persist`; `store` imports
neither `sim` nor `persist`; `persist` imports `sim` + `store`
with NO `pgx`/generated-sqlc import in production code. Store
transactions remain completely unchanged, and no new migration,
query, generated code, Store method, or `sim` production change
is required.

Participant roots (binding). DeathEntry participants are
EXACTLY the character root `{AggregateCharacter, Character.ID}`
plus one item root `{AggregateItem, item.Snapshot.ID}` for EVERY
`DeathEntryRequest.Items` element — no other participant
exists. `corpse` is not a CAS root, `pending_deaths` is
character child state, `item_pk_protections` is item child
state, and `kills` is audit/history, so none of them is a
separate Saver root. Zero death items is valid (character-only
participant set). Duplicate item IDs naturally produce duplicate
Saver keys and MUST fail BEFORE Store invocation through the
existing critical-set validation. Portal-of-Life and
DeathPenalties each use EXACTLY ONE participant,
`{AggregateCharacter, Character.ID}`, but MUST still use
`WriteCriticalSet` (not ordinary `WriteThrough`) so the
conservative post-callback ambiguity rule applies uniformly.

Execution-time revisions (binding): the caller-supplied Store
request may carry ANY value (including stale/hostile) in
`Character.ExpectedRevision` / item `Snapshot.ExpectedRevision`;
those values are NOT authoritative. Only inside the
`WriteCriticalSet` callback, after all participant gates are
owned, the adapter copies the execution-time Saver revisions
into the Store request (`Character.ExpectedRevision` from the
matching character key, each item `Snapshot.ExpectedRevision`
from its matching item key). Revisions are never captured
before Saver gate ownership, never incremented locally, and
never taken from the input request. No positional assumption
beyond key identity is made between request item order, Saver
order, and Store `ItemRevisions` order.

Immutable request capture (binding): before entering
`WriteCriticalSet` the adapter freezes the complete request
content reusing the exact existing copy rules
(`freezeCharacterSnapshot`, `freezeItemSnapshot`); DeathEntry
additionally deep-copies the `Items` slice, each
`DeathEntryItem`, and the optional `Killer` value, while Portal
and DeathPenalties freeze their complete `CharacterSnapshot`.
The caller's request/slices/pointers MUST NOT be mutated or
reordered, and post-capture caller mutation must not alter the
Store request executed after Saver gate waits. No second
divergent Character/Item clone policy exists.

Error mapping (binding): inside each critical callback,
`store.ErrStaleRevision` MUST pass through the existing
`mapStale` before being returned to Saver, so the public
adapter error is discoverable with ALL of
`store.ErrStaleRevision`, `sim.ErrSnapshotStale`, and
`sim.ErrSaverReconcileRequired` (all participants
reconcile-blocked, known revisions unchanged). The adapter
itself performs NO retry and NO reconciliation.
Operation-specific Store causes (`ErrDeathAlreadyPending`,
`ErrInvalidDeathEntry`, `ErrNoPendingDeath`,
`ErrPortalCorpseMismatch`, `ErrPortalAlreadyUsed`,
`ErrInvalidPortalOfLife`, `ErrPendingDeathCostMismatch`,
`ErrInvalidDeathPenalties`, context/connection/constraint
errors) MUST remain discoverable unchanged; because the Store
callback WAS invoked, `ErrSaverReconcileRequired` is also
discoverable, but such errors MUST NOT become
`sim.ErrSnapshotStale` (no adapter-level special-casing of
"known rollback" errors — T5c1 owns the one generic
conservative rule). If `WriteCriticalSet` rejects BEFORE Store
callback invocation (invalid key, duplicate key, untracked
aggregate, already-blocked participant, pre-callback
cancellation, revision/generation preflight), Store MUST NOT be
called, no operation result is fabricated, and no new blanket
reconciliation is added beyond what Saver reports.

Result mapping and visibility fence (binding): on Store
success the critical callback converts ONLY root revisions
into the Saver callback result (character key ->
`CharacterRevision`; each item key -> its `ItemRevision` by
exact durable key/ID identity; `CorpseID` is NOT a Saver
revision and is NOT a participant). `WriteCriticalSet`
performs the final authoritative exact-set and `expected+1`
verification, so a Store success with a missing/extra/
duplicate/wrong revision MUST surface as
`ErrSaverRevisionInvariant` + `ErrSaverReconcileRequired` with
no partial Saver acceptance. The public adapter MUST NOT
expose ANY Store success result (e.g. `DeathEntryResult.
CorpseID`, `PortalOfLifeResult.EffectiveCost`) until
`Saver.WriteCriticalSet` itself returns success: on ANY
`WriteCriticalSet` error the adapter returns the ZERO Store
operation result plus the error, even if the Store callback
had already returned a nonzero success value. After
`WriteCriticalSet` success the adapter returns the original
successful Store result verbatim (never a second result
synthesized from Saver metadata).

Recovery contract (binding): T5c2b MUST NOT call any loader or
`ReconcileSaver` automatically and MUST NOT retry; on
 `ErrSaverReconcileRequired` the adapter returns and T5c3c3/T5c3d
reconcile every affected root via T5c2a (character + every
participating item for DeathEntry; character only for
Portal/Penalties) before continuing. If a real Store
transaction COMMITTED but its acknowledgement was lost, the
adapter returns zero result with the lost-ack cause plus
`ErrSaverReconcileRequired` (known revisions old, all
participants blocked); T5c2a recovery then reveals the
authoritative materialized state (DeathEntry: new character
revision, pending death, corpse association, new
item revisions/locations, PK protection; Portal:
`portal_used=true` with lowered cost; Penalties: post-penalty
snapshot with pending absent). T5c2b never blindly replays the
mutation to discover commit state.

Public seam (binding), conceptually:

```go
type DeathPersistenceStore interface {
    CommitDeathEntry(context.Context, store.DeathEntryRequest) (store.DeathEntryResult, error)
    CommitPortalOfLife(context.Context, store.PortalOfLifeRequest) (store.PortalOfLifeResult, error)
    CommitDeathPenalties(context.Context, store.DeathPenaltiesRequest) (store.DeathPenaltiesResult, error)
}
// var _ DeathPersistenceStore = (*store.PGStore)(nil)
```

Public persist operations execute the corresponding Store
operation through `sim.Saver.WriteCriticalSet` and own the
Store↔Saver mapping; raw `sim.CriticalSetWrite` is NOT
 exposed to T5c3c1/T5c3c2/T5c3c3/T5c3d.

#### 9.5.1d M5 async death runtime ownership split (T5c3a–T5c3d, frozen v0.3.43)

The former single T5c3 combined several ownership layers that
cannot safely be implemented as one synchronous sim task: the sim
entity carries `EntityID` + player vitals/runtime metadata but no
durable `CharacterID`; gateway world entry stages a generic sim
entity while `AddPlayerEntity` is owner-local only with no
`CharacterID`; the owner ingress union carries typed add/remove/
move commands only (deliberately no arbitrary closure command);
the sim owner is the single mutable-world writer and MUST NOT
block on PostgreSQL/persistence/recovery; `internal/persist`
already imports `internal/sim` + `internal/store`, so `sim ->
persist` would create an import cycle and is forbidden. T5c2a/
T5c2b therefore cannot be called synchronously from
`Engine.Step` / `PlayerLoseHealth` / another sim-owner operation.

T5c3a — player runtime identity + typed owner ingress
(`internal/sim` only; depends on T5a + T4b2 for the value
domains it composes, on no Store/persist/gateway/proto work).
Binding API, conceptually:

```go
type CharacterID int64

const InvalidCharacterID CharacterID = 0
```

`CharacterID > 0` for every player entity; `CharacterID == 0`
for generic/non-player entities. It is NOT `EntityID`, NOT
`session.ID`, NOT `accountID`, NOT `NetEntityID`; none of those
domains is overloaded. Stable `errors.Is` errors
`ErrInvalidCharacterID` and `ErrCharacterAlreadyActive`.
The SAME mutable entity object carries `EntityID`,
`CharacterID`, player vitals/runtime metadata, and the
ownership generation (no second copied player-state object).
Immutable `EntitySnapshot` gains `CharacterID CharacterID`
(generic: `IsPlayer == false`, `CharacterID == 0`; player:
`IsPlayer == true`, `CharacterID > 0`); snapshot mutation never
aliases live state. The registry maintains the explicit
identity index `CharacterID -> EntityID` for live player
entities with the invariant that a `CharacterID` maps to at
most ONE live entity, where "live" includes `RESIDENT` and
`MIGRATING`; the index is lifecycle/identity metadata only
(not Presence, session binding, `NetEntityID` mapping, or
persistent storage).

```go
AddPlayerEntity(
    characterID CharacterID,
    pos world.Vec3,
    vitals PlayerVitals,
    runtimeInputs PlayerVitalsRuntimeInputs,
) (EntitySnapshot, error)
```

No `Store`/gateway type may appear. All existing T4b behavior
is preserved (`PlayerVitals.Validate`,
`PlayerVitalsRuntimeInputs.Validate`, normal position
validation, `VolumeFlagsAt` sampling, T4b2 runtime
initialization, no caller aliasing). New rules: invalid
`CharacterID` -> zero mutation; duplicate live `CharacterID`
-> `ErrCharacterAlreadyActive` with zero mutation; failed
validation -> no `EntityID` consumed; failed duplicate check
-> no `EntityID` consumed; failed position add -> no identity
binding left behind; successful add -> identity index + entity
state installed consistently. No `EntityID` is reserved or
consumed on a rejected duplicate.

```go
AttachPlayerVitals(
    entityID EntityID,
    characterID CharacterID,
    vitals PlayerVitals,
    runtimeInputs PlayerVitalsRuntimeInputs,
) error
```

Preserved: unknown entity -> `ErrEntityNotFound`;
already-player -> `ErrEntityAlreadyPlayer`; migrating entity
-> the existing handoff error; invalid vitals/inputs -> zero
mutation. Added: invalid `CharacterID` -> zero mutation;
`CharacterID` already bound to another live entity ->
`ErrCharacterAlreadyActive` with zero mutation. Success
installs classification + `CharacterID` + vitals/runtime
state + the identity index atomically from the owner's
perspective. `RemoveEntity` removes the `CharacterID` index
entry for a player whether `RESIDENT` or `MIGRATING`; after
successful removal the same `CharacterID` may be
attached/added again but receives a fresh `EntityID`
(`EntityID`s remain never-reused); unknown removal disturbs
no identity mapping. Existing movement cell handoff preserves
`CharacterID`, `EntityID`, player classification, vitals,
runtime metadata, and the identity-index association with no
remove/re-add and no `CharacterID` rebind; the migrating
entity is still the live entity for duplicate detection, and
handoff gameplay semantics do not change merely for this
identity field.

```go
EnqueueAddPlayerEntity(
    ctx context.Context,
    characterID CharacterID,
    pos world.Vec3,
    vitals PlayerVitals,
    runtimeInputs PlayerVitalsRuntimeInputs,
) (EntitySnapshot, error)
```

A NEW private typed ingress command using the SAME bounded
mailbox and admission rules as the existing ingress: no
arbitrary closure command, no second mailbox, no
goroutine-per-command; the owner invokes the normal
`AddPlayerEntity` path; buffered result channel capacity 1;
an admitted command remains authoritative even if caller
context is cancelled afterward, matching existing ingress
semantics. Pre-admission: cancelled context -> context error
with zero publication/mutation; engine not running ->
`ErrEngineNotRunning`; full mailbox -> `ErrSimIngressFull`.
No gateway wiring yet. Existing `EnqueueAddEntity` stays
available for generic entities. Inspection exposes
`CharacterID` at minimum through `EntitySnapshot`; no
concurrent public map-reading API bypassing the sim owner is
added, and no session/account/Presence/`NetEntityID` lookup
is added.

T5c3a owns no death state, zero-HP handling,
relocation/teleport, persistence, recovery, Saver calls,
Store types, gateway world-entry wiring, or protocol. It
accepts already-resolved `CharacterID`, `world.Vec3`,
`PlayerVitals`, `PlayerVitalsRuntimeInputs`, and performs no
PG lookup, no character Service lookup, no pending-death
recovery, and no stat/content resolution. `T5c3a` does NOT
widen `DeathCharacterRecoverySnapshot` and does NOT modify
`character.Descriptor`. Future T5c4 composes gateway/
world-entry with the typed player-add API and whatever
already-authoritative loading/resolution seam is required.
T5c3a creates no new package.

T5c3b — death-safe relocation + runtime quiesce/
reinitialization (`internal/sim`; depends on T5c3a + T5a +
T4b2). Owns the owner-local primitives required by death
transitions: resolved placement acceptance as `world.Vec3`
input, no hard-coded Underworld/newbie-home coordinates,
atomic explicit same-/cross-cell relocation under the
existing ownership-generation rules, movement quiescence,
rest/health/mana deadline cancellation for death,
deterministic runtime reinitialization after accepted
post-death state, and death-specific state-transition
primitives. No PG/persist/store/gateway/proto work. The
exact T5c3b API is frozen in §9.5.1e below.

T5c3c — immediate-death async persistence/reconciliation
state machine (`internal/sim` + `internal/persist`; depends
on T5c3a + T5c3b + T5a + T5c2a + T5c2b). Owns immediate
REAL-death orchestration per §9.5.1. `internal/persist` may
execute blocking T5c2a/T5c2b work off-owner, but it MUST NOT
mutate sim entities directly: the final apply/transition
occurs only after a typed completion reaches the sim owner.
No gateway/protocol work.

T5c3d — pending-death / Portal / Underworld-exit async
lifecycle (`internal/sim` + `internal/persist`; depends on
T5c3c + T5b2a + T5b2b + T5c2a + T5c2b). Owns the
already-durable second phase per §9.5.1.

Future off-owner execution rule (binding on T5c3c/T5c3d):
the implementation MUST use bounded typed
request/completion paths and MUST NOT introduce arbitrary
closure ingress, unbounded goroutine-per-death spawning, PG
work inside `Engine.Step`, a Store import in sim, a persist
import in sim, entity mutation from persist worker
goroutines, transaction retries inside sim, or blind replay
after commit ambiguity. `internal/persist` is the natural
existing composition direction because it already imports
`sim` + `store`. The exact bounded worker/request shapes
belong to T5c3c's own spec freeze before implementation.

#### 9.5.1e M5 death-safe runtime transition primitives (T5c3b, frozen v0.3.44)

T5c3b is `internal/sim` only. It MUST NOT import `store`,
`persist`, pgx, sqlc output, `gateway`, `session`, or `proto`.
No blocking work, no goroutines, no persistence, no wire
 behavior. It adds owner-local primitives that T5c3c1/T5c3c3/T5c3d later
 compose. Exact Go names may differ slightly where repository
naming strongly suggests another form, but there MUST be two
distinct concepts: (1) quiesce while the async death operation
is outstanding, (2) install already-accepted authoritative
post-death state. Neither operation touches persistence.

```go
PlayerQuiesceForDeath(
    id EntityID,
) error

PlayerInstallPostDeathState(
    id EntityID,
    placement world.Vec3,
    vitals PlayerVitals,
    runtimeInputs PlayerVitalsRuntimeInputs,
) (EntitySnapshot, error)
```

`PlayerQuiesceForDeath` is owner-local only. Resolution:
unknown `EntityID` -> `ErrEntityNotFound`; generic entity ->
`ErrEntityNotPlayer`; `MIGRATING` entity -> the existing
`ErrCellHandoffRequired`; resident player -> success. All
failures are zero mutation. Successful quiesce performs only
ephemeral runtime mutation: `activeHeldDirs = 0`,
`activeRun = false`, `speed = 0`, the pending move discarded
(`hasPending = false`, `pending` zero value);
`healthArmed/manaArmed/restArmed = false` with all due fields
canonical zero; `actedSinceEntry = false`. It PRESERVES `yaw`,
`hasAccepted`/`lastAcceptedSeq`, `hasProcessed`/
`lastProcessedSeq` (old pre-death input sequences MUST NOT
become valid again after respawn), `EntityID`, `CharacterID`,
position, cell, ownership generation, current `PlayerVitals`,
current `PlayerVitalsRuntimeInputs`, the stomach anchor,
position history, and the recent OpID dedupe cache. It does
NOT move the entity, change vitals/inputs/`CharacterID`/
generation, clear sequence anchors/history/recent OpIDs, or
emit `PlayerVitalsObserver`. Calling quiesce twice on an
otherwise unchanged resident player MAY be an exact idempotent
no-op after the first call. Quiescence is a primitive, NOT the
long-lived lifecycle gate: it introduces no `PlayerLifeState`,
no dead/persisting enums, no permanent movement rejection, and
 no async-operation ownership. T5c3c1 owns the state machine
that prevents new gameplay from resuming while persistence is
outstanding.

`PlayerInstallPostDeathState` receives ALREADY RESOLVED
values: `placement`, `PlayerVitals`,
`PlayerVitalsRuntimeInputs`. It performs no world-content
lookup, no newbie/Underworld decision, no T5a calculation, no
 persistence check, and no Store call. Binding caller contract:
 T5c3c1/T5c3c3/T5c3d may call this only after the supplied state has
become authoritative via successful critical persistence OR
authoritative materialized-state reconciliation. T5c3b itself
cannot verify PostgreSQL acceptance.

Before ANY mutation it validates: `placement` is valid
`world.CellForPosition` input; `vitals.Validate()`;
`runtimeInputs.Validate()`; entity exists; entity is a
player; entity is `RESIDENT`, not `MIGRATING`. The
destination cell is determined before mutation. Any
validation/resolution error leaves bit-identical entity
position/cell/generation, movement state, vitals, runtime
metadata, history, `CharacterID` binding, and recent OpIDs:
no partial install is allowed.

The placement is a trusted resolved explicit remap, NOT
ordinary movement: no walk/run integration, no path through
intermediate positions, no `SolidAt` movement-collision
validation, no coordinate clamp/snap — only normal
world-position validity applies. Destination `VolumeFlags`
MUST be re-sampled with the existing
`CollisionWorld.VolumeFlagsAt(placement)` after successful
relocation. Same-cell placement changes position directly
with ownership generation unchanged (same `EntityID`, same
`CharacterID`). Cross-cell placement reuses the EXISTING
ownership machinery — conceptually `beginHandoff` +
`commitHandoff`, or one narrow shared helper built from
them: same entity object, same `EntityID`, same
`CharacterID`, generation exactly +1, destination resident
at completion, no remove/re-add, no identity-index churn, no
duplicate entity. If handoff cannot begin (including
ownership-generation exhaustion): error with zero install
mutation. If local commit unexpectedly fails after begin:
`abortHandoff`, restore exact source ownership/position,
return error, install no vitals/runtime/history. No second
ownership-transfer implementation may be invented.

A death remap is NOT entity recreation. Successful install
preserves `EntityID`, `CharacterID`, the recent cross-cell
OpID dedupe cache, `yaw`, `hasAccepted`/`lastAcceptedSeq`,
and `hasProcessed`/`lastProcessedSeq` (retries of pre-death
movement/cross-cell operations must not become fresh merely
because the player died); only current movement control is
cleared.

A successful death/respawn placement is a discontinuous
authoritative remap and MUST invalidate pre-death rewind
history: on SUCCESSFUL install the entity's retained
position-history ring is cleared, preserving its allocated
capacity, with NO synthesized out-of-`Step` sample, so
`History(id)` is empty immediately after install (even for
same-cell placement). The NEXT normal `Engine.Step` appends
the first destination-side sample under the existing §5.2.6
tick-end rule. Quiesce alone does NOT clear history.

After relocation succeeds, the supplied validated
`PlayerVitals` installs as the authoritative live value:
the complete supplied value, no ordinary mutation helpers,
no T5a rerun, no deltas against the old HP=0 state.
`PlayerInstallPostDeathState` does NOT fire
`PlayerVitalsObserver` — the supplied state was already
accepted by the critical death persistence/recovery path,
and re-emitting it through the ordinary dirty/event seam
could schedule a redundant second persistence write. T5c4
owns wire presentation of the death/respawn transition. No
other existing owner-local vitals mutation semantics change.

After relocation + vitals installation, the ephemeral
runtime rebuilds from a clean state at the current Engine
tick: `runtimeInputs` = supplied value,
`actedSinceEntry = false`, health/mana slots cleared first
(`healthArmed/manaArmed = false`, dues 0),
`restArmed = false`, `restDue = 0`, `stomachAnchorTick` =
current tick. Then the existing T4b2 creation semantics
apply FROM THE CURRENT TICK: health arms iff
`HP != MaxHP && HP > 0` using the current supplied runtime
inputs; mana arms iff `Mana != MaxMana` using the current
supplied runtime inputs; rest REMAINS ABSENT — never
auto-armed. Old health/mana due ticks are never retained.
Source fidelity (`meridian59.md` §9.5): Meridian death calls
`NewVigor`, but `NewVigor` only bounds `piVigor` to
1..`viMax_vigor` and redraws Vigor — it does NOT start a
rest timer. The T5a post-death Vigor value is already
source-resolved and `Validate`-clean; do NOT call
`PlayerStartResting`. A shared internal runtime-reset
helper between fresh player attach and post-death
reinitialization is allowed only while preserving every
existing T4b2 behavior.

After successful `PlayerInstallPostDeathState`, observable
state MUST be internally coherent in the same owner turn:
new position/cell, new `VolumeFlags`, new complete vitals,
new runtime inputs, fresh health/mana deadlines where
applicable, rest off, `actedSinceEntry` false, stomach
anchored now, movement stopped, history empty, identity
preserved. No intermediate public state exists where only
relocation or only vitals installed; the single-owner model
is the atomicity boundary.

v0.3.45 note: T5c3c1 (new §9.5.1f) composes these two primitives
into an owner-local lifecycle gate with attempt correlation. T5c3c1
does NOT construct `store.DeathEntryRequest`, performs no
Store/persist call, and defers the complete immutable
persistence-content capture to T5c3c2 (see §9.5.1f). `meridian59.md`
is untouched by that split.

#### 9.5.1f M5 immediate-death lifecycle split (T5c3c1–T5c3c3, frozen v0.3.45)

The former single T5c3c combined three different correctness
boundaries that are not safely implementable as one patch:
owner-local player lifecycle/gating/correlation; capture of the
COMPLETE immutable death persistence content and mapping of
sim-domain state to Store-domain requests; bounded off-owner
`CommitDeathEntry`/recovery execution with typed completion back to
the sim owner. It is therefore split into T5c3c1+T5c3c2+T5c3c3.
This section refines (and, where it names T5c3c, supersedes) the
T5c3c paragraph of §9.5.1d; §9.5.1d stays otherwise frozen.

Verified repository facts motivating the split: the live sim player
owns `EntityID`, `CharacterID`, `PlayerVitals`,
`PlayerVitalsRuntimeInputs`, and movement/runtime metadata, but NOT
the full Store `CharacterSnapshot` or complete item aggregate
state; `persist.CommitDeathEntry` requires a COMPLETE
`store.CharacterSnapshot` plus zero or more complete
`store.ItemSnapshot` values; the Saver may hold newer unsaved
in-memory snapshots. An off-owner worker therefore MUST NOT simply
reload an older PG `CharacterSnapshot` and treat it as the complete
current gameplay state. The authoritative complete death capture
boundary is frozen separately in T5c3c2. A second missing boundary:
`PlayerQuiesceForDeath` is deliberately only a primitive — after
quiesce, `SubmitMove` and the ordinary `Player*` mutation APIs can
be invoked again because no long-lived death lifecycle gate
exists. T5c3c1 fixes ONLY that second problem.

T5c3c1 — immediate-death lifecycle gate + attempt correlation
(`internal/sim` only; depends on T5c3a + T5c3b). Owns the explicit
player life-state gate, one correlated immediate-death persistence
attempt at a time, the owner-local begin-death transition, the
correlated owner-local post-death completion/install wrapper,
mutation/input rejection while death is in progress or awaiting
respawn, and retry-safe duplicate completion handling. It does NOT
own T5a immediate plan composition, double-death time calculation,
complete durable Character/Item capture, Store-domain types, the
Saver, `CommitDeathEntry`, PG, workers/goroutines, completion
ingress, zero-HP automatic dispatch, or gateway/protocol.

Player life states (sim-domain lifecycle enum, conceptually):

```go
type PlayerLifeState uint8

const (
    PlayerLifeAlive PlayerLifeState = iota
    PlayerLifeDeathPersisting
    PlayerLifeAwaitingRespawn
)
```

Exact Go names may differ slightly. Binding meanings: `Alive` is
normal gameplay (mutations/input accepted); `DeathPersisting`
means a real death has been owner-accepted for async persistence —
the entity is quiesced and critical persistence/recovery has not
yet been accepted back by the owner; `AwaitingRespawn` means
authoritative post-death placement/vitals have been installed but
the transport/gameplay respawn-release phase has not yet
completed. `C->S 120 respawn_ack` semantics remain T5c4: T5c3c1
MUST NOT add a transition out of `AwaitingRespawn`, and provides
no `PlayerConfirmRespawn`/`PlayerBecomeAliveAgain`/`UnderworldEnter`/
opcode-120 handler. T5c3d may later add an Underworld-specific life
state if needed. Generic entities do not participate in this state
machine. The enum is ephemeral: never persisted, never sent on the
wire.

Initial state: every successfully created/attached player starts
`PlayerLifeAlive`. Generic entities have no meaningful player life
state. Character handoff preserves life state because the SAME
entity object moves. Removal discards it with the entity.

Stable errors (naming may follow repository convention; match via
`errors.Is`):

```go
ErrPlayerNotAlive
ErrPlayerNotDead
ErrDeathAttemptMismatch
ErrDeathAttemptExhausted
```

`ErrPlayerNotAlive`: an ordinary gameplay mutation/input targeted a
player whose state is `DeathPersisting` or `AwaitingRespawn`.
`ErrPlayerNotDead`: begin-death was requested while authoritative
HP != 0. `ErrDeathAttemptMismatch`: a completion token does not
match the entity's current character/epoch/state.
`ErrDeathAttemptExhausted`: the attempt epoch cannot advance
without wrapping. The existing `ErrEntityNotPlayer`,
`ErrEntityNotFound`, and `ErrCellHandoffRequired` are NOT
overloaded for these conditions.

Attempt correlation token (plain immutable value, conceptually):

```go
type DeathAttemptToken struct {
    EntityID    EntityID
    CharacterID CharacterID
    Epoch       uint64
}
```

Rules: `EntityID != 0`, `CharacterID > 0`, `Epoch > 0`. The epoch
is ephemeral, per entity, never persisted, never sent on the wire.
It is NOT an `OpID`, `NetEntityID`, Store revision, or session ID.
Each successfully begun real-death persistence attempt increments
the entity's epoch exactly once. No wrap: `MaxUint64` yields
`ErrDeathAttemptExhausted` with zero mutation. The token exists
solely so a late/duplicate off-owner completion can never apply to
the wrong death attempt.

Raw-vs-active player resolution: the current `resolvePlayer`
behavior is split into the resident player regardless of
`PlayerLifeState` (conceptually `resolvePlayerAnyLife`) and the
ordinary gameplay-mutable `Alive` player (conceptually
`resolveActivePlayer`); exact private names may differ. Binding:
T5c3b lifecycle primitives may resolve the resident player
regardless of life state; ordinary `Player*` gameplay mutation APIs
require `PlayerLifeAlive`. `PlayerVitalsOf`,
`PlayerVitalsRuntimeOf`, `Entity`, and `History` inspection stays
allowed while a player is locked.

Begin-death owner transition (conceptually
`PlayerBeginDeathPersistence(id EntityID) (DeathAttemptToken,
error)`; NOT the T5a planner or zero-HP automatic dispatch).
Preconditions, in this order: entity exists; entity is a RESIDENT
player; life state == `Alive`; `vitals.HP == 0`; death epoch can
increment. Failure is zero mutation. `MIGRATING` uses the existing
`ErrCellHandoffRequired`; non-`Alive` uses `ErrPlayerNotAlive`;
HP != 0 uses `ErrPlayerNotDead`. On success, in the SAME owner
turn: invoke the existing `PlayerQuiesceForDeath` semantics,
increment the death epoch exactly once, set life state =
`DeathPersisting`, and return the exact token. The successful
transition preserves every T5c3b quiesce invariant. No persistence
call, no goroutine, no sink invocation, no T5a planner, no wall
clock.

Ordinary gameplay gate: while a player is `DeathPersisting` or
`AwaitingRespawn`, ordinary player gameplay mutation/input is
rejected before mutation with `ErrPlayerNotAlive`. At minimum this
applies to `SubmitMove`/`EnqueueMove`, `SetPosition` when the
target is a player, all ordinary owner-local `PlayerVitals`
mutation families, `PlayerSetVitalsRuntimeInputs`,
`PlayerStartResting`, and `PlayerStopResting`. Inspection stays
allowed; `RemoveEntity` stays allowed; generic entities remain
unchanged. The future internal post-death install is NOT an
ordinary gameplay mutation and uses the lifecycle-specific
raw-player path. Validation ordering for locked players: once the
player is resolved as locked, reject before consuming a new
movement `InputSeq` or mutating any gameplay state; sequence
anchors are neither cleared nor advanced on rejected input.

Step behavior while `DeathPersisting`: `PlayerBeginDeathPersistence`
has already canceled health, mana, rest, and movement controls, so
a `DeathPersisting` player MUST remain quiescent across normal
`Step()` calls — no translation, no newly-created vitals deadlines,
no vitals mutation. Normal tick-end history sampling MAY continue
at the unchanged position; T5c3b resets history when authoritative
post-death placement installs. No second timer system is created.

`AwaitingRespawn` runtime behavior: after authoritative post-death
installation, T5c3b intentionally creates new Health/Mana
deadlines. `AwaitingRespawn` therefore blocks external ordinary
gameplay input/mutation, but the existing internal deterministic
health/mana runtime MAY continue. Rest remains absent unless a
future valid gameplay transition starts it after respawn release.
T4b2 internal deadline processing is NOT suppressed merely because
the state is `AwaitingRespawn`. Movement stays stopped because
current controls are clear and new `SubmitMove` is rejected.

Correlated authoritative completion wrapper (conceptually
`PlayerAcceptPostDeathState(token DeathAttemptToken, placement
world.Vec3, vitals PlayerVitals, runtimeInputs
PlayerVitalsRuntimeInputs) (EntitySnapshot,
DeathCompletionDisposition, error)` with `DeathCompletionApplied` /
`DeathCompletionDuplicate`; exact naming may differ). This wrapper
is the future T5c3c3 typed-completion target. It MUST NOT perform
persistence. Validation: the entity named by the token exists, is a
player, `token.CharacterID` matches the live `CharacterID`, and
`token.Epoch` matches the current death epoch. First valid
completion requires life state == `DeathPersisting`, then calls the
EXISTING `PlayerInstallPostDeathState`: on success life state ->
`AwaitingRespawn` with the installed `EntitySnapshot` and
`DeathCompletionApplied`; on install failure life state REMAINS
`DeathPersisting`, the attempt token REMAINS current/valid, the
entity remains in the T5c3b guaranteed rollback/quiesced state, and
the install error returns (never a silent transition back to
`Alive`). Duplicate completion — same `EntityID`, same
`CharacterID`, same epoch, life state == `AwaitingRespawn` — is a
retry/redelivery of the already-applied attempt: return
`DeathCompletionDuplicate` with the current `EntitySnapshot` and
nil error with ABSOLUTELY ZERO mutation (no relocate, no history
reset, no stomach re-anchor, no health/mana deadline restart, no
generation change, no second observer event). Stale/mismatched
completion (wrong `CharacterID`, wrong epoch, or incompatible
state) yields `ErrDeathAttemptMismatch` with zero mutation.

Removal / ABA rule: `EntityID`s are never reused. If a player is
removed while `DeathPersisting`, the entity and its death epoch
disappear normally and the `CharacterID` binding is freed per
T5c3a. A later new entity for the same `CharacterID` gets a fresh
`EntityID`. A late completion carrying the OLD token MUST NOT
affect the new entity: it returns `ErrEntityNotFound` for the old
`EntityID`. No `CharacterID`-only fallback lookup is allowed for
completion application.

No respawn release yet: T5c3c1 deliberately provides NO
respawn-release transition. A successfully completed real death
remains `PlayerLifeAwaitingRespawn`. T5c4/T5c3d own the later
route-specific release semantics.

Complete-state persistence gap — frozen, NOT solved: T5c3c1 does
NOT construct `store.DeathEntryRequest`. The repository holds live
sim state (`CharacterID` + `PlayerVitals` + ephemeral runtime)
while the persist death transaction requires the complete
`CharacterSnapshot` + complete participating `ItemSnapshot`s.
T5c3c2 MUST solve this by freezing a COMPLETE immutable
store-independent capture from authoritative current in-memory
gameplay state. Forbidden T5c3c2 shortcut: loading the old
materialized PG root and treating it as the current complete
gameplay snapshot when newer unsaved in-memory state may exist. The
solution is NOT implemented in T5c3c1.

T5c3c2 — complete immutable immediate-death capture +
Store-domain persistence mapping (depends on T5c3c1 + T5a + T5c2b).
Owns the still-missing complete immutable persistence-content
boundary: the complete current character aggregate content required
by death, the complete affected item aggregate content, mapping T5a
plans onto that captured content, and the sim-domain →
Store-domain mapping inside `internal/persist`. Binding
constraints: no `store` import in `sim`, no re-reading older PG
state while silently discarding newer in-memory state, no exposure
of raw sim `CriticalSetWrite`. The exact capture API is
deliberately deferred to T5c3c2's own pre-implementation
audit/spec freeze; it is NOT invented in T5c3c1.

T5c3c2 dependency note (v0.3.46): T5c3c2 consumes the corrected
five-effect `DeathAdvancementPlan` (§9.5.6), including
`CancelAdvancementTimer`, and MUST map `ResetGainFlags` onto the
durable `0x70` flag clear while `CancelAdvancementTimer == true`
yields durable advancement state with NO active advancement
deadline — without inventing durable kill-target state. Scope and
dependencies otherwise unchanged.

T5c3c3 — bounded off-owner death persistence/recovery + zero-HP
orchestration + typed owner completion (depends on T5c3c1 + T5c3c2
+ T5c2a + T5c2b). Owns bounded off-owner persistence execution (no
goroutine-per-death), `persist.CommitDeathEntry`, explicit T5c2a
recovery on stale/ambiguous results (no blind replay), typed
completion through sim owner ingress, zero-HP/T5a immediate-death
orchestration, and owner-only accepted/recovered final-state
installation. The exact bounded worker/request shapes deferred by
§9.5.1d's future off-owner execution rule belong to T5c3c3's own
spec freeze before implementation. No gateway/protocol.

v0.3.48 note: the paragraph above is refined — and, where it names
the single T5c3c3, superseded — by the T5c3c3a+T5c3c3b+T5c3c3c
split frozen in new §9.5.1h. §9.5.1f stays otherwise frozen.

#### 9.5.1g M5 complete immutable immediate-death capture + Store-domain mapping (T5c3c2, frozen v0.3.47)

T5c3c2 (depends on T5c3c1 + T5a + T5c2b; `internal/sim` capture +
`internal/persist` mapping) owns the complete immutable
store-independent sim-domain capture sufficient to build the
complete `store.DeathEntryRequest` without importing `store` into
`sim`, without re-reading older PG state over newer in-memory
state, and without exposing raw sim `CriticalSetWrite`. Exact Go
names may differ; semantics below are binding.

Verified repository fact (see §9.5.1f): the live player entity
owns `CharacterID`, `world.Vec3` position, `PlayerVitals`,
ephemeral vitals runtime, and death lifecycle state, but NOT the
rest of the complete mutable character/item content required by
`store.DeathEntryRequest`. PostgreSQL remains recovery authority
but is NOT the source from which the live death snapshot is
reconstructed: loading old PG character/item state at death time
and treating it as current gameplay state is FORBIDDEN (newer
unsaved authoritative in-memory state may exist).

Complete sim-domain durable shadow (store-independent; exact Go
names may differ, semantics MUST NOT):

```go
type PlayerAbilityState struct {
    ID          int32
    Ability     int16
    AtrophyFlag bool
}

type PlayerInventoryItemState struct {
    ID      int64
    ProtoID int32

    Qty      int32
    Hits     int32
    Enchants []byte

    Slot string
}

type PlayerDurableState struct {
    Karma       int32
    Advancement []byte
    Flags       int32

    Spells []PlayerAbilityState
    Skills []PlayerAbilityState

    Items []PlayerInventoryItemState
}
```

The shadow deliberately does NOT contain: `ExpectedRevision`,
Saver revision, `pending_deaths`, `item_pk_protections`, corpse
ID, session ID, `NetEntityID`, PG handles, or Store types.
Position and vitals are NOT duplicated inside it:
`entity.position` / `entity.vitals` remain authoritative, and
death capture combines those current live values with the
durable shadow in ONE owner turn. `ProtoID` is immutable item
identity metadata for later resolved death-policy/content
composition; it is NOT part of `store.ItemSnapshot` and the
persist mapper MUST NOT invent a mutable proto update.

Durable-state validation (before the state can become live): at
minimum, `Advancement` must be valid JSON with a top-level
object; spell IDs must be valid catalog IDs and unique in the
spell namespace; skill IDs must be valid catalog IDs and unique
in the skill namespace; `Ability` 1..99; inventory `ItemID > 0`
and unique; `ProtoID` in the existing catalog ID domain
1..65535; `Enchants` valid JSON; `Qty`/`Hits` use their existing
int32 domain with no new positivity rule. Do not sort
caller-owned slices silently: the player inventory slice order
is authoritative deterministic gameplay order supplied by
hydration and is preserved exactly. T5a opaque item keys derive
from capture order, NOT from durable `ItemID`: never establish
`DeathItemInput.Key == ItemID` as a contract.

Immutability / aliasing: every durable state accepted into the
entity MUST be deep-frozen — at minimum deep-copy `Advancement`
bytes, `Spells`/`Skills`/`Items` slices, and every item
`Enchants` byte slice. Inspection/capture returns independent
copies: caller mutation after installation or after inspection
MUST NOT mutate live sim state. The same entity object carries
this shadow across cell handoff; entity removal discards it
normally. No second global inventory map is introduced.

Additive full-state player installation: the existing minimal
`AddPlayerEntity(...)` stays behavior-compatible. A separate
owner-local full-state installation path (conceptually
`AddPlayerEntityWithDurableState(characterID, position, vitals,
runtimeInputs, durableState)`) validates and freezes the
complete durable state BEFORE ordinary player creation mutates
the registry or consumes an `EntityID`: an invalid durable
state creates no player and consumes no `EntityID`. Existing
minimal players may legitimately have no complete shadow;
such a player MUST fail death capture closed with a stable
error such as `ErrPlayerDurableStateMissing`. Do NOT retrofit
every old `AddPlayerEntity` call merely to hide this
distinction. A concurrent/gateway full-state add ingress is NOT
required in c3c2; T5c4 owns real world-entry/reconnect
hydration and may add/wire the appropriate typed ingress then.
No world-entry PG loader in this task: no blocking Store reads
into sim or into the death path; real materialized-state
hydration for world entry/reconnect is deferred to the later
integration task. Phase B adds NO SQL query, NO migration, NO
sqlc output, NO Store read API.

Advancement JSON contract: the durable field is JSONB
conceptually containing `adv_points`, `adv_timer_due`,
`gain_chance`, `school_casts`. Creation legitimately persists
`{}`. Frozen compatibility: missing `adv_points` => semantic 0;
missing `gain_chance` => semantic 0 (the pinned Meridian source
initializes `piAdvancement_points = 0`, `piGain_chance = 0`).
One sim-owned pure decoding helper usable by T5c3c3 later
obtains the two current inputs for `PlanDeathAdvancement`; T5c3c3
MUST NOT independently re-parse the same JSON contract. The
helper rejects malformed/non-object advancement JSON and
malformed selected numeric fields; unknown/unowned fields remain
opaque.

Advancement timer representation: absence of `adv_timer_due` ==
no active advancement deadline. Do NOT invent `0`, `null`,
`-1`, current tick, or Unix timestamp 0 as the cancellation
sentinel. For Normal death with `CancelAdvancementTimer == true`
the resulting advancement object MUST DELETE the
`adv_timer_due` key. For Cheap death, `Advancement` bytes are
preserved byte-for-byte (no re-marshalling merely for a Cheap
death).

Normal-death advancement mapping: apply the supplied validated
`DeathAdvancementPlan` to the captured durable state:
`adv_points = plan.PointsAfter`, `gain_chance =
plan.GainChanceAfter`; if `plan.ResetGainFlags`: `flags &=
^0x000070`; if `plan.ResetAtrophyFlags`: every
spell `AtrophyFlag = true` AND every skill `AtrophyFlag = true`;
if `plan.CancelAdvancementTimer`: delete `adv_timer_due`.
Preserve: `Karma`, all unrelated flags bits, ability values,
spell/skill membership, `school_casts`, every unknown
advancement JSON key. Source gain-reset mask remains
`PFLAG_DID_DAMAGE 0x000010` / `PFLAG_TOOK_DAMAGE 0x000020` /
`PFLAG_DODGED 0x000040` / combined `0x000070`.
`poKill_target` remains ephemeral; do NOT invent durable
kill-target state.

Cheap-death advancement mapping: cheap real death preserves
exactly advancement bytes, flags, spell `AtrophyFlag` values,
skill `AtrophyFlag` values, `Karma`, ability values. The T5a
plan has all reset/cancel booleans false. Avoided death is NOT a
death-entry capture and MUST be rejected by the real-death
builder.

Atomic owner-local begin + capture: a narrow owner-local helper
composing c3c1 rather than replacing it (conceptually
`PlayerBeginImmediateDeathCapture(id) ->
(DeathAttemptToken, ImmediateDeathBaseCapture, error)`).
Binding behavior: first verify the complete durable shadow
exists; snapshot/deep-freeze the current complete durable
shadow plus the current authoritative pre-remap death position
and current `PlayerVitals`; then invoke the existing
`PlayerBeginDeathPersistence` semantics in the same owner turn;
return the exact c3c1 `DeathAttemptToken` correlated with that
immutable base capture. The player must already have HP==0
(the existing begin transition owns that rule). Missing durable
state MUST fail before quiesce, deathEpoch increment, and
life-state transition. The helper performs NO zero-HP automatic
dispatch, NO disposition choice, NO double-death calculation, NO
Store call, NO goroutine. T5c3c3 later decides when to call it.
`PlayerBeginDeathPersistence` itself stays available and
behavior-compatible.

Base item keys: the base capture exposes the captured inventory
in its exact authoritative order and associates each element
with a unique opaque T5a key. The key may be based on the
capture index; it MUST NOT carry durable-ID semantics. Tests
MUST deliberately use `ItemID`s that do not equal the T5a keys.
T5c3c3 can later resolve `DropOnDeath` / `RoomAccepts` /
`SpecialItem` per captured item and feed those facts with the
opaque keys to the existing T5a `PlanDeathDrops`. No catalog
lookup belongs in the builder.

Complete real-death build input: a pure builder over one
immutable base capture and already-resolved T5a outputs.
Conceptually the input needs: `Base`,
`DeathDispositionPlan`, `CorpsePolicy`, `DeathDropPlan`,
`DeathAdvancementPlan`, resolved post-death `PlayerVitals`,
`PendingDeathPlan`, resolved post-death `world.Vec3` placement,
resolved Token item ID when `TokenDeath`, optional sim-domain
killer identity. Do not import Store into sim; do not run
persistence. The builder returns one complete immutable
sim-domain immediate-death capture sufficient for the persist
mapper and for later c3c3 owner installation after
persistence.

Real-death builder validation (reject impossible/inconsistent
composition before persistence mapping); at minimum:
disposition MUST be Cheap or Normal, never Avoided; post-death
vitals MUST `Validate()`; resolved placement MUST be a valid
world position; corpse policy MUST be the source-frozen player
corpse policy; `PendingDeathPlan` MUST be consistent with the
same disposition/corpse (newbie-home real death ->
`DeathPhaseNone`, every other real death ->
`DeathPhasePending`, pending cost/time/corpse data match);
`DeathAdvancementPlan` MUST correspond to the current captured
`adv_points`/`gain_chance` and disposition; `DeathDropPlan`
MUST correspond one-for-one, in order, to the base capture's
opaque item keys (no missing, extra, reordered, or duplicate
keys). Use the existing T5a pure functions to
validate/recompute where practical; do NOT duplicate formulas.

Normal drop mapping: for each T5a drop entry with `Drop ==
true`, produce one affected item mutation carrying the COMPLETE
existing mutable item root content (`ID`, `Qty`, `Hits`,
`Enchants`) and resulting semantic location (ground at the
captured pre-remap death position). The item is removed from
the resulting player inventory shadow. Generic normal-death
drop ordering preserves base inventory / T5a order; do NOT sort
by `ItemID` inside sim (T5c2b/Store already own deterministic
CAS ordering). PK protection metadata comes exclusively from
the T5a drop plan (`NeedsPKProtection`,
`PKProtectionDurationMs`); do not infer it again from killer
identity.

Token-death special relocation: `DeathDispositionPlan.TokenDeath`
is the existing pure classification signal. For a Token death:
caller supplies the already-resolved actual Token `ItemID`; the
`ItemID` MUST occur exactly once in the captured inventory; the
token becomes an affected item mutation; the token moves to
ground at the same pre-remap death position; PK protection
duration is exactly zero; the token is removed from resulting
player inventory. The generic Cheap drop entries remain
non-dropping. Do NOT turn Token relocation into a normal drop;
do NOT add PK protection merely because the killer is a player.
The post-death `PlayerVitals` supplied to this builder is
already caller-resolved and MUST already include any
source-faithful Token unuse/rest-threshold restoration; c3c2
does NOT rediscover the token's threshold effect. If
`TokenDeath == false`, a nonzero Token `ItemID` input is
invalid.

Special item / SoldierShield non-scope: do not invent Store
mutations for `specialItemLoss`,
`SoldierShieldDeathEffect`, `GuardianAngelMail`, or future
faction/guild/content hooks. Their existing T5a classification
remains intact. This task only maps the already-frozen durable
effects that `CommitDeathEntry` can currently represent:
complete character post-state, normal ground drops, Token
ground relocation, PK protection metadata, corpse/pending
metadata, optional kill audit identity.

Resulting player durable shadow: the complete sim-domain
capture MUST carry the resulting post-death
`PlayerDurableState`, not merely a Store request recipe —
that resulting state is what c3c3 can later install after
successful persistence. For Normal death it includes patched
`Advancement`, `0x70` gain flags cleared, all spell + skill
atrophy flags reset, affected dropped items removed from
inventory. For Cheap death: advancement/flags/atrophy state
preserved; only an actual Token relocation removes an inventory
item. Kept inventory item relative order remains unchanged. No
live entity mutation happens while building this value.

Optional killer — sim domain only: a small sim-domain killer
identity sufficient to map the existing Store contract
(character killer, mob killer, nil/environmental). Validate
identity domains. Do NOT import `store.DeathEntryKiller` into
sim; the persist mapper performs the mechanical translation.

`ProtoID` ownership: immutable identity/content metadata
present so later runtime policy resolution needs no blocking PG
lookup from the sim owner. NOT mutable death-entry aggregate
content: the persist mapper does NOT put `ProtoID` into
`store.ItemSnapshot`; death entry never changes proto. T5c2a's
mutable recovery snapshot also does not change proto. No new
proto mutation API is created.

Position persistence conversion (frozen inside
`internal/persist`): `millimeters = math.Round(meters * 1000)`
per axis, result type `int64`. Analogous to the existing wire
rounding rule but with an int64 Store domain. Reject `NaN`,
`+Inf`, `-Inf`, and rounded/scaled values outside signed int64.
No truncation, no clamp, no wrap. Use the SAME helper for the
captured death position, the post-death `Character` position,
and every affected ground item position.

Store-domain mapper (in `internal/persist`, conceptually
`MapImmediateDeathCapture(capture sim.ImmediateDeathCapture)
(store.DeathEntryRequest, error)`): does NOT call Store, Saver,
or recovery; maps the already-resolved sim capture to the
existing `store.DeathEntryRequest`. Character mapping: `ID` =
token `CharacterID`; `ExpectedRevision` = 0 placeholder;
`Karma` = resulting durable state; position = resolved
post-death placement converted to int64 mm; `Vitals` = JSON
encoding of resolved post-death `PlayerVitals`; `Advancement` =
deep copy of already-resolved advancement bytes; `Flags` =
resulting durable state; complete `Spells`, complete `Skills`.
The zero `ExpectedRevision` is intentional: T5c2b MUST remain
the only layer injecting the execution-time Saver revision.
Items mapping: one Store `DeathEntryItem` per affected item;
`ExpectedRevision` = 0 placeholder; `ID`/`Qty`/`Hits`/`Enchants`
= complete affected root content; `Location` = kind=1 ground;
`PosXYZ` = captured death position in mm; every
ownership/container/vault/slot reference nil;
`PKProtectionDuration` from the resolved item mutation. Do not
use the generated `CorpseID` as an item location. Request
metadata: `DeathPosXYZ` = captured death position in mm;
`EffectiveDeathCost` = validated entry death cost;
`DeathTimeSeconds` = corpse/death plan time; `CorpseLifetime` =
source corpse lifetime; `NewbieHomeRespawn` = disposition's
resolved newbie-home fact; `Killer` = mechanical sim -> Store
translation. Every mapper error returns the zero request.

Revision ownership — absolute: no sim-domain T5c3c2 type
carries a Store/Saver revision. Do NOT read revisions from
PostgreSQL; do NOT accept caller revisions into the capture; do
NOT derive `revision+1`; do NOT copy a descriptor revision into
`DeathEntryRequest`. The mapper's Store snapshots use zero
placeholders; existing T5c2b overwrites them inside
`Saver.WriteCriticalSet` from execution-time participant
revisions. This boundary is mandatory.

Immutable request boundary: the mapper must own its output
bytes/slices independently of the sim capture — mutating the
capture after mapping must not mutate the Store request. The
existing T5c2b freezer remains the final defensive freeze
before callback execution; do not remove or weaken it.

Double-death guard non-scope: T5a's two-second double-death
helper already exists; the live last-death timestamp/runtime
gate does not yet exist. Do NOT add it to `PlayerDurableState`;
do NOT persist it. T5c3c3 owns zero-HP orchestration and the
runtime double-death gate. No speculative `lastDeathSeconds`
database field belongs here.

Saver / recovery non-scope: T5c3c2 does NOT track Saver roots,
call `Saver.WriteCriticalSet`, call
`persist.CommitDeathEntry`, load T5c2a recovery state,
reconcile blocked roots, retry ambiguous commits, create worker
pools, or launch goroutines. T5c3c3 owns those operations.

Gateway / protocol non-scope: do not touch
`internal/gateway`, `internal/proto`, session state,
`Presence`, `NetEntityID`, opcode 120, opcode 214, opcode 215.
No wire behavior belongs here.

#### 9.5.1h M5 immediate-death async completion split (T5c3c3a–T5c3c3c, frozen v0.3.48)

The former single T5c3c3 combined three different correctness
boundaries that are not safely implementable as one patch:
owner-only authoritative immediate-death completion; bounded
off-owner `CommitDeathEntry` execution with materialized
recovery; zero-HP/T5a orchestration with the double-death gate
and safe bounded work submission. It is therefore split into
T5c3c3a+T5c3c3b+T5c3c3c. This section refines (and, where it
names T5c3c3, supersedes) the T5c3c3 paragraph of §9.5.1f;
§9.5.1f stays otherwise frozen. `meridian59.md` is untouched.

Verified repository facts motivating the split: the T5c3c2
`ImmediateDeathCapture` carries post-death `PlayerVitals`,
post-death world placement, the post-death `PlayerDurableState`,
affected-item persistence content, and the correlated
`DeathAttemptToken`; the T5c3c1 `PlayerAcceptPostDeathState`
installs placement, `PlayerVitals`, `PlayerVitalsRuntimeInputs`,
and the `AwaitingRespawn` lifecycle transition but does NOT
install the `PlayerDurableState` — so a durably committed
`CommitDeathEntry` (advancement changes, `0x70` gain-flag clear,
spell/skill atrophy reset, inventory item removals / ground
drops, Token relocation) could persist while the live entity
still retains its PRE-DEATH durable shadow. A second missing
boundary: `internal/sim` ingress carries only typed add,
add-player, remove, and move commands, so the persistence
worker has no legal way to return authoritative state to the
single sim owner. T5c3c3a fixes ONLY those two boundaries.

T5c3c3a — authoritative immediate-death owner completion +
typed completion ingress (`internal/sim` only; depends on T5c3b
+ T5c3c1 + T5c3c2). Owns one complete authoritative
immediate-death completion value, atomic owner-only
installation of placement, post-death vitals, runtime inputs,
and the post-death durable shadow, the existing
`DeathAttemptToken` correlation (Applied vs Duplicate), and
the typed bounded owner-ingress command for that completion.
It does NOT own `CommitDeathEntry`, the Saver, the Store, PG,
recovery, `ReconcileSaver`, worker queues, worker goroutines,
zero-HP automatic dispatch, T5a planning, double-death runtime
state, or gateway/protocol.

Authoritative completion value (store-independent sim-domain
value, exact Go name may differ, conceptually):

```go
type ImmediateDeathCompletion struct {
    Token         DeathAttemptToken
    Placement     world.Vec3
    Vitals        PlayerVitals
    RuntimeInputs PlayerVitalsRuntimeInputs
    Durable       PlayerDurableState
}
```

This value contains ONLY already-authoritative post-death live
state. It does NOT contain Store results, corpse IDs, revisions,
Saver metadata, `pending_deaths` rows, PK-protection rows, PG
handles, or errors. T5c3c3b later produces this value only after
either a successful critical persistence result OR
authoritative materialized-state reconciliation proving the
state that must be installed; c3c3a itself does not know which
route produced it.

Runtime-input ownership (binding): `PlayerVitalsRuntimeInputs`
are ephemeral and are NOT persisted. The completion carries the
already-resolved runtime-input snapshot that applies after
respawn relocation. T5c3c3a validates and installs those inputs
but does NOT resolve or recompute them; T5c3c3c later owns
obtaining/resolving the correct runtime inputs for the
immediate-death attempt, while T5c3b remains the owner of
runtime reset/re-arming semantics. Runtime inputs are never
added to PostgreSQL.

Owner-local authoritative completion operation (lifecycle-
specific, exact Go name may differ, conceptually):

```go
PlayerAcceptImmediateDeathCompletion(
    completion ImmediateDeathCompletion,
) (
    EntitySnapshot,
    DeathCompletionDisposition,
    error,
)
```

It is the canonical future c3c3b completion target. The
already-accepted lower-level `PlayerAcceptPostDeathState`
(T5c3c1) stays available and behavior-compatible for its tests
and future lower-level use; a narrow shared private helper for
token/entity/lifecycle classification and Applied vs Duplicate
routing is preferred where it reduces semantic drift, but its
already-accepted behavior MUST NOT change (in particular its
duplicate path remains exact zero mutation).

Token validation and duplicate precedence (binding): the new
operation reuses exactly the c3c1 correlation domain
(`EntityID`, `CharacterID`, epoch), and validation of
entity/token/lifecycle follows existing
`PlayerAcceptPostDeathState` semantics. Existing/unknown
identity: old/removed `EntityID` -> `ErrEntityNotFound`;
`MIGRATING` -> `ErrCellHandoffRequired`; generic entity ->
`ErrDeathAttemptMismatch`; wrong `CharacterID` ->
`ErrDeathAttemptMismatch`; wrong/zero epoch ->
`ErrDeathAttemptMismatch`. Duplicate completion: token exactly
matches the current attempt while life is
`PlayerLifeAwaitingRespawn` -> `DeathCompletionDuplicate` with
the current `EntitySnapshot` and nil error with ABSOLUTELY ZERO
mutation. Duplicate detection happens BEFORE validating or
installing the completion payload, because a
duplicate/redelivered completion is already obsolete as a
mutation: it must not revalidate replacement durable content,
relocate again, reset history again, replace the durable shadow
again, re-anchor the stomach, restart deadlines, or change
generation.

First-apply prevalidation (binding): while life is
`PlayerLifeDeathPersisting`, validate ALL replacement values
before any live mutation — completion placement, vitals,
runtime inputs, and durable state — using the already-existing
validation rules (world position validation / T5c3b placement
rules, `PlayerVitals.Validate`,
`PlayerVitalsRuntimeInputs.Validate`, T5c3c2 durable-state
validation). Deep-freeze the durable replacement before
applying. A validation failure leaves exactly unchanged
position/cell/generation, vitals, runtime, history, the durable
shadow, life state, the death epoch, and the `CharacterID`,
and the same token remains retryable in
`PlayerLifeDeathPersisting`.

Atomic authoritative install (binding): for the first valid
completion, prevalidate/freeze the durable replacement, then
invoke the existing T5c3b `PlayerInstallPostDeathState`
semantics; ONLY after that succeeds, replace the entity durable
shadow with the frozen post-death shadow and set life state to
`PlayerLifeAwaitingRespawn`, returning
`DeathCompletionApplied`. `PlayerInstallPostDeathState` already
owns same/cross-cell trusted relocation, handoff rollback,
history discontinuity reset, post-death vitals install,
runtime reset, and health/mana re-arm, so those mechanics are
NOT duplicated. If `PlayerInstallPostDeathState` fails, the
durable shadow remains PRE-DEATH, life remains
`DeathPersisting`, the same death token remains current, and
the T5c3b rollback guarantees remain intact: no partial durable
install is permitted, and the same entity object remains
authoritative throughout.

Successful durable-shadow replacement (binding): after a
successful first completion, `PlayerDurableStateOf` MUST return
exactly the supplied post-death durable state — the state
produced by T5c3c2 / future authoritative recovery (Normal:
resolved advancement, `0x70` reset, spell + skill atrophy
reset, dropped items removed; Cheap: preserved
advancement/flags/atrophy with Token removed only when
applicable). T5c3c3a does NOT recalculate any of it.

Observer rule (binding): authoritative immediate-death
completion does NOT emit `PlayerVitalsObserver`, preserving the
T5c3b accepted-state rule; replacing the durable shadow adds no
new observer either. No second persistence dirty event may be
generated merely because the critical persisted state is now
being installed in memory. T5c4 owns wire presentation.

Typed concurrent completion ingress (binding): the EXISTING
owner mailbox is extended with one private typed command
(conceptually `EnqueueImmediateDeathCompletion(ctx,
completion) (EntitySnapshot, DeathCompletionDisposition,
error)`), using the SAME `Engine.ingress` with
`SimIngressCapacity == 256` and the same `admit(...)` / Run
owner rules. No second mailbox is added; no arbitrary closure
ingress is added. The command's result channel is buffered
capacity 1. Admission semantics remain exactly: pre-cancelled
context -> context error with nothing published; engine not
running -> `ErrEngineNotRunning`; mailbox full ->
`ErrSimIngressFull`; an admitted command is authoritative and
caller cancellation after admission does not retract it. Future
c3c3b may safely redeliver the SAME completion/token after
`ErrSimIngressFull`; once one delivery applied, another
delivery becomes the existing zero-mutation Duplicate result.

Ingress payload ownership (binding): `ImmediateDeathCompletion`
contains slices/byte buffers through `PlayerDurableState`, so
the typed ingress MUST freeze/deep-copy the completion payload
before publication to the mailbox (at minimum independently
owning Advancement bytes, Spells, Skills, Items, and each item
Enchants). Caller mutation after `EnqueueImmediateDeathCompletion`
begins MUST NOT change what the owner later applies. The
deep-copy performs no entity mutation; a completion that later
resolves as Duplicate still applies zero mutation.

Removal / ABA (binding): `EntityID`s are never reused. If
entity A is removed while `DeathPersisting` and the same
`CharacterID` is later added as entity B (fresh `EntityID`), a
completion carrying A's old token yields `ErrEntityNotFound`
with no `CharacterID`-only fallback lookup, and the durable
payload is never applied to B.

No pending-death runtime state yet (binding): the c3c2 capture
also contains a `PendingDeathPlan`, but c3c3a adds NO live
pending-death runtime representation. T5c3d owns pending-death
runtime, the Portal, the Underworld exit, and penalty
consumption. T5c3c3a only installs the immediate authoritative
player state and leaves the lifecycle at
`PlayerLifeAwaitingRespawn`; no respawn release is added.

T5c3c3b — bounded off-owner CommitDeathEntry + materialized
recovery executor (`internal/persist` plus only the narrow sim
support required by the already-frozen
reconciliation/revision APIs; depends on T5c3c3a + T5c2a +
T5c2b; future). Owns bounded off-owner execution (NO
goroutine-per-death), `persist.CommitDeathEntry`, explicit
T5c2a character + affected-item recovery, reconciliation of
every Saver participant, NO blind `CommitDeathEntry` replay,
construction of an authoritative pure completion value, and
retry/redelivery of the typed owner completion when owner
ingress is temporarily unavailable. Binding future rule: a
persistence worker MUST NEVER mutate a live sim entity; any
T5c2a `ReloadCandidate.Apply` used off-owner may mutate only
worker-local staged values, and live entity replacement occurs
ONLY through the typed c3c3a owner completion. The exact
recovery classification / staged-reconstruction algorithm is
deliberately deferred to T5c3c3b's own pre-implementation
audit and MUST NOT be invented in c3c3a.

T5c3c3c — zero-HP/T5a orchestration + double-death gate +
bounded execution submission (SUPERSEDED by the
T5c3c3c1+T5c3c3c2 split frozen in new §9.5.1i; §9.5.1h stays
otherwise frozen; depends on T5c3c3a + T5c3c3b +
T5a + T5c3c2; future). Owns zero-HP immediate-death
orchestration, the runtime double-death timestamp/guard,
resolved T5a plan composition, resolved item/drop/Token/content
facts, resolved newbie-home / Underworld placement input, and
safe bounded work admission BEFORE an irreversible
`DeathPersisting` transition, handing off to the c3c3b
executor. No gateway/protocol. Binding future rule: T5c3c3c
MUST NOT transition a player to `DeathPersisting` and only
afterward discover that the bounded persistence executor has no
capacity; work admission/reservation and lifecycle mutation
must compose so queue saturation cannot strand a player in
`DeathPersisting` without an authoritative in-flight job. The
exact reservation/submission API belongs to c3c3c's own
freeze.

T5c3c3b — bounded off-owner `CommitDeathEntry` + proven
materialized recovery executor (frozen v0.3.49; `internal/persist`
plus only the narrow sim support required by the already-frozen
reconciliation/revision APIs; depends on T5c3c3a + T5c2a +
T5c2b). This freeze is the normative recovery contract; Phase B
implements exactly it. `meridian59.md` is untouched.

Core correctness rule (binding): a failed / ambiguous
`persist.CommitDeathEntry` MUST NEVER be blindly replayed.
Recovery distinguishes: (A) successful normal acknowledgement;
(B) transaction committed but acknowledgement lost; (C)
transaction did NOT commit / stale / semantic conflict /
materially different newer PG state; (D) recovery itself
failed. Only A and a PROVEN B may produce a
`sim.ImmediateDeathCompletion` for the sim owner. C and D MUST
NOT replay `CommitDeathEntry`, MUST NOT install the original
planned post-death live state, MUST NOT guess, and MUST NOT
transition the entity out of `DeathPersisting`. Fail closed.

Executor boundary (binding): c3c3b lives primarily in
`internal/persist` and may import `sim` + `store` as already
allowed. It MUST NOT import `gateway`, `session`, or `proto`.
No sim-owner PostgreSQL work: no Store / PG call may execute on
the sim owner goroutine. No persistence worker may directly
mutate a live sim entity.

Fixed bounded execution (binding): one bounded
death-persistence executor with a fixed worker count, a bounded
job queue, NO goroutine per death, NO unbounded queue, NO
unbounded completion queue, and explicit lifecycle / shutdown
(prefer explicit `Run(ctx)` or another repository-consistent
lifecycle where construction itself does not silently leak
goroutines). Configuration MUST validate worker count > 0,
queue capacity > 0, and required dependencies non-nil. Stable
errors cover at least executor-not-running, executor-queue-full,
and invalid work/config (exact names follow repository
conventions). A simple bounded non-blocking submit surface for
c3c3b testing is acceptable (conceptually `TrySubmit(work)
(<-chan Result, error)`), but it is frozen here that T5c3c3c
MUST NOT later use naive TrySubmit-after-begin semantics: its
separate freeze will add/compose the capacity reservation needed
BEFORE the irreversible `DeathPersisting` transition.

Executor dependencies (binding): the executor owns stable
process-level dependencies rather than putting them in every
job — conceptually a `DeathExecutionStore` (`DeathPersistenceStore`
+ `DeathCharacterRecoveryLoader` + `DeathItemRecoveryLoader`,
proven by `*store.PGStore` satisfying it), plus `*sim.Saver`
and a typed completion sink conceptually equivalent to
`EnqueueImmediateDeathCompletion(ctx,
sim.ImmediateDeathCompletion) (sim.EntitySnapshot,
sim.DeathCompletionDisposition, error)`, satisfied by
`*sim.Engine`. No gateway dependency.

Work input (binding): one submitted work item contains ONLY
immutable/resolved state — conceptually `Capture
sim.ImmediateDeathCapture` plus `RuntimeInputs
sim.PlayerVitalsRuntimeInputs` supplied by future c3c3c. c3c3b
validates the runtime inputs, freezes/copies them, and does NOT
resolve/recalculate them. At submit time, before queue
publication: `MapImmediateDeathCapture`, freeze the resulting
Store request, freeze the future `ImmediateDeathCompletion`
payload. Caller mutation after successful submission MUST NOT
affect the job. The executor MUST NOT retain aliases to
`Capture.Durable.Advancement`, `Spells`, `Skills`, `Items`,
`Enchants`, or `AffectedItems`.

Narrow sim clone support (binding, if needed): c3c3a's private
freeze helper is unreachable from persist, so a minimal
additive sim helper (conceptually
`CloneImmediateDeathCompletion(...)` or equivalent) is allowed.
It MUST deep-copy only, perform no entity mutation, perform no
persistence, and preserve nil-vs-empty semantics consistently
with existing c3c2 cloning. No mutable entity internals are
exposed. Keep this sim change as small as possible.

Observed commit adapter (binding): the existing public
`persist.CommitDeathEntry(...)` API and ALL T5c2b behavior stay
unchanged. An internal / narrowly exposed c3c3b helper executes
the same critical operation while additionally recording the
exact callback expected revisions — conceptually a
`deathEntryExecution{ Result store.DeathEntryResult; Expected
[]sim.AggregateRevision }`. `Expected` is populated ONLY from
the actual `WriteCriticalSet` callback input; expected keys are
copied by VALUE; no callback slice alias escapes; the result
visibility fence is unchanged (on any `WriteCriticalSet`
error, the Store result remains ZERO externally). The existing
`CommitDeathEntry` preferably delegates to the same core so the
transaction logic cannot drift. No second death Store
transaction implementation is created; no raw
`sim.CriticalSetWrite` is exposed to callers. Why exact
callback revisions are required: `persist.CommitDeathEntry`
executes via `sim.Saver.WriteCriticalSet` and injects
participant revisions only INSIDE the critical callback, so a
revision sampled before entering `WriteCriticalSet` is not
sufficient — an older queued Saver write can advance the
aggregate while the critical operation waits for the per-key
gate. For recovery proof, participant `expected` means exactly
the Saver-known persisted revision used by that Store
transaction's CAS — never a pre-gate sample, capture-time
revision, `ExpectedRevision=0` mapper placeholder, or
`known+1` guessed outside the callback.

Observation semantics (binding): callback never invoked
(duplicate aggregate key, untracked participant, pre-cancel
before write ownership, pre-callback Saver validation failure)
=> `Expected` is nil/empty and no recovery proof using
expected revisions is possible or necessary unless the
existing Saver error already requires reconciliation. Callback
invoked + success => `Expected` holds exactly the character
root plus one item root per affected death-entry item in
canonical critical-set participant identity. Callback invoked
+ error (stale CAS, semantic Store error reached inside the
callback, lost acknowledgement / synthetic callback error) =>
`Expected` is STILL retained for c3c3b recovery; exact
expected revisions are never discarded merely because the
callback returned an error.

Normal success path (binding): on observed `CommitDeathEntry`
success, do NOT reload PG, do NOT call `ReconcileSaver`, do NOT
retry Store. Construct the authoritative completion from the
already-frozen planned state (`Token` / `Placement` / `Vitals`
/ `RuntimeInputs` / `Durable` from the capture) and deliver it
through `EnqueueImmediateDeathCompletion`. The owner remains
the ONLY live-state mutator.

Recovery trigger (binding): c3c3b materialized recovery runs
when and ONLY when the `CommitDeathEntry` error indicates the
Saver participants require reconciliation (`errors.Is(err,
sim.ErrSaverReconcileRequired)` — no string matching). An
error occurring entirely before the critical callback /
without a reconcile block returns the error with no PG reload
and no completion delivery.

Participant set (binding): for a reconciliation-required
death-entry attempt, recover the character root AND every
affected item root — never the character alone. Participant
identity comes from the frozen Store request / observed exact
critical-set keys. Item recovery order MUST be deterministic
(ascending durable `ItemID`). Attempt recovery for every
participant even if one fails where practical; return a
deterministic joined error. A partially recovered participant
set MUST NOT produce completion.

Worker-local `ReconcileState` (binding): for each participant
whose actual callback expected revision was `E`, construct a
worker-local `sim.NewReconcileState(E)` — valid because `E` is
the ACTUAL known persisted revision used by the critical
callback, not a guess — then use the EXISTING T5c2a adapters
`persist.DeathCharacterReload`, `persist.DeathItemReload`, and
`persist.ReconcileSaver`. The `Apply` closures MUST write only
into worker-local staged values, never into the Engine, an
entity, the `PlayerDurableState` live pointer, or the
registry. `ReconcileSaver` may update the worker-local
`ReconcileState` and `sim.Saver` metadata; it may NOT update
gameplay memory. After successful participant recovery,
`Saver.ResolveReconciled` via the existing `ReconcileSaver`
must have accepted the authoritative loaded revision (updating
Saver known revision, clearing its reconcile block, dropping
stale pre-recovery pending snapshots). No new Saver recovery
mechanism is created and existing generic reconciliation
semantics are not modified merely for death.

Commit proof (binding, conservative): after EVERY participant
has successfully materialized and reconciled, the original
transaction is PROVEN committed only if, for EVERY
participant, the recovered root revision equals exactly
`callbackExpectedRevision + 1` — not `>= expected+1`. Rationale:
`expected` means the original transaction did not advance this
root; `expected+1` means exactly the one CAS advancement the
attempted death transaction would have produced; `>
expected+1` means another later/newer durable mutation exists
and c3c3b cannot prove the original death result is the
authoritative current state. If ANY participant is not exactly
`expected+1`: the death commit is NOT proven — no completion,
no retry. Revision equality alone is insufficient: recovered
character content MUST semantically equal the frozen intended
`store.CharacterSnapshot` excluding only `ExpectedRevision`
(compare exactly `ID`, `Karma`, `PosX`/`PosY`/`PosZ`, `Flags`,
`Spells`, `Skills`, Vitals JSON, Advancement JSON;
spells/skills compare semantically by durable catalog ID —
order-insensitive, duplicates rejected rather than hidden;
JSON fields compare JSON SEMANTICS via decoded values /
`json.Number`, never raw byte equality, because PostgreSQL
JSONB may normalize whitespace/key order; unknown advancement
keys remain significant). For each affected item, the
recovered `ItemSnapshot` MUST equal the intended death-entry
item snapshot excluding only `ExpectedRevision` (compare
exactly `ID`, `Qty`, `Hits`, Enchants JSON semantics, and the
complete `ItemLocationSnapshot` against the resolved ground
position; pointer/value presence is significant: nil is not
equal to a zero pointer, empty string pointer, or any
ownership/container/vault/slot difference).

Pending-death proof (binding): newbie-home direct respawn
(frozen request `NewbieHomeRespawn == true`) requires
`recovered.Pending == nil`. Every Underworld-bound real death
(`NewbieHomeRespawn == false`) requires a non-nil pending row
with exactly `CharacterID` == victim `CharacterID`,
`EffectiveCost` == frozen request `EffectiveDeathCost`,
`DeathTimeSeconds` == frozen request `DeathTimeSeconds`, and
`PortalUsed == false`. `CorpseID` MUST NOT be used as a strict
commit-proof identity: the pending row may outlive corpse
expiry via `ON DELETE SET NULL`, so a nil recovered `CorpseID`
is allowed and no corpse lookup/query is invented in
production. The atomic Store transaction already guarantees
that if the proven character/item transaction committed, its
corpse/kill side effects committed with it.

PK-protection treatment (binding): exact `ExpiresAt` equality
is NOT a commit-proof requirement — the request carries a
duration while materialized recovery carries an absolute
timestamp. `PKProtectionDuration == 0` means "no new write",
not "delete old protection": a recovered pre-existing
protection row MUST NOT fail the proof on that ground alone.
`PKProtectionDuration > 0` requires the recovered protection,
if used for validation, to at least identify `ItemID` ==
affected `ItemID` and `VictimCharacterID` == victim
`CharacterID`. No correctness is derived from wall-clock
equality; the item root's exact `expected+1` revision plus
exact item content is the primary item commit proof.

Proven lost-ack path (binding): if ALL participants satisfy
revision exactly `expected+1`, exact intended materialized
content, and the correct pending-death shape, the original
transaction is PROVEN committed. Do NOT call
`CommitDeathEntry` again. Construct the same authoritative
completion from the frozen job state (`Token` / `Placement` /
`Vitals` / `RuntimeInputs` / `Durable` — the original
post-death `PlayerDurableState` remains the complete live
shadow including unaffected inventory that was never a
transaction participant) and deliver it through typed owner
ingress.

Unproven recovery sentinel (binding): a stable persist-domain
sentinel (conceptually `ErrDeathCommitUnproven`, matched with
`errors.Is`) is returned when recovery succeeded enough to
reconcile Saver metadata but the materialized state does NOT
prove the attempted death transaction committed (examples:
character revision == expected, character revision >
expected+1, item revision mismatch, character content
mismatch, affected-item content mismatch, pending row
mismatch). The original `CommitDeathEntry` error is wrapped as
context where useful. Critical behavior: NO replay, NO owner
completion, player remains `DeathPersisting`. Do NOT
transition back Alive, do NOT synthesize a different death
plan, do NOT merge the original plan over newer PG state.

Recovery failure (binding): if any of
`LoadDeathCharacterRecovery`, `LoadDeathItemRecovery`,
`ReconcileSaver`, JSON comparison preparation, or
materialized snapshot validation fails: no completion, no
Store replay, return the error. Participants already
successfully reconciled may remain reconciled; participants
whose recovery failed remain blocked per existing generic
semantics (no fake all-or-nothing in-memory metadata across
independent recovery loads). The player remains
`DeathPersisting` either way.

Completion delivery (binding): after normal success OR proven
lost-ack recovery, call `EnqueueImmediateDeathCompletion`. A
nil-error `DeathCompletionApplied` is success; a nil-error
`DeathCompletionDuplicate` is ALSO success (the expected
idempotent redelivery result — no second live-state apply
occurs). If delivery returns `sim.ErrSimIngressFull`, the
persistence transaction is already authoritative: DO NOT
repeat Store, DO NOT repeat PG recovery — retry/redeliver the
SAME frozen `ImmediateDeathCompletion` on the same fixed
worker with context-aware retry (no goroutine per retry, no
unbounded retry queue; a small deterministic/injectable retry
delay/backoff seam is acceptable; do NOT busy-spin). Do NOT
indefinitely retry `ErrEngineNotRunning`,
`ErrEngineStopped`, `ErrEntityNotFound`,
`ErrDeathAttemptMismatch`, `ErrCellHandoffRequired`, or
payload/install validation errors: return the delivery error
with no `CharacterID` fallback lookup and no live-state
mutation from the worker. The committed PG state remains
authoritative for reconnect/restart recovery.

Executor result (binding): each accepted work item has one
definitive bounded result observable by tests/caller without
requiring owner mutation — conceptually
`ImmediateDeathPersistenceResult{ Recovered bool; Delivery
sim.DeathCompletionDisposition; Err error }` (exact shape may
differ; no mutable Store snapshots are exposed through the
result). `Recovered=false` means normal `CommitDeathEntry`
acknowledgement; `Recovered=true` means completion followed
proven materialized recovery; `Err != nil` means no successful
owner completion delivery. The result delivery channel MUST be
buffered so workers never wait for the caller to receive.

Executor shutdown (binding): on executor context
cancellation, stop accepting new jobs; queued-but-not-started
jobs receive a definitive shutdown error; running
Store/recovery work receives the cancelled context; no waiter
is stranded; no worker leaks. Completion after shutdown is not
promised. Tests are deterministic without sleeps where
possible.

Compatibility (binding): no behavioral regression to
`persist.CommitDeathEntry`, `persist.CommitPortalOfLife`,
`persist.CommitDeathPenalties`, `DeathCharacterReload`,
`DeathItemReload`, `ReconcileSaver`,
`sim.Saver.WriteCriticalSet`, `sim.Saver.ResolveReconciled`,
`sim.PlayerAcceptImmediateDeathCompletion`, or
`sim.EnqueueImmediateDeathCompletion`. c3c3b composes them; it
does not replace them.

Non-scope (binding): no zero-HP automatic dispatch, no
`PlayerLoseHealth` death routing, no double-death timestamp, no
`DeathBlockedByDoubleDeath` live integration, no
`DeathContext` resolution, no `PlanDeathDisposition` /
`PlanDeathDrops` / `PlanDeathAdvancement` /
`PlanPostDeathVitals` / `PlanImmediateDeathHooks`
orchestration, no capacity reservation before
`DeathPersisting` (T5c3c3c), no Portal, no Underworld exit, no
death penalties (T5c3d), no gateway, no session, no Presence,
no `NetEntityID`, no opcode 120, no opcode 214, no opcode 215
 (T5c4). No schema change, no migration, no SQL query, no sqlc
 generated change, no Store transaction redesign.

 #### 9.5.1i M5 death executor reservation split (T5c3c3c1+T5c3c3c2, frozen v0.3.50)

 The former single T5c3c3c combined two independent
 correctness boundaries that must be proven separately:
 concurrency/admission (guarantee persistence capacity BEFORE
 the sim owner can enter the irreversible `DeathPersisting`
 state) and gameplay/source orchestration (zero-HP `Killed`
 sequencing, the double-death runtime gate, resolved T5a
 composition, Avoided / Cheap / Normal routing, Token
 threshold restoration, resolved drop/content facts, and
 newbie-home / Underworld placement). It is therefore split
 into T5c3c3c1+T5c3c3c2. This section supersedes (and, where
 it names T5c3c3c, replaces) the T5c3c3c paragraph of
 §9.5.1h; §9.5.1h stays otherwise frozen.
 `meridian59.md` is untouched.

 The existing c3c3b executor exposes `TrySubmit(work)`, but
 the frozen contract already explicitly states that T5c3c3c
 MUST NOT use naive TrySubmit-after-begin semantics, because
 `PlayerBeginDeathPersistence` followed by a
 `ErrDeathExecutorQueueFull` admission failure would strand a
 live player in `DeathPersisting` with no persistence job.
 T5c3c3c1 solves the admission problem only; T5c3c3c2 later
 composes the source-faithful gameplay transition over the
 proven reservation seam.

 T5c3c3c1 — guaranteed bounded executor reservation +
 prepared activation seam (`internal/persist` plus one narrow
 store-independent interface in `internal/sim`; depends on
 T5c3c3b; future c3c3c2 depends on it). Owns reservation of
 one bounded executor queue-capacity slot, the reservation
 state machine, prepare/freeze/map of the complete death
 work BEFORE owner lifecycle mutation, activation that
 cannot fail with queue-full, cancellation/release, exact
 queue-permit accounting, and preservation of the existing
 `TrySubmit` behavior. It does NOT own `PlayerLifeState`
 mutation, zero-HP routing, double-death timestamps, `Killed`
 sequencing, T5a composition, `DeathContext` resolution,
 item/drop policy resolution, Token handling, placement
 selection, or gateway/protocol.

 Reservation architecture (binding): the SAME executor gains
 an explicit capacity-reservation API (conceptually
 `ReserveImmediateDeath() (*DeathExecutionReservation,
 error)`; exact Go names may differ). A successful
 reservation means ONE future queued death job already owns
 one unit of the executor's existing `QueueCapacity`. This is
 NOT additional capacity: for configured `QueueCapacity = N`,
 the combined count of unactivated live reservations plus
 jobs currently occupying the bounded queue must never
 exceed `N`. Running jobs that a worker has already dequeued
 no longer occupy queue capacity, preserving the existing
 queue-capacity meaning.

 Queue permits (binding): implement explicit fixed
 queue-capacity permits (`N` permits for `QueueCapacity N`).
 A reservation consumes exactly one permit. A normal
 `TrySubmit` also consumes exactly one permit before queue
 publication. A permit is released exactly once when a
 reservation is cancelled before activation, when
 reservation preparation fails and is abandoned, when an
 activated job is dequeued by a worker, when an activated
 queued job is drained during shutdown, or when activation
 discovers the executor has already shut down and resolves
 the work directly as shutdown. A queued-job permit MUST NOT
 be released immediately after send (that would let a later
 sender overfill the actual channel). No capacity beyond
 `QueueCapacity` is created; no unbounded semaphore.

 Sim-domain reservation capability (binding): ONE narrow
 store-independent interface in `internal/sim`
 (conceptually `PrepareImmediateDeathWork(capture,
 runtimeInputs) error` + `ActivateImmediateDeathWork()` +
 `CancelImmediateDeathWork()`; exact Go names may differ)
 exists so future c3c3c2 owner-local orchestration can
 reserve capacity before lifecycle mutation, construct the
 complete capture, call Prepare while still Alive, enter
 `DeathPersisting` only if Prepare succeeds, and call
 Activate in the SAME owner turn. The interface MUST contain
 NO Store type, NO persist type, NO revision, NO PG handle,
 NO result-channel type from persist, and NO arbitrary
 func/closure. All three methods MUST be non-blocking with
 respect to PG/network/disk: `Prepare` may perform bounded
 CPU validation/mapping/freezing and short mutex/channel
 bookkeeping only; `Activate` and `Cancel` must never do
 Store/PG work. The concrete `*persist.DeathExecutionReservation`
 MUST satisfy the sim interface (compile-time proof).

 Reservation state machine (binding): one concrete
 reservation is one-shot with conceptual states reserved /
 prepared / activated / cancelled and no backwards
 transition. Reserved owns one queue permit and contains no
 published executor job. Prepared owns one queue permit plus
 one fully validated/frozen `store.DeathEntryRequest`,
 `sim.ImmediateDeathCompletion`, and buffered result
 channel, with NOTHING published to workers yet — so
 preparation is safe BEFORE `PlayerBeginDeathPersistence`.
 Activated means exactly one frozen job has been handed to
 executor processing or, if executor shutdown already won
 the lifecycle race, the result has been definitively
 resolved as executor shutdown; activation never performs
 Store work itself. Cancelled means nothing will execute and
 owned capacity is returned exactly once.

 Prepare semantics (binding): `Prepare` reuses the SAME
 validation/mapping/freezing semantics as `TrySubmit`
 (validate `PlayerVitalsRuntimeInputs`,
 `MapImmediateDeathCapture`, freeze the Store request,
 `CloneImmediateDeathCompletion`; no alternate mapper, no
 alternate request representation, no Store call, no Saver
 call, no recovery, no owner mutation). On success the
 reservation becomes prepared and privately owns the frozen
 work: later caller mutation of Advancement, Spells, Skills,
 Items, Enchants, AffectedItems, or the completion durable
 shadow cannot reach it. On preparation failure the existing
 wrapped validation/mapping error returns, the reservation
 becomes terminal/cancelled, the queue permit is returned
 exactly once, and no job is published — so future c3c3c2
 can treat "Prepare error == no `DeathPersisting`
 transition occurred" as a hard invariant.

 Activation semantics (binding): after successful Prepare,
 activation MUST be non-blocking, one-shot /
 idempotent-safe, and incapable of
 `ErrDeathExecutorQueueFull` — the held reservation permit
 is the proof that queue capacity exists. On a normal
 running executor it publishes exactly one frozen job to the
 existing queue (no second queue, no goroutine, no second
 worker pool). If executor shutdown has already made normal
 execution impossible before activation, it does NOT block
 and does NOT publish an orphaned job: it resolves the
 reservation's buffered result exactly once with
 `ErrDeathExecutorShutdown` and returns its permit.
 Activation itself is intentionally a no-error capability
 for future same-owner-turn use. A repeated Activate after
 the first activation is a no-op and MUST NOT publish
 twice.

 Cancellation semantics (binding): cancellation is
 idempotent. Before activation there is no Store call, no
 sink call, no queue publication, and the queue permit is
 released exactly once. If a result channel already exists
 from successful Prepare, cancellation places one
 definitive terminal result carrying a stable
 executor-domain sentinel (conceptually
 `ErrDeathReservationCanceled`, matched with `errors.Is`)
 into that buffered channel so no observer waits forever.
 Cancel after activation is a no-op: it must never retract
 an authoritative queued/running persistence job.

 Concrete result access (binding): the concrete persist
 reservation exposes the existing
 `ImmediateDeathPersistenceResult` without exposing that
 type through the sim interface (conceptually `Result()
 (<-chan ImmediateDeathPersistenceResult, error)`; exact Go
 names may differ). Before successful Prepare no result
 channel is available; after successful Prepare the SAME
 buffered result channel returns every time, including
 after Activate, after prepared Cancel (receiving the
 cancellation sentinel), and after shutdown-before-activation
 (receiving `ErrDeathExecutorShutdown`). No new completion
 queue is created.

 Reserve semantics (binding): reservation is non-blocking
 with order "executor running check, then one queue permit
 attempt": not running -> `ErrDeathExecutorNotRunning`; no
 permit -> `ErrDeathExecutorQueueFull`; success -> one live
 reservation. A failed reservation publishes nothing,
 allocates no death attempt, and mutates no sim state.

 `TrySubmit` compatibility (binding): the existing
 `TrySubmit(work)` stays externally compatible, in
 particular its current validation ordering (it validates /
 maps / freezes work BEFORE the running/full admission
 check), so invalid work against a non-running executor
 keeps reporting `ErrDeathExecutorInvalid` rather than
 `ErrDeathExecutorNotRunning`. A private shared
 prepare helper behind both `TrySubmit` and
 reservation Prepare is preferred; all existing c3c3b tests
 stay unchanged/green unless a test merely needs internal
 fixture adaptation for permit accounting.

 Worker permit release (binding): when a worker successfully
 dequeues a queued job, queue capacity is free immediately —
 release exactly that queued job's permit BEFORE executing
 Store/recovery, retaining the already-accepted c3c3b worker
 cancellation rule (`ctx` cancelled before execution begins
 -> `ErrDeathExecutorShutdown` result with no
 Store/recovery/completion, and no double-release of its
 permit). Run teardown draining queued jobs likewise
 releases one permit per drained job before sending
 `ErrDeathExecutorShutdown`.

 Shutdown + unactivated reservations (binding): NO
 unbounded registry of reservations is added merely to
 enumerate them at shutdown. An unactivated reservation
 contains no goroutine, no queued job, and no Store
 operation; it may observe executor shutdown on its later
 Activate and resolve its result as above. Cancellation
 remains safe after executor shutdown and returns the
 permit once. No waiter associated with a successfully
 Prepared reservation may strand after either Cancel or
 Activate. Future c3c3c2 orchestration owns ensuring its
 reservation is always activated or cancelled.

 Thread safety (binding): reservation methods may be called
 from different goroutines during tests/future composition.
 One-shot state transitions are protected: no double permit
 release, no double queue publication, no double result
 send, no panic on repeated Cancel/Activate, `-race` clean.
 The executor mutex MUST NOT be held while Store executes,
 recovery executes, or owner completion executes (the
 existing c3c3b rule remains).

 Non-scope (binding): no `PlayerLoseHealth` death routing,
 no zero-HP owner orchestration, no lastDeathSeconds, no
 double-death runtime state, no `DeathBlockedByDoubleDeath`
 integration, no `DeathContext` orchestration, no
 `PlanDeathDisposition` / `PlanDeathDrops` /
 `PlanDeathAdvancement` / `PlanPostDeathVitals` /
 `PlanImmediateDeathHooks` orchestration, no Token ItemID
 handling, no Token rest-threshold restoration, no Avoided
 death HP=1 runtime, no newbie-home placement choice, no
 Underworld placement choice, no T5c3c3c2, no T5c3d, no
 T5c4, no gateway, no session, no proto, no Presence, no
 `NetEntityID`, no opcode 120, no opcode 214, no opcode
 215. No Store production change, no SQL/query change, no
 migration, no generated sqlc change, no new PG read/write,
 no second executor.

 T5c3c3c2 — zero-HP resolved T5a orchestration +
 double-death runtime gate (depends on T5c3c3a + T5c3c3b +
 T5c3c3c1 + T5a + T5c3c2; future). Owns zero-HP `Killed`
 orchestration, the source-order double-death runtime gate,
 ephemeral last-death-seconds state, the resolved
 whole-second death-time input, Avoided / Cheap / Normal
 routing, resolved T5a planning, the actual Token ItemID +
 restored rest threshold, complete per-item resolved
 drop/content facts, resolved newbie-home vs Underworld
 placement, construction of `ImmediateDeathCapture`, the
  owner transition to `DeathPersisting` ONLY after
  reservation work has successfully prepared, and activation
  of that already-prepared reserved work. No
  gateway/protocol. The exact gameplay API is frozen in
  §9.5.1j (v0.3.51 Phase-A source freeze).

 Source-order readiness note for future c3c3c2 (binding
 input, not an implementation): pinned source remains
 `Meridian59/Meridian59@095c07b69e957fb5c49593e6ad488b4c64ba088d`.
 `player.kod::Killed` order is: (1) resolve/default
 `piDeathCost`; (2) if `GetTime() < piLastDeathTime + 2`,
 return immediately; (3) `CancelRescue`; (4)
 `piLastDeathTime = GetTime()`; (5) capture death location;
 (6) test Avoided-death conditions; (7) if Avoided: HP = 1,
 `NewHealth`, `ActivateCheapDeath` on special active items,
 return; (8) otherwise continue the real-death Cheap/Normal
 pipeline. Binding consequence for future c3c3c2: a
 double-death blocked attempt does NOT update lastDeath; an
 Avoided death DOES update lastDeath; a real death DOES
 update lastDeath. Also: the current §9.5.3 wording saying
 T5c runtime gating uses the "deterministic tick clock" is
 superseded for c3c3c2 — the source uses `GetTime()` whole
 seconds, so c3c3c2 must freeze an explicit RESOLVED
 whole-second time scalar, with deterministic tests, rather
 than `time.Now()` inside the sim owner or a `uint32` sim
 tick interpreted as Unix/absolute seconds. That API is
 deliberately NOT finished in c3c3c1.

  v0.3.52 supersede note: the old T5c3d/EIGHTEEN-task downstream graph is superseded by
  §9.5.1k; current binding graph is d1+d2+d3 and TWENTY tasks.

  Downstream graph (SUPERSEDED — not binding; retained as history): T5c3d depended on T5c3c1 +
  T5c3c2 + T5c3c3a + T5c3c3b + T5c3c3c1 + T5c3c3c2 + T5b2a +
  T5b2b + T5c2a + T5c2b; T5c4 depended on T5c3a + T5c3b +
  T5c3c1 + T5c3c2 + T5c3c3a + T5c3c3b + T5c3c3c1 + T5c3c3c2 +
  T5c3d + the existing M4 gateway/presence/fanout foundation;
  M5-T5-complete was the EIGHTEEN-task set T5a + T5b1a + T5b1b
  + T5b2a + T5b2b + T5c1 + T5c2a + T5c2b + T5c3a + T5c3b +
  T5c3c1 + T5c3c2 + T5c3c3a + T5c3c3b + T5c3c3c1 + T5c3c3c2 +
   T5c3d + T5c4 (M5-T7 wording/task index updated
   accordingly). After that task T5c3c3c1 was `[x]` while
   T5c3c3c2, T5c3d, T5c4, T6, T7, and the M5 exit stayed `[ ]`.

  #### 9.5.1j M5 zero-HP death orchestration (T5c3c3c2, frozen v0.3.51)

  T5c3c3c2 (depends on T5c3c3a + T5c3c3b + T5c3c3c1 + T5a +
  T5c3c2; `internal/sim` only) owns the one canonical
  owner-local zero-HP `Killed` orchestration that future M5-T7
  combat and every other lethal-damage owner call in the SAME
  owner turn after lethal health application. No second death
  system is created: `PlayerLoseHealth` itself gains no
  automatic world/item resolution in this task. This section
  freezes the exact runtime/API contract from an independent
  re-read of the pinned source
  (`Meridian59/Meridian59@095c07b69e957fb5c49593e6ad488b4c64ba088d`);
  `meridian59.md` needed no correction and is untouched.

  Source audit reconfirmed (binding order): `player.kod::Killed`
  runs (1) `piDeathCost = GetDefaultDeathCost()`; (2) `if
  GetTime() < piLastDeathTime + 2` immediate return with NO
  stamp; (3) `CancelRescue`; (4) `piLastDeathTime =
  getTime()`; (5) death-location capture; (6) the Avoided test
  (logged-on arena-non-real OR `OutOfGrace` prison OR
  `SafePlayerAttack`); (7) if Avoided: HP = 1, `NewHealth`,
  `ActivateCheapDeath` on special active items, return with no
  corpse/drop/Underworld/kill record; (8) otherwise the real
  Cheap/Normal pipeline. `NewHealth` owns only the health
  timer (create iff `HP != MaxHP && HP > 0`, cancel at exact
  equality, otherwise keep) plus the redraw. Token death
  (`Token.NewUnused`) restores the stored rest-threshold
  adjustment on the player BEFORE corpse creation and the
  post-death vitals assignment, and relocates the token to the
  death room at the death position while the generic cheap
  drop loop drops nothing. `user.kod::UserGotoDeadRoom` sends
  a newbie-range death directly to the newbie home and every
  other death to the Underworld. `uworld.kod::LeaveHold` only
  invokes `ApplyDeathPenalties`. `soldshld.kod::OwnerDied`
  effects stay classification-only here (non-scope, §9.5.14).

  Resolved input contract (exact Go names; `internal/sim`
  only, no Store/session/gateway/PG values, no room IDs, no
  arena state rediscovery, no honor strings, no Token
  proto/class, no item classes, no catalog lookup):

  ```go
  type ImmediateDeathItemPolicy struct {
      ItemID int64

      DropOnDeath bool
      RoomAccepts bool
      SpecialItem bool
  }

  type ImmediateDeathResolvedInput struct {
      NowSeconds int64

      DefaultDeathCost int
      Context DeathContext

      Killer DeathKillerIdentity

      Items []ImmediateDeathItemPolicy

      TokenItemID int64
      TokenRestoredThreshold int

      StillNewbie bool
      Murderer    bool

      HasSoldierShield    bool
      SoldierShieldRank   int
      KilledByShieldEnemy bool

      NewbieHomePlacement world.Vec3
      UnderworldPlacement world.Vec3

      RuntimeInputs PlayerVitalsRuntimeInputs
  }
  ```

  Derived facts are never duplicated: killer-is-player is
  `Killer.Kind == DeathKillerCharacter`; frenzy is
  `Context.FrenzyActive`. `DeathContext.CarriesToken` stays
  the pure classification fact. Item policies bind 1:1 to the
  captured durable inventory in exact durable order:
  `len(Items) == len(durable Items)`, policy `[i].ItemID`
  equals durable `Items[i].ID`, no reorder/sort/missing/
  extra/duplicate; index `i` converts to the existing opaque
  T5a key `base.ItemKeys[i]`, never `Key = ItemID`.

  Token contract: `TokenDeath == false` requires `TokenItemID
  == 0` and no threshold override; `TokenDeath == true`
  requires `TokenItemID > 0` identifying exactly one captured
  item, with the already-resolved post-unuse rest threshold
  validating in the canonical 10..100 domain. The restored
  threshold applies BEFORE `PlanPostDeathVitals` (pinned
  source order); the resulting `PostVitals.RestThreshold`
  carries it. The token is removed from the resulting durable
  inventory and becomes an affected ground item through the
  existing `BuildImmediateDeathCapture` token-relocation
  path, with zero PK protection even for a player killer.

  Orchestration outcome (explicit result, not inferred from
  life state; errors are contract/validation failures, never
  ordinary Blocked/Avoided outcomes):

  ```go
  type ImmediateDeathDisposition uint8

  const (
      ImmediateDeathBlocked ImmediateDeathDisposition = iota
      ImmediateDeathAvoided
      ImmediateDeathAccepted
  )

  type ImmediateDeathOrchestrationResult struct {
      Disposition ImmediateDeathDisposition
      Plan        DeathDispositionPlan
      Hooks       ImmediateDeathHooks
      Token       DeathAttemptToken
      Capture     ImmediateDeathCapture
  }
  ```

  `Token`/`Capture` are meaningful only for
  `ImmediateDeathAccepted`. No Store request, revision,
  corpse DB ID, or Saver state is exposed.

  Ephemeral last-death state: one owner-local `lastDeathSeconds
  int64` on the player entity, zero-initialized (matching the
  source property initialization). Ephemeral only: not
  `PlayerDurableState`, not Store, never persisted, never on
  the wire. It rides the SAME entity object through cell
  handoff, is discarded on removal, and restarts at 0 on a
  fresh entity. A read-only owner/test inspection helper
  exposes it. No PG field, no migration.

  Frozen call sequence for one zero-HP orchestration call
  (conceptually `PlayerOrchestrateImmediateDeath(id,
  reservation, input)`; exact Go names may differ only as
  noted):

  ```text
  1. structural validation with zero mutation (reservation
     non-nil with transferred ownership; entity exists,
     resident, player, Alive, HP == 0, complete durable
     shadow present else ErrPlayerDurableStateMissing,
     death epoch != MaxUint64; NowSeconds >= 0;
     DefaultDeathCost domain; RuntimeInputs valid; BOTH
     placements valid world positions; killer identity valid;
     HasSoldierShield rank 1..10 when present; probe
     DeathDisposition via PlanDeathDisposition plus full
     item-policy alignment and Token contract-shape checks
     against that probe)
  2. double-death guard DeathBlockedByDoubleDeath(
     lastDeathSeconds, NowSeconds)
  3. if BLOCKED: Cancel reservation; lastDeathSeconds
     unchanged; HP/epoch/life/runtime/position/durable
     unchanged; no Store work; return Blocked (not an error)
  4. stamp lastDeathSeconds = NowSeconds
  5. branch DeathDisposition via the SAME pure
     PlanDeathDisposition (identical to the probe; the probe
     is host-language contract validation, this is the
     source-semantic routing; observable state order
     guard -> stamp -> branch matches source)
  6. if Avoided: HP = 1 with exactly one commitVitals event
     plus NewHealth-equivalent reconcileHealth from the
     current tick; life stays Alive; no epoch increment, no
     quiesce, no BuildImmediateDeathCapture, no corpse, no
     pending, no kill record, no Store work; Cancel
     reservation; return Avoided
  7. otherwise (Cheap/Normal): deep-freeze the durable
     shadow, death position, and vitals; predict the
     post-begin token {EntityID, CharacterID, Epoch =
     deathEpoch + 1} (valid: exhaustion already rejected);
     compose the existing pure T5a helpers only
     (PlanDeathDisposition already held, PlanCorpse,
     PlanDeathDrops, DecodeDeathAdvancementInputs,
     PlanDeathAdvancement, GuardianAngelMailEligible,
     PlanImmediateDeathHooks, PlanPostDeathVitals with the
     token-restored threshold already applied, PlanPendingDeath,
     BuildImmediateDeathCapture with the predicted token);
     select Placement (NewbieHomeRespawn ? NewbieHomePlacement
     : UnderworldPlacement) and require Pending phase None
     for newbie-home vs Pending for every other real death
     (never inferred from cost alone)
  8. reservation.PrepareImmediateDeathWork(capture,
     RuntimeInputs) while STILL Alive; Prepare failure ->
     Cancel, Alive, HP 0, epoch unchanged, no quiesce, no
     activation, no leaked permit, error returned (lastDeath
     stays stamped per source order; a correct
     pre-validation makes this a tripwire-impossible path)
  9. PlayerBeginDeathPersistence (deathEpoch++, life =
     DeathPersisting, existing c3b quiesce); the returned
     token MUST equal the prediction (single-owner
     invariant; mismatch -> Cancel + error, unreachable by
     construction since no mutation can interleave)
  10. reservation.ActivateImmediateDeathWork() in the SAME
     owner turn (incapable of queue-full by the c3c3c1
     permit proof)
  11. return RealDeathAccepted with Plan/Hooks/Token/Capture
  ```

  Reservation-composition resolution (binding): the existing
  c3c3c1 seam is SUFFICIENT with no additive extension and
  no executor redesign. The predicted-token order above
  guarantees no validation/mapping error remains possible
  after `PlayerBeginDeathPersistence` mutates the entity:
  `Prepare` (the only fallible reservation operation) runs
  strictly before begin, and `Activate` (the only
  post-begin reservation operation) is infallible by the
  frozen c3c3c1 permit proof. The forbidden orders
  (begin-then-Prepare, begin-then-TrySubmit) do not exist in
  this path. A begin failure after successful Prepare is
  unreachable in the single-owner turn (every begin
  precondition is already proven in step 1); its handler
  Cancels the reservation with no persistence job and no
  leaked permit.

  lastDeath semantics (binding): blocked attempts leave
  `lastDeathSeconds` unchanged; Avoided, Cheap, and Normal
  all stamp `NowSeconds`; exactly `NowSeconds ==
  LastDeathSeconds + 2` proceeds. Structural validation
  errors (step 1) leave it unchanged. No `time.Now()`; no
  sim `uint32` tick interpreted as whole Unix time.

  Real-death liveness: after acceptance the live entity
  stays quiesced in `DeathPersisting` with NO live
  post-death placement/vitals/durable install and NO
  post-death runtime initialization; installation happens
  only after c3c3b persistence/recovery returns through the
  existing c3c3a completion ingress. Advance the five-effect
  `DeathAdvancementPlan`, corpse, drops, PK metadata, and
  kill audit exclusively through the frozen capture.

   Non-scope (binding): T5c3d, T5c4, M5-T6, M5-T7 combat
   integration, automatic world/content resolution,
   PG/catalog lookup, Store transaction changes, new
   recovery path, new executor/worker/queue/goroutine,
   `CancelRescue`/`RemoveAllEnchantments`/special-item-loss/
   SoldierShield persistence, GuardianAngel mail delivery,
   guild/faction/justice systems, corpse expiry worker, SQL,
   migration, generated code, gateway/proto/session,
   `PlayerLoseHealth` automatic dispatch.

    #### 9.5.1k M5 pending-death owner lifecycle split (T5c3d1+T5c3d2a+T5c3d2b1+T5c3d2b2+T5c3d3a+T5c3d3b, frozen v0.3.52/v0.3.53/v0.3.54/v0.3.55/v0.3.56/v0.3.57)

    The former single T5c3d combined three separate
    correctness boundaries — authoritative pending-death
    state reaching the sim owner, the Portal-of-Life async
    mutation, and the actual Underworld `LeaveHold` /
    penalty planning plus exactly-once async pending
    consumption — so it is split into T5c3d1+T5c3d2+T5c3d3
    (this section supersedes the T5c3d paragraph of §9.5.1
    for the task split only; §9.5.1d stays otherwise
    frozen), the former monolithic T5c3d2 is further
    split into T5c3d2a+T5c3d2b (v0.3.53; this paragraph
    supersedes the T5c3d2 paragraph of §9.5.1 for the
    split only), T5c3d2b is further split into
    T5c3d2b1+T5c3d2b2 (v0.3.54; this section supersedes
    the T5c3d2b paragraph of §9.5.1 for the split only),
    and the d2b2 Portal persistence execution contract
    below is frozen v0.3.55 (this paragraph supersedes
    the d2b2 "future" paragraph of §9.5.1 for the
    execution contract only), and T5c3d3 is further
    split into T5c3d3a+T5c3d3b (v0.3.56; this paragraph
    supersedes the T5c3d3 paragraph of §9.5.1 for the
    split only; no task is split again; that split
    changed no Meridian mechanics and left
    `meridian59.md` untouched). v0.3.57 corrects
    the d3a first-attempt order and completion health
    semantics below (this paragraph supersedes the d3a
    order/completion sentences of §9.5.1k for the
    correction only; no split, still TWENTY-THREE
    tasks; the companion `meridian59.md` Justice-summary
    correction documents already-frozen source behavior
    and changes no mechanics).

   A more important existing gap makes d1 a prerequisite:
   `store.CommitDeathEntry` generates the CorpseID inside
   the PG transaction and may insert `pending_deaths`,
   while `sim.ImmediateDeathCompletion` carries token,
   placement, vitals, runtime inputs, and durable — but no
   pending cost, death time, CorpseID, or portal-used
   state. Normal c3c3b success receives
   `store.DeathEntryResult.CorpseID` but the executor
   delivers its prebuilt completion without that ID, and
   lost-ack recovery loads the exact
   `PendingDeathSnapshot` only to prove the commit before
   discarding it. Before Portal or Underworld exit can be
   safe, the owner must hold the exact authoritative
   pending state.

   T5c3d1 (depends on T5c3c3a + T5c3c3b + T5c3c3c2 +
   T5c2a; `internal/sim` + the narrow
   `internal/persist` recovery mapper) owns the
   store-independent `PendingDeathRuntime` value
   (`EffectiveCost` 0..100, `DeathTimeSeconds` >= 0,
   optional `CorpseID` with nil valid and non-nil
   pointing at an ID > 0, `PortalUsed` bool; absence of
   pending death is a nil pointer with no redundant
   `Active` boolean; no Store revision, Saver revision,
   `CharacterSnapshot`, PG handle, session ID, or
   NetEntityID), owner-local pending state on the player
   entity (nil for every generic entity; nil for a new
   player unless authoritative hydration installs one;
   preserved across same-entity cell handoff; discarded
   on entity removal; fresh re-add starts nil unless
   hydrated again; NOT part of `PlayerDurableState`),
   the extended immediate-death completion carrying
   authoritative pending state (the older c3c3a rule is
   superseded by d1 ONLY for this pending lifecycle
   field; still no revision, Saver state, PG handle,
   Store request/result, or PK-protection rows),
   normal-success construction from `DeathEntryResult`
   (`NewbieHomeRespawn == true` carries nil even though
   the transaction still created a corpse;
   `NewbieHomeRespawn == false` carries the exact
   effective cost, death time, generated CorpseID, and
   `PortalUsed == false` with `CorpseID > 0` validated
   before owner delivery; no PG reload on normal
   success; no CorpseID exposure through
   `ImmediateDeathPersistenceResult`), proven-lost-ack
   construction from the recovered pending snapshot
   (nil stays nil; non-nil maps exact cost, exact death
   time, deep-copied optional CorpseID, exact
   portal-used; no `CommitDeathEntry` replay; the
   already-authoritative pending data is retained
   instead of discarded), atomic owner install (all of
   placement, vitals, runtime inputs, durable, AND
   pending prevalidated/frozen before any live
   mutation; duplicate detection still BEFORE payload
   validation so a redelivered completion with a
   malformed/different pending payload stays an exact
   zero-mutation Duplicate; on validation error life
   remains `DeathPersisting` with the same token
   retryable and position/vitals/runtime/history/
   durable/pending unchanged; after install the
   durable AND pending are replaced with life ->
   `AwaitingRespawn` and no remaining fallible
   operation; no `PlayerVitalsObserver` replay),
   read-only pending inspection (unknown ->
   `ErrEntityNotFound`; generic / player-without-pending
   -> zero, false, nil; player-with-pending ->
   deep-copied value, true, nil; allowed while
   `DeathPersisting`, `AwaitingRespawn`, `Alive`, and
   `MIGRATING`), the authoritative owner hydration seam
   (resident player, life `== PlayerLifeAlive`, nil
   valid as authoritative "no pending death"; no Store
   read, no Portal/penalty mechanics), and the
   owner-local respawn-release transition
   `AwaitingRespawn -> Alive` (first release with the
   exact current token moves life to `Alive` and
   NOTHING ELSE — position, vitals, runtime, durable,
   pending, death epoch, last-death seconds, history,
   and identity preserved; exact-token repeat while
   `Alive` is a zero-mutation Duplicate; `DeathPersisting`,
   wrong CharacterID, wrong/zero epoch, generic entity,
   and unknown old EntityID follow the existing
   mismatch/not-found conventions with `MIGRATING` ->
   `ErrCellHandoffRequired` and no CharacterID-only
   fallback). `PlayerReleaseRespawn` is NOT Underworld
   `LeaveHold`, `ApplyDeathPenalties`, pending deletion,
   or Portal: after an Underworld-bound release life is
   `Alive` with pending STILL active, so ordinary
   gameplay mutation/input is accepted while the
   delayed-death phase remains outstanding; after a
   direct newbie-home release life is `Alive` with
   pending nil. Deep-copy the optional CorpseID pointer
   at every ownership boundary: caller mutation of the
   pointed value after installation, inspection, or
   completion submission MUST NOT mutate live sim
   state. T5c3d1 adds NO Portal executor, penalty
   executor, worker, goroutine, queue, reservation, or
   new Store transaction; it only extends the
   already-existing immediate death executor's
   completion content. Existing c3c3b recovery rules
   (no blind replay, exact `expected+1` proof, semantic
   character/item comparison, pending-shape proof,
   Saver reconciliation, owner-only mutation,
   `ErrDeathCommitUnproven`) are NOT weakened.

   T5c3d2a (depends on T5c3d1 + T5a; `internal/sim`
   only) owns the Portal owner attempt lifecycle: the
   store-independent `PortalOfLifeResolvedInput` value
   (`NowSeconds` resolved whole-second time, `SpellPower`
   1..99, `TargetCorpseID > 0`; no Store ID lookup,
   no corpse query, no spell catalog query, no
   caster/session lookup, no PG lookup, no wall clock),
   the per-entity ephemeral Portal-attempt epoch with
   the immutable `PortalAttemptToken`
   (`EntityID`/`CharacterID`/`Epoch`, all nonzero when
   valid; NOT the `DeathAttemptToken` epoch, NOT a Store
   revision, NOT an OpID, NOT a NetEntityID, NOT a
   session ID — a reconnect/hydrated player may already
   carry `pendingDeath` while its fresh live entity has
   local `deathEpoch == 0`, so Portal correlation MUST
   survive that valid owner shape while `EntityID`
   still protects removal/re-add ABA), the owner-local
   ephemeral per-entity Portal state (`portalEpoch`
   `uint64`, `portalInFlight` bool, private
   `portalAttempt` retaining at minimum target
   `CorpseID`, pending `DeathTimeSeconds`, pending
   `EffectiveCost` before Portal, and expected
   effective cost after Portal; new entity epoch 0 with
   no in-flight attempt; handoff preserves on same
   entity; remove discards; fresh re-add restarts at
   epoch 0 with no attempt; no persistence), stable
   sim errors matched with `errors.Is`
   (`ErrPortalUnavailable`, `ErrPortalAttemptInFlight`,
   `ErrPortalAttemptMismatch`,
   `ErrPortalAttemptExhausted`; existing validation
   errors stay appropriate for malformed time/power/
   input; Store errors are never reused in sim), the
   valid target life states (`PlayerLifeAwaitingRespawn`
   OR `PlayerLifeAlive` — `AwaitingRespawn` is the
   transport/gameplay release barrier, not the Meridian
   pending-death phase, so Portal may become valid
   after immediate death persistence but before or
   after the later respawn-release barrier;
   `DeathPersisting` rejected because authoritative
   pending state has not yet arrived; `MIGRATING`
   keeps `ErrCellHandoffRequired`), the required
   pending preconditions (`pendingDeath != nil`,
   `PortalUsed == false`, `CorpseID != nil`,
   `*CorpseID > 0`, `TargetCorpseID > 0`,
   `TargetCorpseID == *CorpseID`; no pending, expired
   corpse, already-used, or wrong-target corpse each
   yield `ErrPortalUnavailable` with no Store call),
   corpse age (`age = NowSeconds -
   Pending.DeathTimeSeconds`, requiring `NowSeconds >=
   0` and `NowSeconds >= DeathTimeSeconds`; no
   negative age, no silent clamp, no second wall clock,
   no new 60-second or 600-second upper validation
   rule — the pure planner owns its formula domain),
   pure composition of ONLY the existing T5a helpers
   (`PlanPortalOfLife` over pending cost + age + power
   with `CorpseAlreadyUsed = pending.PortalUsed`, then
   `ReducePendingDeathCost` over pending cost +
   proposed; `ProposedCost` is the Store proposal
   5..80, `ExpectedEffectiveCost` is the lowers-only
   owner result, so e.g. pending cost 0 with proposed
   5+ still consumes the Portal with expected
   effective 0 and the attempt MUST NOT be skipped
   merely because cost does not decrease), the
   immutable complete current character capture
   (`PortalOfLifeCapture`: token + CURRENT
   authoritative position + CURRENT authoritative
   vitals + CURRENT complete deep-frozen durable
   shadow + deep-frozen `PendingBefore` + target
   corpse + proposed/expected costs; no
   runtime-input snapshot is persisted by Portal; no
   caller alias may reach `Advancement`/`Spells`/
   `Skills`/`Items`/`Enchants`/`PendingBefore.CorpseID`),
   the ONE store-independent sim work-reservation
   interface (`PreparePortalOfLifeWork` /
   `ActivatePortalOfLifeWork` /
   `CancelPortalOfLifeWork`; no persist type, no Store
   type, no revision, no PG handle, no result channel,
   no func closure; all methods non-blocking with
   respect to PG/network/disk; future d2b implements
   it; d2a tests use an instrumented fake), the
   binding Prepare-before-owner-mutation sequence
   (validate identity/life/pending/input/durable/epoch;
   `PlanPortalOfLife`; `ReducePendingDeathCost`;
   deep-freeze the complete capture with the predicted
   `portalEpoch + 1` token;
   `reservation.PreparePortalOfLifeWork(capture)`;
   ONLY after Prepare succeeds: `portalEpoch++`,
   assert actual token == predicted token, install the
   private attempt with `portalInFlight = true`, then
   `reservation.ActivatePortalOfLifeWork()` in the
   SAME owner turn with NO fallible Portal preparation
   after `portalInFlight = true`; on Prepare failure
   Cancel exactly once with `portalEpoch` unchanged,
   `portalInFlight` false, pending unchanged, player
   otherwise unchanged), the canonical owner-local
   orchestration operation (reservation ownership
   transfers in: every pre-accept error Cancels,
   successful attempt Activates exactly once; nil
   reservation is a structural error with zero player
   mutation), one-at-a-time serialization (second
   begin while in flight yields
   `ErrPortalAttemptInFlight` with zero mutation, no
   second Prepare, no second epoch increment), the
   typed success completion (`PortalOfLifeCompletion`:
   token + authoritative complete pending with
   `PortalUsed == true`, `DeathTimeSeconds` equal to
   the targeted pending death, `EffectiveCost` equal
   to this attempt's expected effective cost,
   `CorpseID` nil allowed — the corpse may have
   expired after commit before recovery — else equal
   to the attempt target; no Store revision/result)
   with owner apply (`Applied` vs `Duplicate`:
   first exact apply validates EntityID/CharacterID/
   Portal epoch/in-flight attempt plus the CURRENT
   live pending still identifying the same
   pre-attempt pending death, then validates/freezes
   the completion pending; on success replaces
   `pendingDeath` ONLY, clears in-flight/private
   attempt, leaves `portalEpoch` unchanged, and
   preserves life state, position, vitals, runtime,
   durable, `deathEpoch`, `lastDeathSeconds`, history,
   and movement — Portal persistence MUST NOT roll
   back current gameplay state; duplicate with the
   same token epoch already resolved and live pending
   `PortalUsed == true` returns `Duplicate` nil
   BEFORE validating the redelivered payload with
   exact zero mutation; an old completion for a
   definitively aborted attempt yields
   `ErrPortalAttemptMismatch` and never becomes
   Duplicate), the definitive owner abort primitive
   (first exact abort clears in-flight with pending
   unchanged and `portalEpoch` unchanged, for later d2b
   use ONLY when it knows no authoritative Store
   mutation was accepted/executed; repeated exact
   abort idempotent no-op; abort MUST NEVER undo a
   successful Portal, clear `PortalUsed`, or
   raise/lower cost; same token already succeeded
   yields `ErrPortalAttemptMismatch`), the SAME
   `Engine.ingress` mailbox typed completion/abort
   commands with frozen-before-publication payloads
   and identical admission semantics
   (pre-cancel context error, not-running
   `ErrEngineNotRunning`, full-mailbox
   `ErrSimIngressFull`, post-admission caller cancel
   does not retract, capacity-1 result channels),
   respawn release during the attempt (begin while
   `AwaitingRespawn`, release to `Alive`, later exact
   completion succeeds with life staying `Alive`),
   normal gameplay during the attempt (Portal MUST
   NOT reuse the death life-state gate: no
   `DeathPersisting`/`AwaitingRespawn` transition at
   begin; an `Alive` player stays `Alive` with
   ordinary gameplay accepted), and the hydration
   serialization (while in flight,
   `PlayerInstallRecoveredPendingDeath` rejects with
   `ErrPortalAttemptInFlight` after its existing
   entity/resident-player/`Alive` checks but before
   payload validation/install, preserving the frozen
   d1 error precedence with no partial hydration).
   d2a owns ONLY the victim pending-death transition
   planning/correlation: it does NOT spawn a world
   `CorpsePortal`, charge caster mana, perform spell
   targeting, resolve corpse world existence, send
   spell result packets, move the victim through the
   portal, trigger `LeaveHold`, or apply death
   penalties — those belong to later spell/world/
   gateway integration, and the caller invokes this
   owner operation only after upstream gameplay has
   resolved the valid target/cast facts.

    T5c3d2b1 (depends on T5c1 + T5c3d2a;
    `internal/sim` only) owns ONE generic Store-independent
    Saver reservation primitive for active-player Portal
    persistence. A successful reservation represents the
    exact immutable participant key set in canonical key
    order, exclusive ownership of each EXISTING Saver
    per-key gate, and one already-allocated critical dirty
    generation per participant. It carries NO Store value,
    Portal value, PG handle, pre-gate revision guess,
    SnapshotWrite, or gameplay payload. `ReserveCriticalSet`
    is non-blocking: it try-acquires every existing gate
    in canonical order and on ANY unavailable gate
    releases all already-acquired gates and returns the
    stable busy error (`ErrCriticalSetReservationBusy`,
    matched with `errors.Is`) with zero generation
    allocation and zero reservation metadata. The
    generation is allocated at Reserve time (`entry.seq++`
    remembered as the reserved generation; no second
    allocation at Execute); any later `MarkDirty`
    receives a newer generation. On valid Execute success
    only pending snapshots with `gen <= reservedGeneration`
    may be superseded while every newer pending snapshot
    MUST survive. The reservation holds the SAME existing
    Saver gates from successful Reserve until exactly one
    of Execute completion, Cancel, or pre-callback Execute
    failure, so no later `WriteThrough`, ordinary
    `WriteCriticalSet`, `ResolveReconciled`, or another
    reserved critical set can overtake the captured Portal
    state, while `MarkDirty` (which needs no gate) keeps
    working. `Untrack` MUST reject a reserved key with the
    existing `ErrSaverUntrackDirty` domain. Cancel while
    Reserved clears metadata, releases every held gate
    exactly once, leaves revision/pending unchanged, and
    never rolls `seq` backwards (repeated Cancel is a
    no-op; Cancel after Execute began is a no-op). Execute
    captures CURRENT known revisions under `s.mu` before
    the callback (execution-time expected revisions, never
    a stale pre-gate sample), transitions entries
    reserved -> inflight with no `seq++`, and on callback
    error or malformed success preserves the exact
    existing `WriteCriticalSet` conservative semantics
    (block participants, clear no pending, preserve cause
    plus `ErrSaverReconcileRequired` /
    `ErrSaverRevisionInvariant`). Existing
    `WriteCriticalSet` behavior stays byte-for-byte
    compatible (no earlier generation reservation). No
    Store, no persist, no Portal executor, no PG, no
    recovery, no d2a owner behavior change, no gameplay
    gating on `portalInFlight`.

    Readiness correction (binding, frozen v0.3.54):
    generation reservation alone is INSUFFICIENT for
    active-player Portal persistence. The Portal capture
    is produced on the sim owner BEFORE the off-owner
    worker reaches the critical write, so a newer
    complete Character snapshot `C1` marked dirty after
    the `C0` capture would receive a generation AFTER a
    late-allocated critical generation and could be
    incorrectly superseded on success; worse, another
    Character write could persist newer `C1` before the
    Portal worker obtains the Saver gate, letting the
    Portal later persist OLD `C0` at the newer revision.
    Therefore future Portal persistence requires BOTH
    (A) reserving the critical generation at owner
    Prepare time AND (B) reserving/holding the existing
    Character Saver gate at owner Prepare time until
    Portal execution or cancellation. The reservation
    MUST be non-blocking: if the gate is currently owned,
    Portal Prepare fails, the owner attempt never starts,
    and the caller may retry later.

    T5c3d2b2 (depends on T5c3d2a + T5c3d2b1 + T5b2a +
    T5c2a + T5c2b; frozen v0.3.55) owns the bounded
    off-owner Portal persistence execution contract:

    Activation refinement (binding, frozen v0.3.55): the
    d2a work-reservation interface refines ONLY Portal
    activation to `ActivatePortalOfLifeWork() error`. After
    successful Prepare, `ErrPortalExecutorQueueFull` is
    impossible (the held queue permit proves queue
    capacity). An Activate error is definitive
    pre-publication: the job was NOT published, Store has
    NOT been called and will NEVER be called by this
    reservation, and the concrete reservation has already
    released/cancelled its queue permit + Saver critical
    reservation. `PlayerOrchestratePortalOfLife` handles it
    in the same owner turn: clear `portalInFlight`, clear
    the private attempt, leave pending and all gameplay
    state unchanged, KEEP the incremented `portalEpoch`
    consumed (never decrement/reuse, so stale tokens can
    never later become valid), and return the activation
    error. No typed abort ingress is used for this
    same-owner-turn failure. No other d2a semantics
    change.

    Portal executor (binding, frozen v0.3.55): one
    separate bounded Portal executor in
    `internal/persist` with fixed worker count, bounded
    queue, explicit one-shot `Run`, no goroutine per
    Portal, no unbounded queue, no second completion
    queue, and non-blocking capacity reservation. Queued-
    but-not-started work never enters Store after
    cancellation; second concurrent `Run` reports
    already-running; second sequential `Run` reports
    shutdown. Stable persist-domain sentinels matched
    with `errors.Is` (executor not-running / queue-full
    / shutdown / already-running / invalid, reservation
    canceled / not-prepared, `ErrPortalCommitUnproven`);
    sim Portal gameplay errors are never reused for
    executor lifecycle failures.

    Store seam (binding, frozen v0.3.55): the narrow
    `PortalExecutionStore` interface
    (`CommitPortalOfLife` + `LoadDeathCharacterRecovery`,
    proven satisfied by `*store.PGStore`) with no
    unrelated death-entry/item persistence dependency.
    Owner sink (binding, frozen v0.3.55): the existing
    typed d2a owner ingress only
    (`EnqueuePortalOfLifeCompletion` +
    `EnqueuePortalOfLifeAbort`, proven satisfied by
    `*sim.Engine`); the worker NEVER mutates a live sim
    entity directly and there is no CharacterID fallback.

    Reservation + Prepare (binding, frozen v0.3.55):
    `ReservePortalOfLife` owns exactly one future queue
    slot (not-running vs queue-full semantics; running
    jobs hold no permit). Prepare does bounded CPU /
    in-memory work only, in required order: validate/map/
    freeze the capture, then acquire
    `Saver.ReserveCriticalSet` for the character root;
    only if BOTH succeed is the reservation prepared
    (owning the queue permit + frozen work + live Saver
    critical slot, per the v0.3.54 rule). Mapping
    failure and Saver reservation failure (including
    busy / reconcile-required / revision-invariant)
    release the queue permit, terminalize the
    reservation, and return the cause with zero Store
    calls. A pure additive sim helper
    `ClonePortalOfLifeCapture` reuses the existing
    private freezing rules with no entity mutation.

    Mapper (binding, frozen v0.3.55):
    `MapPortalOfLifeCapture` returns the ZERO request on
    every error. Character mapping: ID from the token,
    `ExpectedRevision = 0` placeholder, Karma/Flags/
    Spells/Skills/Advancement as the complete CURRENT
    captured durable state, position as CURRENT capture
    position in millimeters, Vitals as JSON of CURRENT
    capture vitals, `CorpseID` from the target,
    `ProposedCost` from the proposal (never persist
    `ExpectedEffectiveCost` directly). Validation:
    nonzero token, valid position/vitals/advancement/
    durable domains, valid `PendingBefore` with
    `PortalUsed == false`, non-nil `CorpseID` equal to
    the target, target > 0, proposed cost 5..80, and
    `ExpectedEffectiveCost == ReducePendingDeathCost(
    PendingBefore.EffectiveCost, ProposedCost)`. The
    mapped request is deep-frozen (Vitals, Advancement,
    Spells, Skills; no caller aliases) with
    `ExpectedRevision` staying placeholder until the
    reserved Saver callback.

    Activate/Cancel/result (binding, frozen v0.3.55):
    normal Activate publishes exactly one prepared job
    and never reports queue-full; repeated Activate is a
    no-second-publication no-op. Shutdown-before-
    publication cancels the Saver reservation, releases
    the permit, publishes nothing, calls Store zero
    times, and returns the shutdown error. Cancel before
    activation is idempotent (Saver cancel + exactly-once
    permit release + terminal canceled result, Store
    zero); cancel after publication is a no-op. The
    result channel (persist-local, buffered capacity 1,
    same channel every time after Prepare) never blocks
    worker progress.

    Execution + proof (binding, frozen v0.3.55): the
    worker releases the queue permit at dequeue, then
    executes exactly ONE reserved `Execute` callback
    (never ordinary `Saver.WriteCriticalSet`). Inside,
    the callback sets `ExpectedRevision = E` and calls
    Store AT MOST ONCE. Normal success requires
    `CharacterRevision == E+1` and `EffectiveCost ==
    ExpectedEffectiveCost`, then returns `E+1` with the
    pending-only completion built from the frozen
    capture (validated through the sim pending domain;
    no live gameplay state applied back). On ANY Store
    error — or an impossible nominal success — the
    callback performs read-only
    `LoadDeathCharacterRecovery` while still inside the
    held gate and proves the commit ONLY on: character
    root exactly `E+1` with semantic content equality
    (never raw JSON bytes), pending non-nil with exact
    character/death-time/cost/`PortalUsed == true` and a
    nil-or-exact corpse identity (nil valid: expiry may
    NULL it after commit). Proven lost-ack returns
    `E+1` normally (d2b1 success bookkeeping clears
    only `gen <= reservedGeneration`, preserves newer
    snapshots; NO `ReconcileSaver` / `ResolveReconciled`
    / Store replay) and delivers the completion built
    from the recovered pending. Unproven/recovery-failed
    paths return the callback error (semantic mismatch
    wraps `ErrPortalCommitUnproven`, original Store cause
    preserved) with the Saver conservatively blocked, no
    completion, no Store replay, and NEVER a typed abort
    once Store was invoked.

    Abort + delivery + shutdown (binding, frozen
    v0.3.55): typed owner abort is permitted ONLY when
    Store was NEVER invoked (queued shutdown discard,
    pre-`Execute` cancellation, pre-callback `Execute`
    failure) via `EnqueuePortalOfLifeAbort` with the
    frozen token (`Aborted`/`Duplicate` both success),
    delivered on a short bounded executor-owned
    non-cancelled context with `ErrSimIngressFull`-only
    retry and no goroutine per abort. Success completion
    delivery (`Applied`/`Duplicate` success) retries
    `ErrSimIngressFull` on the same worker with no Store
    replay and no second recovery; engine-stop/mismatch/
    validation errors are terminal with PG authoritative
    for reconnect. Shutdown stops reservations, discards
    queued jobs (permit + Saver cancel + Store zero +
    definitive abort + terminal result), lets a running
    callback observe cancellation (never aborting solely
    on cancellation once Store was invoked), and strands
    no waiter/worker. The existing public `persist`
    `CommitPortalOfLife` T5c2b adapter behavior is
    unchanged and stays off the reservation path. No
    Underworld-exit penalties.

    Future d2b2 binding rule (binding, frozen v0.3.54):
    the concrete Portal reservation's successful
    `PreparePortalOfLifeWork(capture)` MUST own, before
    returning success: (1) one bounded Portal executor
    queue permit, (2) the frozen/mapped Portal work, (3)
    one reserved Character Saver critical slot from
    d2b1. The Saver reservation MUST already hold the
    Character's EXISTING per-key Saver gate plus the
    generation corresponding to the owner capture before
    d2a performs `portalEpoch++`, `portalInFlight =
    true`, and `ActivatePortalOfLifeWork()`. Therefore
    after Prepare success no later `WriteThrough`, no
    later `WriteCriticalSet`, and no later
    `ResolveReconciled` can overtake the prepared Portal
    operation on that Character. Meanwhile
    `Saver.MarkDirty(...)` MUST remain non-blocking and
    allowed: every `MarkDirty` after reservation receives
    `generation > reservedGeneration` and MUST survive
    Portal success. This ordering applies equally to
    normal `CommitPortalOfLife` success and proven
    lost-ack success.

    Future d2b recovery rule (binding, frozen v0.3.53,
    refined v0.3.54): for Portal, DO NOT copy the c3c3b
    post-error `WriteCriticalSet` returns
    reconcile-required, then `ReconcileSaver`, then
    `ResolveReconciled` pattern for a proven lost
    acknowledgement. Reason: the Portal target may remain
    gameplay-active while PG I/O runs,
    `ResolveReconciled` discards ALL pending Saver
    snapshots, and a newer Player snapshot may have
    arrived during the Portal attempt. Future d2b2 MUST
    instead use this pattern: the reserved critical
    slot's execution operation owns the already-held
    Character gate; the callback receives the exact
    execution-time expected revision E;
    `Store.CommitPortalOfLife` runs exactly once; on
    Store success the callback succeeds normally by
    returning revision E+1; on an ambiguous/error Store
    result, while still INSIDE the already-reserved
    critical callback and while the Character Saver gate
    remains held, perform a read-only
    `LoadDeathCharacterRecovery` into worker-local
    values; if the materialized state PROVES this Portal
    committed, the callback returns normal success
    revision E+1, so the d2b1 success bookkeeping
    advances known to E+1, clears ONLY pending snapshots
    with `gen <= reservedGeneration`, and PRESERVES every
    newer pending snapshot `> reservedGeneration`;
    otherwise the callback returns error, the Saver
    remains reconcile-blocked with no success completion
    and NO Store replay. Future d2b2 MUST NOT call
    `ReconcileSaver` / `ResolveReconciled` after a
    PROVEN Portal lost-ack. Exact operational recovery
    beyond a failed proof remains fail-closed and is not
    part of d2b1. This rule is frozen here because it
    materially affects the d2a attempt lifecycle; it is
    NOT implemented in d2a.

    T5c3d3a (depends on T5c3d1 + T5c3d2a + T5c3d2b2 +
    T5a; `internal/sim` only) owns the actual
    authoritative Underworld `LeaveHold` penalty owner
    attempt: the owner-local `LeaveHold` event (NOT C→S
    120 `respawn_ack`, NOT Portal use, NOT ordinary
    movement input; T5c4 owns opcode 120 transport),
    narrowly resolved `UnderworldExitResolvedInput`
    (`DefaultDeathCost` 1..100 + `FrenzyActive` bool
    only — pending cost, still-newbie, murderer,
    stamina, vitals, and spell/skill inputs are
    derived from the live entity, never
    caller-supplied), source flag interpretation over
    the authoritative `PlayerDurableState.Flags`
    (`MURDERER = 0x000002`, `OUTLAW = 0x000008`,
    `HAUNTED = 0x000100`, `TUTORIAL = 0x000800`;
    murderer means `Flags & 0x000002 != 0`,
    still-newbie means `Flags & 0x000800 == 0`;
    successful-plan application clears `0x000008`
    when `ClearOutlaw` and `0x000100` when
    `ClearHaunted`, preserving every unrelated bit;
    murderer is NEVER cleared by `ReevaluatePK`,
    which stays a future justice hook, as `QuitGuild`
    stays a future guild hook), exactly one
    `PlanDeathPenalties` call with the injected
    deterministic owner RNG per live attempt (existing
    T5a planner and binding order unchanged: frenzy
    clears haunted only; full cost clears outlaw +
    re-evaluates PK + clears haunted; newbie
    non-murderer scales cost/3 with no HP roll, else
    the HP d100; post-HP guild-quit classification;
    murderer -2 else -1; spells then skills in exact
    current order with stamina then cost rolls), the
    exact complete post-penalty `PlayerVitals`
    (`plan.VitalsAfter`) + `PlayerDurableState`
    (deep clone, flag clears, per-loss `Kind + ID`
    application with `FromAbility` match, order/
    membership/`AtrophyFlag` preserved, still
    validating), the new appended (never renumbered)
    player life state
    `PlayerLifeDeathPenaltyPersisting` (frozen plan,
    persistence result not yet owner-applied;
    ordinary gameplay mutation/input rejects it
    through the existing active-player gate; `Step`
    performs no movement translation and no
    health/mana/rest timer mutation while
    preserving movement state, deadline slots,
    runtime inputs, stomach anchor, position, and
    history sampling), the per-entity ephemeral
    `penaltyEpoch` + private frozen `penaltyAttempt`
    (independent of `deathEpoch`/`portalEpoch`/Saver
    revision/`OpID`/session/`NetEntityID`; handoff
    preserves, removal discards, fresh re-add starts
    at zero; wrap is stable
    `ErrDeathPenaltyAttemptExhausted` with zero
    mutation and zero RNG), the Store-independent
    `DeathPenaltyWorkProvider`
    (`ReserveDeathPenaltyWork(characterID)`) /
    `DeathPenaltyWorkReservation`
    (`Prepare`/`Activate`/`Cancel`, no
    Store/persist/revision/result-channel types)
    interfaces, the canonical first-attempt order
    (frozen v0.3.57; the v0.3.56 Prepare-while-Alive
    order is superseded because it lets a post-RNG
    Prepare failure return to `Alive` for a reroll,
    violating the no-reroll invariant frozen below):
    1. structural validation with zero mutation and
    zero RNG; 2. provider Reserve in the same owner
    turn, synchronously/non-blockingly owning the
    queue permit + Saver critical slot, with
    reservation failure consuming zero RNG and
    mutating nothing (life stays `Alive`, pending
    unchanged, no epoch consumed); 3. exactly one
    `PlanDeathPenalties` using the owner RNG; 4.
    build/deep-freeze the complete exact
    `DeathPenaltyCapture` with complete POST-penalty
    vitals/durable, PRE-consumption `PendingBefore`,
    position, token, and plan — future Store mapping
    MUST use `PendingBefore.EffectiveCost` as
    `ExpectedPendingCost`, NEVER `Plan.ScaledCost`;
    5. consume `penaltyEpoch`, install the private
    frozen attempt, and transition life to
    `PlayerLifeDeathPenaltyPersisting` BEFORE any
    remaining fallible Prepare/Activate operation;
    6. `PrepareDeathPenaltyWork` with the exact frozen
    capture; 7. `ActivateDeathPenaltyWork` in the
    same owner turn. Prepare is no longer "Prepare
    while Alive". Once the first death-penalty RNG
    draw has occurred for an accepted LeaveHold
    event, NO subsequent fallible persistence
    preparation or publication failure may return
    the player to an ordinary Alive state from which
    the event can be replanned/rerolled.), lock-on-
    Prepare/Activate-failure (a Prepare or Activate
    error after the attempt was installed
    Cancels/releases whatever reservation ownership
    is still appropriate, with NO Store call when
    pre-publication, and KEEPS life locked
    (`PlayerLifeDeathPenaltyPersisting`), the exact
    frozen capture/plan, the consumed epoch, pending
    unchanged, and `persistenceActive == false` — no
    unlock, no reroll; deliberately different from
    Portal), exact-plan
    retry without RNG (`PlayerRetryDeathPenaltyPersistence`
    reuses the exact frozen capture, never calls the
    planner, never reads RNG, never increments the
    epoch), the definitive pre-Store retryable owner
    notification (`PlayerMarkDeathPenaltyPersistenceRetryable`
    flips `persistenceActive` true -> false only,
    `Applied` first then idempotent `Duplicate`;
    a Store-crossed path MUST NEVER call it), the
    typed same-mailbox retryable/completion ingress
    (existing 256-command mailbox, no second mailbox,
    no closures, result channels buffered capacity
    1), and the token-only success completion
    (`PlayerAcceptDeathPenaltyCompletion`, frozen
    v0.3.57: install the exact stored post-penalty
    Vitals, install the exact stored post-penalty
    Durable state, run the existing owner-local
    `reconcileHealth` at the current tick, then clear
    pending/the private attempt and return life to
    `Alive` — preserving position, identities,
    epochs, `lastDeathSeconds`, runtime inputs,
    mana/rest deadline slots bit-identically, and
    history, with no RNG, no `commitVitals`, no
    `PlayerVitalsObserver` event, no mana
    reconciliation, no rest reconciliation, no
    runtime-input replacement, no stomach re-anchor,
    and no movement reset. The frozen
    `reconcileHealth` rule is binding (health slot
    absent: `HP != MaxHP && HP > 0` arms from the
    current tick, otherwise stays absent; health slot
    present: `HP == MaxHP` cancels, otherwise KEEPS
    the exact existing due), so a MaxHP loss can
    legitimately arm/cancel/persist the health slot
    while mana/rest stay bit-identical; a plan with
    no MaxHP change MUST NOT spuriously restart an
    existing health deadline;
    post-success same-token is a zero-mutation
    `Duplicate` unless a NEW pending death exists;
    mismatch/ABA follow the existing
    not-found/handoff/mismatch conventions with no
    `CharacterID` fallback). Serialization: Portal
    begin, pending hydration, and respawn release all
    reject `PenaltyPersisting`, so no pending state
    can change underneath the frozen attempt. Stable
    sim errors (`ErrDeathPenaltyUnavailable`,
    `ErrDeathPenaltyAttemptMismatch`,
    `ErrDeathPenaltyAttemptExhausted`,
    `ErrDeathPenaltyPersistenceActive`; `errors.Is`;
    no Store errors in sim). No Store, no PG, no Saver
    implementation, no queue/worker, no
    `CommitDeathPenalties`, no recovery, no lost-ack
    proof, no gateway/proto/session, no justice/guild
    runtime. C→S 120 remains NOT synonymous with
    `LeaveHold`. Serialization note (frozen v0.3.53,
    kept): T5c3d3a Underworld `LeaveHold` MUST NOT
    consume pending penalties while a Portal attempt
    against that pending death remains in flight.

    Why the split is mandatory (binding): death
    penalties persist a COMPLETE post-penalty
    `CharacterSnapshot` (vitals, flags, spells,
    skills) while atomically deleting `pending_deaths`,
    so the victim MUST be gameplay-quiesced for the
    authoritative attempt (a live pre-penalty snapshot
    could otherwise overwrite penalty effects); and
    `PlanDeathPenalties` consumes deterministic RNG in
    frozen order (HP, then spells, then skills), so a
    definite pre-Store failure MUST NOT unlock and
    reroll — the exact plan/capture is retained and
    infrastructure retry reuses it until it commits
    and is owner-applied or the process/entity is
    discarded to authoritative reconnect recovery.

    T5c3d3b (depends on T5c3d3a + T5c3d2b1 + T5b2b +
    T5c2a + T5c2b; future) owns the bounded penalty
    persistence executor: the concrete bounded
    `PenaltyExecutor` implementing
    `DeathPenaltyWorkProvider` whose Reserve
    synchronously/non-blockingly owns one bounded
    queue permit PLUS one Saver `ReserveCriticalSet`
    slot for the Character BEFORE returning success
    (inside the sim owner turn, before RNG; failure
    releases partial ownership with zero RNG and zero
    owner mutation — differing from Portal, whose
    concrete reservation acquires the Saver slot in
    Prepare, because d3a cannot afford an
    infrastructure failure after consuming rolls),
    the CPU-only Prepare (map + freeze only, no Saver,
    no queue, no PG, no Store, no recovery), the Store
    mapper (complete post-penalty character,
    `ExpectedRevision = 0` placeholder,
    `ExpectedPendingCost =
    PendingBefore.EffectiveCost`), exactly one
    `CommitDeathPenalties` inside exactly one
    `CriticalSetReservation.Execute` callback with
    Store at most once, the in-held-callback
    read-only lost-ack proof (recovered revision `==
    E+1` exactly, semantic post-penalty content
    equality, `Pending == nil`; proven path returns
    `E+1` as ordinary reserved success with no
    replay/reconcile/resolve; unproven path is stable
    `ErrDeathPenaltyCommitUnproven` fail-closed with
    no success completion, no retryable notification,
    and no Store replay), the typed pre-Store-only
    retryable notification (only when the reserved
    callback was NEVER invoked; never unlocks, only
    enables exact frozen-capture retry — deliberately
    different from Portal's owner abort), and owner
    success completion/redelivery. No gateway. The
    already-frozen T5b2b transaction behavior is
    unchanged. No penalties are implemented here.

    Downstream graph (binding): T5c3d3a now depends on
    T5c3d1 + T5c3d2a + T5c3d2b2 + T5a; T5c3d3b now
    depends on T5c3d3a + T5c3d2b1 + T5b2b + T5c2a +
    T5c2b; T5c4 now depends on
    T5c3a + T5c3b + T5c3c1 + T5c3c2 + T5c3c3a + T5c3c3b +
    T5c3c3c1 + T5c3c3c2 + T5c3d1 + T5c3d2a + T5c3d2b1 +
    T5c3d2b2 + T5c3d3a + T5c3d3b + the
    existing M4 gateway/presence/fanout foundation;
    M5-T5-complete is the TWENTY-THREE-task set T5a + T5b1a +
    T5b1b + T5b2a + T5b2b + T5c1 + T5c2a + T5c2b + T5c3a +
    T5c3b + T5c3c1 + T5c3c2 + T5c3c3a + T5c3c3b +
    T5c3c3c1 + T5c3c3c2 + T5c3d1 + T5c3d2a + T5c3d2b1 +
    T5c3d2b2 + T5c3d3a + T5c3d3b + T5c4
    (M5-T7 wording/task index updated accordingly).
    After this task T5c3d3a, T5c3d3b, T5c4, T6, T7,
    and the M5 exit stay `[ ]`.

    #### 9.5.1l M5 death wire/state integration + reconnect (T5c4, frozen v0.3.58)

    This section freezes the exact T5c4 transport/reconnect
    contract found by the v0.3.58 pre-implementation audit. It
    supersedes the T5c4 paragraph of §9.5.1 for the contract
    only; no task is split, M5-T5 stays TWENTY-THREE tasks,
    and every dependency, Store transaction, Saver rule, and
    sim lifecycle sentence of §9.5.1–§9.5.1k stays frozen.

    Binding semantic distinction (repeats §9.5.16 with
    implementation force): C→S `120 respawn_ack` !=
    Underworld `LeaveHold` != `ApplyDeathPenalties`.
    Opcode 120 only acknowledges/releases the immediate
    respawn transport/gameplay phase: on success the owner
    runs `PlayerReleaseRespawn` (`AwaitingRespawn -> Alive`,
    exact token) and NOTHING else. A 120 handler MUST NOT
    `PlanDeathPenalties`, invoke
    `PlayerOrchestrateDeathPenalties`, delete or mutate
    `pendingDeath`, invoke `CommitDeathPenalties`, run
    Portal-of-Life mechanics, or report that the player
    leaves the Underworld. For an Underworld-bound death the
    `PendingDeathRuntime` stays bit-identical across 120 and
    the live player continues in ordinary Underworld
    gameplay; delayed penalties happen only when the actual
    gameplay `LeaveHold` event fires (T5c3d3a/T5c3d3b own
    that event, T5c4 owns opcode 120 transport).

    L1. Authoritative 214 boundary (binding). S→C 214 is
    emitted exactly once per live death attempt at the
    successful owner transition into `DeathPersisting`
    (the `PlayerBeginDeathPersistence` /
    `PlayerOrchestrateImmediateDeath` Begin turn that
    increments `deathEpoch` and installs the
    `DeathAttemptToken`), because that turn is the only
    already-authoritative moment the death is real: HP
    being zero is a precondition, not the event, and the
    later Store commit / owner completion only confirm
    persistence. 214 MUST NOT be emitted from HP polling,
    from a Store transaction callback, or from a reconnect
    observing post-death durable state. Duplicate
    suppression is by live attempt: one live death attempt
    yields at most one 214 per active recipient/session
    epoch; persistence redelivery, completion `Duplicate`,
    and proven-lost-ack recovery MUST NOT produce a second
    214 for the same attempt. The audit found NO existing
    death fanout sink (only `MovementSink`,
    `MovementObserver`, `PlayerVitalsObserver` exist, and
    death paths deliberately emit no observer event), so
    T5c4 adds one narrow non-blocking gateway-observed
    death-begin presentation seam (same non-blocking /
    bounded / drop-counted discipline as the movement
    sink; it carries only already-authoritative identity,
    never gameplay authority). No polling, no second
    mailbox, no gameplay in gateway.

    L2. 214 recipients and NetEntityID mapping (binding).
    214 is sent to all currently-ready viewers of the
    victim entity, including the victim's controlling
    session when it currently sees the victim, using EACH
    recipient's current
    `PresenceRegistry.VisibleHandle(recipient,
    victimEntity)`. The wire `victim u32` is that
    recipient-local `NetEntityID` and is different per
    recipient when their mappings differ; `sim.EntityID`,
    `CharacterID`, database IDs, and array indexes MUST
    NEVER appear on the wire. Viewer IDs are copied under
    the Presence lock in deterministic (session-ID sorted)
    order and the lock is released before any outbound
    call. If a viewer mapping disappeared during fanout
    that recipient is skipped harmlessly; one failed/slow
    recipient fails closed alone and MUST NOT corrupt,
    block, or reorder another recipient's delivery.

    L3. Authoritative 215 boundary (binding). S→C 215 is
    sent only AFTER the immediate-death persistence
    completion has been accepted by the sim owner
    (`DeathCompletionApplied`, player now
    `AwaitingRespawn`), because only the accepted owner
    snapshot carries the authoritative post-death
    position. 215 carries exactly that accepted position
    through the existing `gateway.WirePosition`
    conversion. The gateway MUST NOT recompute the spawn,
    MUST NOT query PG, and MUST NOT use any pre-completion
    position. `Duplicate` completions produce no second
    215. A `Duplicate` 215 recovery case is NOT frozen:
    missing-delivery recovery is reconnect/full baseline,
    never a duplicate 215.

    L4. 214/215 ordering (binding). For the victim session
    the 214 for a death epoch is admitted to the critical
    lane before the 215 for the same epoch, and the
    existing per-session critical FIFO (never a second
    ordering system) guarantees the client observes 214
    before its corresponding 215. If 214 cannot be
    queued/written because the session is already
    dead/slow/disconnected, the authoritative death
    lifecycle and durable persistence are NOT rolled back;
    reconnect/full baseline is the recovery mechanism.

    L5. Post-death teleport AOI reconciliation (binding).
    The accepted owner completion relocates the entity to
    a resolved newbie-home or Underworld position, which
    is NOT ordinary walking movement. Immediately after
    the accepted completion, the T5c4 composition
    synchronizes the Presence center with the new
    authoritative cell (`UpdateCenter`), reconciles the
    victim's visible set, retires old-cell viewer
    mappings, and creates new-cell viewer mappings using
    the existing `FanoutRuntime` / `PresenceRegistry`
    primitives (same create/remove/throttle machinery as
    movement fanout). No synthetic movement intent, no
    `SubmitMove`, no client-supplied position, no
    dependence on a future movement tick, no goroutine
    per teleport, no second viewer map. Stale queued 205
    state for the victim is cancelled through the
    existing `CancelState` path before the removal leg
    (same discipline as the 206 path). Because the audit
    found no teleport/relocation fanout control (fanout
    knows only movement/bootstrap/remove events), T5c4
    adds one narrow relocation control on the existing
    fixed fanout control machinery carrying only the
    already-accepted entity + position; its shape is
    frozen here as control-only and carries no gameplay.

    L6. 120 correlation (binding). The wire 120 payload is
    empty, so the gateway owns one ephemeral respawn
    correlation per live session/presence epoch,
    established ONLY when the exact 215 for an accepted
    death is admitted to that session's critical lane,
    carrying `{session ID, EntityID, CharacterID,
    DeathAttemptToken}`. Required invariants: an old
    session can never release a replacement entity; an
    old death can never release a newer death; no
    `CharacterID`-only fallback; `EntityID` ABA is
    impossible because sim `EntityID`s are never reused
    within an engine lifetime AND the epoch must match
    exactly; a new session epoch inherits no ack
    correlation (takeover/fresh connection starts with
    none). An exact duplicate 120 (same live session +
    same admitted token) is safely idempotent via the
    owner's `Duplicate` path.

    L7. Typed respawn-release owner ingress (binding).
    T5c4 adds the additive typed same-mailbox command,
    conceptually `EnqueuePlayerReleaseRespawn(ctx,
    sim.DeathAttemptToken) (EntitySnapshot,
    RespawnReleaseDisposition, error)`, wrapping the
    existing owner-local `PlayerReleaseRespawn`. Same
    `Engine.ingress` mailbox, capacity-1 result, frozen
    immutable value payload, unchanged pre-admission
    context semantics, post-admission caller cancellation
    does not retract, and the owner-local
    `PlayerReleaseRespawn` remains the only mutator. No
    direct gateway mutation, no new mailbox, no closure
    ingress. This extends §5.2.10 by one typed command
    kind (no other §5.2.10 sentence changes).

    L8. 120 error mapping (binding). Malformed 120 payload
    (existing `DecodeRespawnAck` failure) -> `202
    protocol_error`; rate-gated denial stays upstream in
    `GameplayIngressHandler` (`202 rate_limited`, death
    handler never runs, no second intent charge);
    temporary sim ingress saturation
    (`ErrSimIngressFull`) -> `202 retry`; missing/diverged
    sim entity (`ErrEntityNotFound`,
    `ErrCellHandoffRequired`) -> internal fail-closed
    (never `invalid_handle`, never silent success);
    stale/wrong correlation (unknown session, epoch or
    identity mismatch) -> `202 protocol_error`
    fail-closed, while an exact duplicate of the live
    token takes the idempotent `Duplicate` silent-success
    path. The Server lifecycle table is NOT duplicated:
    non-`IN_WORLD` 120 never reaches the handler
    (`202 bad_state` upstream, unchanged).

    L9. Disconnect before 120 (binding). The ephemeral
    ack requirement is never durable. If the client
    disconnects after death persistence / 215 admission
    but before 120, the live entity (if still present)
    stays `AwaitingRespawn`; no old-socket 120 is
    required or accepted afterward. Old queued 214/215
    frames are never replayed. Reconnect is always a
    fresh connection: new WS, hello, fresh enter_world,
    fresh full baseline (§L11).

    L10. Reconnect authoritative bootstrap (binding). The
    audited `WorldSessionRuntime.PrepareEnter` path
    stages through generic `EnqueueAddEntity`, which is
    death-blind: it cannot reconstruct a PLAYER entity
    with `CharacterID`/vitals/durable/pending state.
    T5c4 therefore replaces the world-entry staging for
    gameplay characters with a typed player bootstrap
    built from current authoritative materialized state:
    `CharacterID`, authoritative persisted position,
    `PlayerVitals`, `PlayerVitalsRuntimeInputs`,
    `PlayerDurableState`, and the authoritative
    `PendingDeathRuntime` when present. Forbidden on
    reconnect: replaying old 214/215, recreating an old
    `DeathAttemptToken`, persisting `PlayerLifeState` /
    `deathEpoch` / `portalEpoch` / `penaltyEpoch`,
    inventing a pending death when PG says nil,
    discarding a pending death when PG says present. A
    fresh entity receives fresh ephemeral lifecycle
    state. The frozen fresh reconnect life state is
    ordinary `Alive` gameplay at the persisted
    authoritative location with `PendingDeathRuntime`
    hydrated exactly when durable state contains it,
    because `AwaitingRespawn`, portal/penalty in-flight
    flags, attempt tokens, and the old transport ack
    belong to the old live entity/session epoch and are
    not durable.

    L11. Recovery source / dependency direction (binding).
    The gateway MUST NOT import `internal/store`, pgx,
    sqlc, or implement death persistence. T5c4 freezes
    one narrow injected seam, conceptually
    `gateway.PlayerBootstrapLoader` returning an
    already-resolved sim-domain bootstrap value
    (`CharacterID`, position, vitals, runtime inputs,
    durable, optional pending — sim types only, no
    Store-domain snapshot leaks into gateway), with the
    concrete adapter living OUTSIDE gateway in
    `internal/persist` over the existing
    `LoadDeathCharacterRecovery` read (plus the existing
    character vitals/durable materialization the adapter
    already understands). This explicitly widens the
    T5c4 task scope to that one narrow persist adapter —
    no other scope expansion is frozen here:
    `character.Descriptor` is NOT widened, no migration,
    no query, no generated-code change. The adapter maps
    Store-domain recovery into the sim-domain bootstrap
    value and performs no gameplay, no RNG, no Portal
    calculation, no penalty planning.

    L12. Pending hydration atomicity (binding). The audit
    proved separate `AddPlayerEntityWithDurableState`
    then `PlayerInstallRecoveredPendingDeath` can expose
    an observable `Alive`-without-pending intermediate
    when durable recovery says a pending death exists.
    T5c4 therefore adds one narrow additive typed owner
    bootstrap, conceptually
    `EnqueueAddPlayerEntityWithRecovery` carrying only
    already-resolved sim-domain values (no `store`
    types, no PG, no lookup inside the owner), validated
    before `EntityID` consumption per the existing
    creation rules. On failure: no half-created player,
    no lost pending state, no `CharacterID` binding
    leak. This extends §5.2.10 by one further typed
    command kind (no other §5.2.10 sentence changes).

    L13. Portal / penalty crash states (binding).
    Ephemeral attempt tokens and in-flight booleans do
    not survive entity removal/restart. Reconnect derives
    authoritative state from materialized durable state
    only: durable Portal commit reflected in
    `pending_deaths` reconnects with that exact pending
    state hydrated; durable penalties commit (pending row
    deleted) reconnects with `Pending == nil` and the
    post-penalty vitals/durable; unproven persistence
    (Saver blocked, commit ambiguous) is never guessed
    from old process-local state — the fresh process
    loads authoritative PG. `persist` remains responsible
    for reconciling Saver metadata; the T5c4 bootstrap
    simply loads authoritative materialized state.

    L14. Takeover / session-replacement races (binding).
    An old session's 214/215/120 MUST NEVER mutate or
    release the replacement session's entity. Presence
    session/entity mapping plus exact
    `DeathAttemptToken` correlation is sufficient; no
    `CharacterID`-only fallback exists. Takeover drops
    the old session's respawn correlation; the
    replacement session establishes its own only via a
    fresh 215 admission for a live attempt it controls.

    L15. Critical transport failure (binding). 214 and
    215 are critical, non-coalescible state frames and
    use `TryCritical` for asynchronous fanout so
    sim/persistence workers never block on a socket: no
    blocking socket wait, per-session critical FIFO
    maintained, saturation closes only that recipient
    fail-closed, and authoritative sim/death/persistence
    state is NEVER rolled back because transport failed.
    Reconnect/full resync is the transport recovery
    mechanism. No goroutine per message, no
    death-specific outbound queue.

    L16. Codec compatibility (binding). The audit
    verified the existing `DecodeRespawnAck`,
    `proto.Death`, `proto.Respawn`, and
    `gateway.WirePosition` are sufficient: `proto`
    unchanged, `testdata/protocol` unchanged, no new
    opcode, no new death wire protocol, no respawn token
    on the wire, no message-version bump. An impossible
    authoritative position conversion is an internal
    fail-closed invariant, never a silent clamp.

    T5c4 production scope (binding): primarily
    `backend/voxilian/internal/sim` (L7 release ingress,
    L12 atomic bootstrap) + `backend/voxilian/internal/gateway`
    (death presentation/correlation runtime, 120 handler,
    214/215 fanout, post-death relocation control,
    player-bootstrap world entry) + the one narrow
    `backend/voxilian/internal/persist` bootstrap adapter
    of L11. No migration, no SQL, no sqlc query, no
    Store transaction change, no death-persistence
    rewrite, no new protocol, no `meridian59.md` change.

    #### 9.5.1m M5-T5c4 reconnect bootstrap completeness correction (frozen v0.3.59)

    This section corrects the v0.3.58 T5c4 reconnect
    materialization found defective on independent review:
    the frozen v0.3.58 adapter mapped character/spells/
    skills/pending but installed `Durable.Items == nil`
    for characters that own inventory in PostgreSQL (with
    no later hydration step before entity exposure), and
    reconstructed `PlayerVitalsRuntimeInputs` from
    hard-coded `EffectiveStamina = 10` /
    `EffectiveMysticism = 10` instead of the character's
    actual durable base stats. Both behaviors violate the
    L10 authoritative-state contract: a reconnect followed
    by an immediate-death capture would silently change
    death/drop behavior and persistence content. This
    section supersedes the L10/L11 materialization
    sentences only; every transport sentence of §9.5.1l
    (L1–L9, L12–L16), every §9.5.1–§9.5.1k Store
    transaction/Saver/sim-lifecycle sentence, and the
    sixteen-boundary enumeration stay frozen. No task is
    split, M5-T5 stays TWENTY-THREE tasks.

    C1. Complete reconnect bootstrap (binding). A
    successful reconnect bootstrap installs a COMPLETE
    authoritative `CharacterID`, authoritative persisted
    position, `PlayerVitals`,
    `PlayerVitalsRuntimeInputs`, `PlayerDurableState`,
    and the authoritative `PendingDeathRuntime` when
    present. For `PlayerDurableState`, COMPLETE means all
    fields required by the §9.5.1g live/death-capture
    contract, including the exact authoritative inventory
    item set per C2. It is forbidden for a reconnect
    loader to translate "durable inventory exists in PG"
    into `Durable.Items == nil` / empty merely because
    item aggregates use separate Store roots. The atomic
    L12 rule is unchanged: vitals, runtime inputs,
    complete durable shadow, and pending install together
    in one owner turn with no observable add-player-then-
    hydrate-inventory window.

    C2. Inventory membership (binding). `Durable.Items`
    is exactly the directly character-owned carried
    inventory: every `item_locations` row with `kind = 0`
    AND `character_id` equal to the reconnect character,
    in ascending `item_instances.id` order. Each element
    maps the exact authoritative root content plus its
    location slot: `ID` (item id), `ProtoID` (immutable
    item root proto), `Qty`, `Hits`, `Enchants`,
    `Slot` (location slot label). Excluded: `kind = 1`
    ground, `kind = 2` corpse, `kind = 3` vault, and
    `kind = 4` container-contained items. Those locations
    are unrepresentable in the frozen
    `PlayerInventoryItemState` shape (no
    `ContainerItemID` / `CorpseID` / vault / position
    fields) and they are not carried inventory: the
    accepted death capture/drop code resolves carried
    items by capture index against `Durable.Items` in its
    exact authoritative order. The ascending-`ItemID`
    enumeration order mirrors the §9.5.1b deterministic
    recovery order; downstream code MUST NOT re-sort —
    caller-owned order is authoritative.

    C3. Bootstrap recovery read (binding). The v0.3.58
    `LoadDeathCharacterRecovery` snapshot (character
    root, spells, skills, optional pending death) cannot
    by itself produce a complete `PlayerDurableState`
    and is NOT widened: it stays the frozen
    death-reconciliation shape. T5c4 instead freezes one
    dedicated read-only Store loader, conceptually
    `LoadPlayerBootstrapRecovery(...)`, returning a
    T5c4-specific Store-domain recovery value containing
    only what the bootstrap requires: the character root
    fields the adapter maps (position, vitals, karma,
    advancement, flags, durable base `stamina` and
    `mysticism`), spells, skills, the optional
    `pending_deaths` row, and exactly the C2 inventory
    item roots + locations. The complete read observes
    one coherent materialized PG snapshot: ONE
    `REPEATABLE READ` / `READ ONLY` transaction covering
    all of the above (the existing recovery-transaction
    shape). No writes. No Saver operation. No gameplay.
    No RNG. No Portal or penalty calculation. A
    soft-deleted character is rejected (never
    resurrected). Every error returns the zero value: a
    fresh entity is never built from partial recovery.

    C4. Query audit and authorization (binding). The
    audit found no existing sqlc query that enumerates
    the C2 inventory shape: `items_corpses_banks.sql`
    carries only per-ID reads (`GetItemInstanceByID`,
    `GetItemLocationByItemID`), inserts, and the
    location upsert. This section therefore authorizes
    exactly one minimal read-only sqlc query,
    conceptually `ListCharacterInventoryItems`, returning
    `(id, proto, qty, hits, enchants, slot)` for the
    `kind = 0` rows of one character in ascending item-id
    order (join of `item_instances` to `item_locations`).
    No migration is necessary (existing primary key plus
    `item_locations_character_corpse_idx` cover the
    read). No write query. No generic item-query API
    beyond the reconnect requirement. This supersedes
    the L11 "no query, no generated-code change" sentence
    for exactly this one read-only query; the "no
    migration" sentence stands.

    C5. Runtime-input recovery (binding). Fresh reconnect
    resolves `PlayerVitalsRuntimeInputs` from the
    character's actual durable base stats under the
    frozen §9.4b.14a composition
    `effective = bound(base + mod, 1, 70)`. The
    repository audit found no implemented stat-modifier,
    song, or content resolution system feeding this
    seam, so the currently implemented modifier is
    exactly neutral (`mod = 0`): `EffectiveStamina =
    bound(durable base stamina, 1, 70)` and
    `EffectiveMysticism = bound(durable base mysticism,
    1, 70)`. Durable base stats validate `1..50` at
    creation, hence already inside the `1..70`
    effective domain; the bound is still applied, never
    a fixed value. Hard-coded `10` / `10` (or any
    equivalent magic constant) is forbidden: a neutral
    modifier MUST NOT replace the character's actual
    base stat. All four power seams (`RestoratePower`,
    `RejuvenatePower`, `ManaFocusPower`,
    `InvigoratePower`) resolve to `0` (absent: no
    active-buff system exists, and none is invented)
    and `RestRecoveryMultiplier` resolves to `1`
    (ordinary: no room policy is invented). A later
    content-owning task supersedes this neutral
    composition without changing the seam shape.

    C6. Preserved transport rules (binding). No redesign
    of the 214 boundary, the 215 boundary, 214/215
    critical FIFO, recipient-local `NetEntityID`
    handling, post-death AOI relocation, 120 correlation,
    `120 != LeaveHold`, typed respawn-release ingress,
    fresh-reconnect-life `Alive`, old token/ack state not
    recovered, or `TryCritical` fail-closed semantics.
    Phase B is a narrow reconnect-materialization
    correction only.

    T5c4 corrected production scope (binding):
    `backend/voxilian/internal/store` (the one C4
    read-only query + the C3 loader, no migration, no
    writes) + `backend/voxilian/internal/persist` (the
    L11 adapter remapped onto the C3 snapshot with C2
    items and C5 runtime inputs) + tests proving the
    `PG inventory -> reconnect -> live
    PlayerDurableState.Items -> subsequent death
    capture` chain lossless. No Portal recalculation, no
    penalty RNG/replanning, no new protocol, no
    `meridian59.md` change.

  #### 9.5.2 Death disposition: avoided vs cheap vs normal (frozen)

Three dispositions, semantically distinct:

```text
Avoided — not a death: HP set to 1, regen recreated, special-item
          cheap-death activation, RETURN. No corpse, no drop, no
          Underworld, no kill record.
Cheap    — a real death (corpse IS created, death pipeline runs) with
          zero drop/penalty cost (DeathCost = 0): chaos/frenzy night,
          death in the newbie room range, newbie-honor string, or Token
          death. Advancement is NOT reset. Special-item forced loss
          (artifact re-entering circulation) still happens.
Normal   — real death with DeathCost = the settings-sourced default.
```

Avoided conditions (source `Killed` early-return; all RESOLVED inputs):
arena-and-in-play-and-not-arena-real-death; prison-room class;
safe-player-attack room. World/game-mode facts (frenzy night, room
newbie-zone membership, honor-string newbie status, carried-token,
safe-player-attack, arena state) arrive as RESOLVED booleans. T5a MUST
NOT assign `world.VolumeFlags` bits (no ROOM_SAFE_DEATH, no
ROOM_NO_COMBAT, no arena/newbie bits) and no source room IDs (e.g.
1010–1018) appear in pure mechanics; §5.3.5 remains the only volume-flag
authority and later live integration resolves these facts.

Sequencing freeze: the special-item forced-loss notification is emitted
(1) in the avoided branch, and (2) after cheap-death determination but
BEFORE the token check — so a Token death (which sets cheap) still loses
the artifact. A Token-triggered cheap death additionally carries a
separate caller-resolved token unuse/ground-relocation side effect:
the token is unused, its stored rest-threshold adjustment is undone on
the player, and the token is moved to the death room at the player's
death position — while the generic cheap `DeathDropPlan` remains
empty. Ownership is frozen: T5a's `TokenDeath` bool remains the pure
classification signal (no item object lookup in T5a); T5c/runtime
resolves the actual token item, its runtime unuse state, and the
resulting restored `PlayerVitals.Threshold`, building the complete
character/item durable snapshots; T5b1b atomically persists those
already-resolved snapshots together with the rest of immediate death
entry. No Token proto/catalog ID is hard-coded anywhere, and no
token-class lookup belongs in Store. The kill
record/broadcast is written for every real death (cheap included), after
the special-item block.

#### 9.5.3 Double-death guard

Source rejects a second death while `now < lastDeathTime + 2` whole
seconds (strict `<`; exactly +2 s proceeds). T5a exposes this as a pure
decision helper over (lastDeathSeconds, nowSeconds) plus the frozen
2-second constant; T5c later owns runtime gating on the deterministic
tick clock. No wall-clock timer in T5a.

#### 9.5.4 Corpse policy (constants and metadata only in T5a)

Frozen source facts (player corpses):

```text
decompose lifetime            = 600000 ms
initial pickup/no-steal period= 25000 ms (only the corpse's own player)
death-time scalar             = whole seconds (Portal-of-Life age input)
resurrected flag              = at most ONE Portal of Life per corpse
corpse identity/owner         = owning player + death position
```

Cheap real deaths create the SAME corpse (creation is unconditional for
real deaths). Corpse expiration does NOT cancel the pending Underworld
death state (a corpse may expire while its player is still dead;
Portal-of-Life then can no longer target it — §9.5.10). T5a exposes
these as immutable constants/plan fields ONLY: no corpse entity, no DB
row, no timer (T5b1 owns the corpse row; T5c owns expiry).

#### 9.5.5 Drop plan (resolved per-item policy inputs)

Normal death iterates the two flat inventory families in source order
(active-then-passive) and drops an item iff the room can accept it, the
room movement check passes, AND the item's resolved policy says
drop-on-death. Voxilian freezes the input contract:

```go
type DeathItemInput struct {
    Key             // opaque deterministic identity for plan output
    DropOnDeath     bool // resolved item policy (base true; shields/
                         // rings/keys/crystals/item-attribute vetoes false)
    ForcedCheapLoss bool // special-item artifact loss notification
}
```

No catalog lookup, no PG, no live inventory walk, no item classes, no
invented item IDs in T5a. Containers: source has NO nested player
inventory (two flat lists); the plan is exactly the ordered inputs — no
recursive descent is invented. The output plan preserves input order and
records per dropped item: drop destination (to-death-position; source
places normal death drops on the GROUND at the death square unmerged —
the player corpse and the dropped items are separate world objects),
and PK-protection metadata
WHEN the killer was a player:

```text
NeedsPKProtection bool   // killer was a player (resolved input)
PKProtectionDurationMs = 600000 (source PKPOINTER_TIME = 10*60*1000)
```

The PK-protection POLICY (non-PK-enabled players cannot pick the item up;
the victim always can) is frozen here; its STORAGE is frozen in §9.5.8a:
the dedicated `item_pk_protections` child of the item aggregate (NOT
`enchants` JSON). The generic cheap-death drop plan is empty but still
produces the special-item forced-loss flags; a Token death additionally
has the separate caller-resolved token unuse/ground-relocation side
effect frozen in §9.5.2 (never a generic drop-plan entry).

In Voxilian storage every normal-death drop is a ground placement at
the death position:

```text
item_locations.kind = 1
pos_x/pos_y/pos_z = death position
character_id = NULL, corpse_id = NULL, container_item_id = NULL,
vault_region = NULL, slot = NULL
```

Drops are NOT `kind = 2` corpse-contained placements using the
generated corpse ID. The generic `item_locations kind = 2` schema stays
valid for other corpse-contained item use cases; it is simply not the
normal player-death drop location. The Token special relocation ends at
the same ground death position and never gains PK protection merely
because the killer was a player: Token death is cheap and the generic
normal drop/PK path is skipped.

#### 9.5.6 Immediate advancement plan (normal death only)

Frozen source result (`player.kod` `Killed` normal-death branch) — FIVE
effects:

```text
1. advancement points -> 0
2. gain chance -> integer half, truncating toward zero
   (KOD `/` = C division; the value is usually negative)
3. ResetGainFlags
4. ResetAtrophyFlags (EVERY spell entry AND EVERY skill entry marked
   unused — `AtrophyFlag = true` for every spell and every skill,
   the Voxilian representation of the source negative/unused marker;
   the atrophy feature itself stays disabled)
5. advancement timer cancelled (`DeleteTimer(ptAdvancement)`;
   no active advancement deadline remains)
```

Cheap real death changes none of these: advancement points unchanged,
gain chance unchanged, gain flags unchanged, atrophy flags unchanged,
existing advancement timer/deadline unchanged. Avoided death never
reaches the plan.

`ResetGainFlags` source semantics (`player.kod`):

```text
poKill_target = $
clear PFLAG_DID_DAMAGE  (0x000010)
clear PFLAG_TOOK_DAMAGE (0x000020)
clear PFLAG_DODGED      (0x000040)
```

Voxilian ownership freeze: the three PFLAG bits are durable character
flag state; resetting them means clearing only mask `0x000070` while
preserving every unrelated character flag bit (conceptually
`characters.flags &= ^0x000070`, mapped by T5c3c2 — NOT implemented
here). `poKill_target` is ephemeral live combat state with NO durable
SQL/JSON representation: it is never encoded as a
CharacterID/EntityID/item ID inside `characters.flags`, advancement
JSON, or any other persisted field, and no live kill-target field is
added now. Future M5-T7 attack runtime MUST ensure a pre-death kill
target does not survive a Normal death.

The pure T5a plan carries the fifth effect as one explicit boolean
intent (`CancelAdvancementTimer`: Normal = true, Cheap = false) —
never a timer duration, `time.Time`, tick, deadline scalar, timer
handle, or nullable sentinel. `CancelAdvancementTimer == true` means
the resulting complete durable advancement state represents NO active
advancement timer/deadline: a Normal death MUST NOT persist the
pre-death advancement deadline (the pre-existing `adv_timer_due`
advancement JSON field stays as-is; its exact inactive JSON encoding
is T5c3c2's own freeze; no migration here). T5a creates no timer
handle and performs no mutation: it returns only immutable plan
intent.

#### 9.5.7 Immediate post-death vitals

Frozen branch order (real deaths only):

```text
frenzy death:   HP = MaxHP/2, Mana = MaxMana/2, Vigor = 100
ordinary death: HP = 1, Mana = 1, Vigor = bound(Vigor/4, 0, 50)
                then vigor normalization bound 1..200 (0 becomes 1)
angel-mail override (cost > 0 AND still-newbie AND not murderer):
                Mana = MaxMana/2 + 2
```

Still-newbie is a resolved input (source `PFLAG_TUTORIAL` is TRUE = NO
LONGER a newbie; "still newbie" = flag false). T5a exposes a pure helper
returning the planned post-death `PlayerVitals` (reusing the §9.4 value
type; result MUST pass `PlayerVitals.Validate()`; integer truncation and
0→1 vigor floor exact). No live `Engine`/entity mutation, no timer
scheduling (T5c recreates regen timers per §9.4b).

#### 9.5.8 Durable pending-death representation (schema audit result)

The CURRENT schema cannot safely represent the state between immediate
death and Underworld exit: `corpses` carries no death-cost/death-time/
portal state, `characters.vitals/advancement/flags` have no
pending-death phase semantics, and hiding lifecycle state inside
`advancement` JSON or `flags` bits has no established extensibility
contract (§9 creation freezes `advancement = {}`, `flags = 0`). Between
the phases the server must durably recover at least: the player is
pending death penalties, the effective current DeathCost (a reduced
Portal-of-Life cost MUST survive crash/reconnect), the death time (whole
seconds) needed by Portal of Life, the corpse association, and the
Underworld/dead lifecycle phase. A process crash/reconnect MUST NOT:
erase a reduced Portal-of-Life DeathCost, apply penalties twice, skip
penalties, create a second corpse/drop, or return the player alive for
free.

DECISION: T5b1 adds ONE narrow goose migration for a durable
pending-death representation (exact shape is T5b1's after schema audit —
e.g. a `pending_deaths` table keyed by character carrying phase,
effective death cost, death-time scalar, corpse id, and a
consumed-once/cleared marker with the character aggregate's CAS rules).
T5a implements NOTHING durable; a pure, persistence-agnostic
pending-death plan value (phase, effective cost, death-time scalar,
corpse-policy result) MAY be defined for T5b1 to persist.

#### 9.5.8a T5b1a frozen death-persistence schema (migration 0006)

This section freezes the T5b1 schema audit result. T5b1 is split into
T5b1a (this schema + low-level SQL primitives, no transaction) and
T5b1b (the atomic `CommitDeathEntry` Store transaction composing them).
T5b1a implements no Store transaction, no sim change, no Portal
mutation, no penalties, no expiry worker.

Migration `0006_death_persistence.sql` is the ONE new goose migration;
its Down reverses exactly what its Up adds. No second migration, no
`corpses` alteration (that table stays as-is: corpse remains NOT a CAS
root, and no DeathCost/Portal/death-time mechanics are duplicated into
it).

`pending_deaths` — the durable between-phase state. Columns:

```text
character_id         BIGINT PRIMARY KEY REFERENCES characters (id)
effective_cost       SMALLINT NOT NULL CHECK (effective_cost BETWEEN 0 AND 100)
death_time_seconds   BIGINT NOT NULL CHECK (death_time_seconds >= 0)
corpse_id            BIGINT NULL REFERENCES corpses (id) ON DELETE SET NULL
portal_used          BOOLEAN NOT NULL DEFAULT FALSE
created_at           TIMESTAMPTZ NOT NULL DEFAULT now()  -- operational only
```

Semantics, all binding:

- Character cardinality: at most ONE active pending-death row per
  character. The PRIMARY KEY is `character_id` itself — the table IS
  current state, never death history. Kills/ledger remain the
  audit/history. A second death-entry insert for a character with a
  live row fails on this PK; T5b1b maps that violation to the frozen
  machine-readable sentinel `ErrDeathAlreadyPending` (a caller with a
  freshly reloaded character revision is still rejected — character
  CAS alone is not sufficient).
- `effective_cost` is the Portal-reduced current cost, persisted
  explicitly with a `0..100` DB CHECK. No `NULL = 0` magic: cheap
  deaths store literal `0`.
- `death_time_seconds` is the source-semantic whole-second scalar
  (`>= 0`), persisted explicitly. `created_at` is operational only
  and MUST NOT be used to reconstruct the mechanics scalar.
- Phase encoding: the row's very existence means
  `DeathPhasePending`; there is deliberately NO phase column and no
  speculative future state-machine value. Deleting the row (T5b2b,
  inside its character-CAS transaction) IS the transition to
  `DeathPhaseNone`.
- Corpse association: `corpse_id` is nullable with
  `ON DELETE SET NULL`. Pending death MUST survive natural corpse
  expiration/deletion: after `DeleteCorpse`, the pending row STILL
  EXISTS with `corpse_id` NULL and cost/time/portal state preserved
  (the corpse FK `SET NULL` is a referential side effect, not a
  gameplay mutation — it advances no revision). The association
  therefore MUST NOT cascade-delete the pending row and MUST NOT
  block `DeleteCorpse`. One live corpse backs at most one pending
  row: a partial `UNIQUE (corpse_id) WHERE corpse_id IS NOT NULL`
  pins this.
- Portal once-per-corpse state: `portal_used` is the durable source
  `pbResurrected` equivalent. It survives restart; T5b2a
  implements the atomic "Portal once + lowers-only DeathCost"
  operation against it. Default `FALSE`; round-trips.
- CAS ownership: pending-death rows are a CHILD of the character
  aggregate, NOT an independent revisioned root (no `revision`
  column). Every gameplay write to this table (insert at death
  entry, cost lowering, row deletion at penalties) happens ONLY
  inside a transaction whose FIRST mutation is a successful
  character-root revision CAS (`UPDATE characters ... WHERE
  revision = $expected`), per the §8.1 aggregate rule — exactly
  like `character_spells`/`character_skills`. Future T5b1b/T5b2a/T5b2b
  critical transactions therefore can never combine stale character
  state with pending-death writes: a stale character revision
  aborts the whole transaction, including the pending-death
  mutation. The sole exception is the FK-driven `SET NULL` above,
  which carries no gameplay semantics.

`item_pk_protections` — the durable PK-protection pointer (source
`IA_PKPOINTER`, 600000 ms, victim-directed). A dedicated relational
child table is chosen OVER `item_instances.enchants` JSON: `enchants`
is opaque per-item content with no established extensibility contract
for temporary gameplay attributes, while protection needs FK-backed
victim identity, exactly-one-row cardinality, and deterministic
replace semantics. Columns:

```text
item_id              BIGINT PRIMARY KEY REFERENCES item_instances (id)
victim_character_id  BIGINT NOT NULL REFERENCES characters (id)
expires_at           TIMESTAMPTZ NOT NULL
```

Semantics, all binding:

- One current protection row per item (PRIMARY KEY is `item_id`);
  the victim FK and the absolute expiry are always present. The
  killer is NOT stored (no later policy consumes it).
- Item-aggregate ownership: the protection is mutable child state of
  the ITEM aggregate. Every write/replacement happens ONLY in the
  SAME transaction as that item root's successful item-root CAS
  (`UPDATE item_instances ... WHERE revision = $expected`), per
  §8.1. NO public Store method may add protection to an existing
  item without advancing/checking the item root revision; T5b1b
  composes the low-level primitive inside the death transaction.
- Re-drop semantics: re-protection of an already-protected item is a
  deterministic UPSERT replacing victim + expiry with the new
  death's values (no duplicate rows possible by construction).
- Expiry: T5b1a implements no enforcement and no worker. Later
  pickup enforcement owns interpreting `expires_at` (absolute time;
  T5b1b computes it as death time + 600000 ms).

Generated corpse-ID composition contract (binding on T5b1b): the
corpse ID does not exist before the death-entry transaction. The
future Store API MUST NOT require the caller/sim to fabricate or
preallocate a corpse ID. The transaction conceptually begins,
validates/CASes durable roots, inserts the corpse, obtains the
generated corpse ID, and uses that ID for the pending-death
`pending_deaths.corpse_id` association (plus any genuinely
corpse-owned future behavior) — committing once. The generated corpse
ID is NOT used for ordinary player death-drop item locations: those
are ground placements at the death position per §9.5.5
(`item_locations.kind = 1`, all of `character_id`/`corpse_id`/
`container_item_id`/`vault_region`/`slot` NULL). The player corpse row
and the dropped-item ground rows are separate world objects sharing
only the death position; no player death item is placed in the
generated corpse merely to make the DB transaction easier.

T5b1b death-item mutation contract (binding): the death transaction
carries zero or more caller-resolved item aggregate mutations
representing normal-death ground drops and/or the Token-death special
ground relocation. Every such death-entry relocation MUST end at
exactly the transaction's death position (`Kind = ground`,
`Pos = DeathPos`, all non-ground references NULL); T5b1b rejects
anything else, in particular `Kind = 2` / `CorpseID != nil`.
Ordinary normal drops may additionally receive PK protection; the
Token special relocation never does via the player-killer path. The
frozen transaction model is therefore:

```text
character post-death durable snapshot
item death-relocations -> ground at death position
corpse row -> separate row at death position
pending_deaths.corpse_id -> generated corpse ID
optional kills row
```

After a proven death commit, project the victim's corpse at the
captured position by the returned corpse ID. On proven lost-ack recovery
use the recovered pending corpse ID. A missing pending reference after
expiry requires no live corpse. For a direct newbie-home recovery with
no pending row, require one matching victim, position and exact planned
expiry before publishing. Reject ambiguous placement. Never equate
`created_at` on the database clock with the simulation death second.
This projection runs after commit proof and before owner delivery. It
does not change the proof, retry the transaction or disclose a corpse
ID to the client.

Multi-item CAS / deadlock contract (binding on T5b1b): each dropped
existing item is its own CAS root. The death transaction locks/CASes
roots in deterministic order — character root FIRST, then item roots
in ASCENDING `item_instances.id`. The T5a drop-plan order stays the
GAMEPLAY/audit order and is not re-sorted for locking. Any stale root
(character or item) rolls back EVERYTHING: character update, corpse
creation, every earlier item update, pending-death insertion, PK
metadata, kills, ledger. Nothing partially survives.

Kill-audit decision (binding): `InsertKill` is mandatory ONLY when
the resolved killer fits the existing auditable character/mob
identity domain (`killer_kind` 0/1). Environmental/system/item killers
outside that domain MUST NOT be represented by a fabricated
mob/character ID — no `kills` row is written for them. `kills` is not
broadened for convenience.

Ledger decision (binding): T5b1b invents NO death/drop ledger kind.
No death/drop ledger-kind numeric meaning is frozen anywhere in §8,
so T5b1b inserts only the already-normative audit rows (the `kills`
row per the paragraph above) and no ledger rows. Recovery MUST come
from materialized state (`characters`, `pending_deaths`, `corpses`,
`item_instances`/`item_locations`, `item_pk_protections`) — never by
replaying ledger rows (§8.1/D7).

T5b1a SQL primitives (low-level `internal/store` building blocks for
T5b1b to compose transactionally — NOT independent public Store
mutations, which could create pending death without the
character/corpse transaction or PK protection without item CAS):

```text
InsertPendingDeath(character_id, effective_cost, death_time_seconds,
                   corpse_id, portal_used)   -- PK violation => replay
GetPendingDeathByCharacter(character_id)     -- recovery/read path
DeletePendingDeathByCharacter(character_id)  -- T5b2b frozen ClearPending
UpsertItemPKProtection(item_id, victim_character_id, expires_at)
GetItemPKProtection(item_id)
DeleteItemPKProtection(item_id)              -- expiry/pickup cleanup
```

No pending-cost update primitive is added here: the lowers-only
Portal mutation belongs to T5b2a, which freezes its own update
semantics. No `CommitDeathEntry`, no character/item death CAS
composition, no kill/ledger composition in T5b1a.

#### 9.5.8b Newbie-home death commits no pending row (frozen v0.3.42)

Source basis (`meridian59.md` §9.5): a newbie-zone death is a CHEAP
REAL death — the normal player corpse IS created and generic cheap
drops remain absent — but `UserGotoDeadRoom` sends a player whose
death room lies in the newbie range directly to the newbie home.
Such a player does NOT enter the Underworld, and
`ApplyDeathPenalties` runs only from Underworld `LeaveHold`, so the
direct newbie-home route has NO delayed penalty phase. This is NOT
generalized: frenzy-only deaths, newbie-honor-only deaths outside
the newbie room range, and token-only deaths outside the newbie
room range still follow the Underworld lifecycle (with its
between-entry-and-exit phase) even when the effective cost is zero.
When several cheap causes hold simultaneously and the newbie-zone
cause holds, the direct newbie-home route wins.

T5a pending rule (binding): `PlanPendingDeath` returns
`DeathPhaseNone` for `DeathAvoided` AND for any real death with
`NewbieHomeRespawn == true`; every other real death returns
`DeathPhasePending`. Binding matrix:

```text
avoided                              -> None
cheap newbie-zone                    -> None
cheap newbie-zone + token            -> None
cheap newbie-zone + frenzy           -> None
cheap frenzy only                    -> Pending(cost 0)
cheap newbie-honor only (outside)    -> Pending(cost 0)
cheap token only (outside)           -> Pending(cost 0)
normal                               -> Pending(cost 1..100)
```

`DeathPhaseNone` on this path means only "no delayed Underworld
penalty phase exists" — it does NOT mean avoided death. The real
newbie-home death still requires the corpse plan, post-death
vitals, death-entry character persistence, optional token
relocation, and optional kill audit. `NewbieHomeRespawn` is the
already-frozen field of `DeathDispositionPlan`; no competing flag
is added.

Durable rule (binding): `pending_deaths` exists IFF the real death
has a delayed Underworld-exit penalty phase. A newbie-home death
commits the character post-death snapshot, item relocations if
any, corpse, and optional kill with NO `pending_deaths` row. The
corpse exists independently. No migration is needed; the schema
is unchanged.

`DeathEntryRequest` extension (binding): one caller-resolved
Store-domain field `NewbieHomeRespawn bool` (default `false` =
current behavior; `true` = source-faithful direct newbie-home
path). No second enum, no generalized death-route model, no
coordinate inference — Store receives the already-resolved fact.
Validation: `NewbieHomeRespawn == true` requires
`EffectiveDeathCost == 0`; a nonzero-cost newbie-home request is
`ErrInvalidDeathEntry` before Begin with zero stale metric.

Newbie-home transaction order (binding, `NewbieHomeRespawn ==
true` only): Begin, character root CAS FIRST, then
`GetPendingDeathByCharacter` reusing the existing generated query
(no new SQL, no public pending-read API). `pgx.ErrNoRows` means
no outstanding pending death (proceed); any other lookup error
aborts. An existing pending row means `ErrDeathAlreadyPending`
with the tentative character CAS rolled back and no stale metric.
Otherwise: item root CASes ascending ItemID, corpse insert, NO
`InsertPendingDeath`, optional kill, commit once. The `false`
path preserves current semantics. No ledger row in either path.

`ErrDeathAlreadyPending` (binding): a death entry encountering an
existing live pending-death phase, whether detected by the
`pending_deaths` PK conflict or by the explicit newbie-home
precheck. Still NOT stale: no stale metric increment, whole
transaction rolled back.

Commit-ambiguity / replay rule (binding): a newbie-home death
leaves NO pending row, so it has no pending-row replay fence —
but NO new blind-retry mechanism is invented. The T5c2b rule
stands: after any callback/commit ambiguity, return zero public
operation result, reconcile-block Saver participants, reconcile
materialized character/items, and DO NOT blindly replay
`CommitDeathEntry`. After a committed newbie-home death with lost
acknowledgement, recovery shows the advanced character root
revision with the post-death snapshot, advanced participating
item revisions/state, `Pending == nil`, and a durably existing
corpse. No dummy pending row as an idempotency token, no new
schema/history table, no auto-`CommitDeathPenalties` merely to
clear a temporary row.

Recovery (binding): T5c2a already supports `Pending == nil` and
needs no production API change. After a committed newbie-home
death, `LoadDeathCharacterRecovery(...).Pending == nil` while the
returned Character snapshot carries the committed post-death
root revision/state. The corpse row is never embedded into
character recovery.

T5c2b (binding): `freezeDeathEntryRequest` copies scalar fields by
value, so `NewbieHomeRespawn` survives immutable capture
naturally. `WriteCriticalSet` execution-time revision injection,
the result-visibility fence, and explicit reconciliation are
unchanged; no special Saver path, no automatic recovery.

 T5c3a/T5c3b/T5c3c1/T5c3c2/T5c3c3/T5c3d/T5c4 remain blocked: no `CharacterID`
runtime binding, death lifecycle state, respawn, Underworld
runtime, placement mutation, zero-HP orchestration, gateway,
opcode 120, or 214/215 work belongs in this fix.

#### 9.5.9 DeathCost domain

The default cost comes from server settings (source default 100,
per-server overrides 90/60, documented domain 1..100). The pure planner
RECEIVES the default cost as an explicit input and validates it in
1..100; it must not silently assume 100. Zero means cheap (no penalties,
no drops). A Portal-reduced cost is 5..80 (§9.5.10); runtime pending
costs live in 0..100.

#### 9.5.10 Portal of Life (pure calculation in T5a)

Frozen source formula over (pendingCost, corpseAgeSeconds, spellPower):

```text
timeAdj = age < 60 ? -(60 - age)      // age 0 → -60 … age 59 → -1 (bonus)
                  : age/10 - 6        // age 60 → 0 … age 600 → +54 (penalty)
newCost = pendingCost - (spellPower - timeAdj)
newCost = bound(newCost, 5, 80)       // integer arithmetic, truncating /
```

Whole-second ages; the 60-second boundary is strict (`<`); `/10` integer
truncation; spell power domain 1..99 (§9.3a). Once per corpse: a corpse
that already received a Portal cannot receive another (source
resurrected flag; T5b1 persists it with the corpse/pending-death state).
`SetDeathCost` semantics: the pending cost only LOWERS (a later, worse
portal result cannot raise it; override is admin-only, out of scope).
Voxilian validation policy (frozen): negative age is a domain error;
ages beyond the corpse lifetime are accepted by the formula but the
runtime (T5c) may not offer expired corpses; invalid power (< 1, > 99)
is a domain error BEFORE any RNG or mutation. T5a implements ONLY the
pure calculation — no spell/corpse lookup, no gateway, no timer, no DB.

#### 9.5.10a Durable Portal-of-Life transition (T5b2a, binding)

Portal occurs after successful death entry but before Underworld
exit, so it persists immediately and independently as its own
durable transaction. The conceptual operation is
`CommitPortalOfLife(ctx, req)`. Its atomic durable effect is:

```text
character root revision CAS
pending_deaths.effective_cost lowers-only
pending_deaths.portal_used = TRUE
```

No corpse mutation. No item mutation. No kill. No ledger. No
pending-row deletion. No Underworld-exit penalties. Every
pending-death gameplay mutation is guarded by a successful
character-root CAS per §9.5.8a.

Once + lowers-only semantics (binding): given current pending cost
C and the caller-resolved proposed Portal cost P, the result cost
is `min(C, P)` and `portal_used` becomes TRUE — even when the
proposed value does NOT lower the cost:

```text
current 100, proposed 40 -> cost 40, portal_used true
current 30,  proposed 50 -> cost 30, portal_used true
current 30,  proposed 30 -> cost 30, portal_used true
current 0,   proposed 5  -> cost 0,  portal_used true
```

The last case matters: a Cheap death must never be raised to 5
merely because Portal's pure formula has a 5 floor. Portal use
remains once-per-corpse even when no cost reduction occurs.

Target identity (binding): Portal operates on the corpse the
caster actually targeted, so the Store request carries the durable
target corpse ID. The pending row must currently have
`corpse_id = requested corpse ID` AND `portal_used = false`. A
pending row whose `corpse_id` became NULL due to corpse expiry is
no longer a valid Portal target; a different corpse ID is also
invalid. No caller may apply Portal merely by character ID while
ignoring the target corpse association.

The caller supplies the proposed Portal result from the existing
pure T5a calculation (output domain `5..80`; current pending cost
itself remains `0..100`). Store calculates no corpse age, spell
power, or Portal formula.

#### 9.5.11 Delayed DeathCost normalization (T5a pure, T5b2b durable)

Frozen branch order at Underworld exit:

```text
1. frenzy active at exit → clear haunted flag, NO penalties at all
2. cost >= default (no portal mitigation) → clear outlaw flag,
   re-evaluate PK status, clear haunted flag
3. cost > 0:
     still-newbie AND not murderer → cost = cost / 3 (truncation; no HP roll)
     ELSE (experienced OR murderer)  → HP-loss roll (§9.5.12)
4. guild-quit check (§9.5.14) — runs on every non-frenzy exit, even cost 0
5. ability losses (§9.5.13)
6. pending cost cleared to 0
```

Newbie status here is the resolved still-newbie boolean (§9.5.7) — NOT
inferred from HP. Murderer is a resolved boolean. The murderer loss
severity decision is read AFTER step 2's flag clears (source order; the
PK re-evaluation is async and does not feed this check).

#### 9.5.11a Durable Underworld-exit penalties (T5b2b future contract, binding)

T5b2b is NOT implemented here; this freezes only enough to remove
ambiguity for the following task. The Store operation takes a COMPLETE
already-resolved post-penalty CharacterSnapshot plus the raw durable
pending cost (`ExpectedPendingCost`, i.e. the
`DeathPenaltyInput.PendingCost` used to build the T5a penalty plan —
NOT `DeathPenaltyPlan.ScaledCost`), and executes ONE transaction in
this binding order:

```text
validate request
Begin
saveCharacterSnapshotTx(...)   // called exactly ONCE; character root
                               // CAS FIRST internally, then complete
                               // spell replacement, then complete skill
                               // replacement
GetPendingDeathByCharacter
verify pending.effective_cost == ExpectedPendingCost
DeletePendingDeathByCharacter
Commit once
```

The root CAS MUST NOT be performed manually before calling
`saveCharacterSnapshotTx` (that would double-CAS / double-advance the
root), and the helper MUST NOT be split merely to interpose the
pending read between its root CAS and child replacement. All
character/child changes before the pending verification are only
TENTATIVE inside the PostgreSQL transaction: an absent pending row, a
cost mismatch, a delete/composition failure, or a commit failure rolls
everything back atomically with no partial post-penalty character
state surviving. The FIRST durable root mutation is the character CAS
inside `saveCharacterSnapshotTx`, satisfying the §9.5.8a aggregate
rule.

Cost identity (binding): verification compares against the raw
`PendingCost`. Example: durable pending cost 90 with
still-newbie + non-murderer scaling to `ScaledCost` 30 verifies
`== 90`, never `== 30`.

Exit gates (binding): neither `corpse_id` (still referencing the
corpse OR already NULL after corpse expiry) nor `portal_used` (false
OR true) is a rejection condition for T5b2b. The phase authority is
pending-row existence plus the raw-cost match; T5b2b consumes that
pending phase regardless of corpse lifetime.

Mechanics ownership (binding): T5a remains the mechanics owner.
T5c/runtime later loads the pending death, runs `PlanDeathPenalties`,
applies the pure result to authoritative runtime state, builds the
COMPLETE resulting CharacterSnapshot, and passes the raw pre-scaling
pending cost to Store. Store persists the already-resolved snapshot
and consumes the pending row; it runs no RNG, HP/ability/newbie-scaling
calculation, flag interpretation, PK reevaluation, or guild operation,
and imports no `internal/sim`.

Consumption (binding): there is no `ClearPending` request boolean — a
successful commit ALWAYS deletes the pending row (T5a guarantees a
valid penalty plan has `ClearPending=true`). The operation writes ZERO
ledger rows and ZERO kills rows. No separate ability CAS exists. No
T5b2b implementation belongs in T5b2a.

#### 9.5.12 Delayed BaseMaxHP penalty (T5a composes T4a)

The HP-loss roll happens only in the experienced-or-murderer branch with
cost > 0, with boundary `roll <= cost` (roll EXACTLY cost loses — note
this differs from the ability cost roll §9.5.13). On loss:
`AdjustBaseMaxHP(vitals, -1, stamina)` — base floor 20 — and the SAME
actual delta flows into `AdjustMaxHP` (source `GainBaseMaxHealth`
followed by `GainMaxHealth` with the reported delta); current HP is NOT
changed. T5a MUST compose the existing §9.4.4/§9.4.5 production helpers
and MUST NOT rederive their bounds. Minimum behavior pinned: base 20
loss → delta 0, nothing changes.

#### 9.5.13 Ability penalties and RNG consumption order (frozen)

For every spell then every skill (caller-supplied canonical order):

```text
eligible iff current ability > 5        (5 never eligible; 99 eligible)
stamina save: roll > Stamina → save FAILED (roll == Stamina saves;
              effective Stamina 1..70, resolved input)
death-cost roll: roll < cost → ability lost (roll == cost saves)
loss: -2 if murderer else -1
result ability = bound(ability + loss, 1, 99)   (6 − 2 → 4; clamp is 1)
```

RNG consumption order (deterministic replay contract): HP roll first
(when §9.5.11 routes to it), then spells in order, then skills in order.
Within one ability: the stamina roll is consumed for every ELIGIBLE
ability; the cost roll is consumed ONLY when the stamina save fails
(short-circuit AND). An ineligible ability consumes NO rolls. A failed
stamina save consumes the cost roll even when cost is 0 (the comparison
still evaluates). Uses the existing injected `RNG`/`RollD100` seam; no
`math/rand`. Output states exactly which abilities lose how much
(ordered plan); no live ability-collection mutation. Validation of all
inputs precedes the first roll.

#### 9.5.14 Justice/guild/PK side-effect hook flags (classification)

T5a outputs pure hook decisions; each is classified for later ownership:

```text
clearOutlaw        — T5b2b durable core state (cost >= default branch)
clearHaunted       — T5b2b durable core state (both frenzy and full-cost)
reEvaluatePKStatus — future phase-2 justice integration hook (flag now)
quitGuild          — base BaseMaxHP < PKILL_ENABLE_HP (30) after penalties;
                     future phase-2 guild integration hook (flag now);
                     NOT live guild state on the player entity
guardianAngelMail  — presentation/message only (mail system is post-MVP);
                     the mana side-effect rides §9.5.7 vitals instead
soldierShieldDeathEffect — future item-hook integration (plan value now,
                     NOT a bare boolean; see frozen rule below)
karmaBoobyPrize    — deferred content hook (M9 protos); plan flag now
specialItemLoss    — resolved per-item forced-loss flag (§9.5.5)
```

No absent guild/faction/justice system is implemented in T5a; no fake
guild state exists on the player entity. No shield object is mutated, no
faction state is implemented, no lookup is performed: T5a exposes only
the immutable source-faithful plan below.

Frozen SoldierShield death-outcome rule (source `player.kod` `Killed`
normal-death branch invoking the currently-used `soldshld.kod`
`OwnerDied(what=killer)` with the source default `logoff = FALSE`):

```text
if no SoldierShield:                              no effect
if death is not Normal:                           no OwnerDied death effect
if Normal death but NOT IsEnemyAttack(killer):    no SoldierShield death effect
if Normal death AND shield present AND IsEnemyAttack(killer):
    rank 1..3:   shield is deleted
    rank 4..10:  shield survives with ModifyFactionRank(-4),
                 rank bounded to 1..10
```

Exact surviving rank vectors (frozen):

```text
4  -> 1
5  -> 1
6  -> 2
7  -> 3
8  -> 4
9  -> 5
10 -> 6
```

The T5a immediate-`Killed` planner's resolved enemy input MUST mean only
the immediate death's `SoldierShield.IsEnemyAttack(killer)`. The
`logoff = TRUE` branch is a separate logoff-ghost penalty path
(`logghost.kod` system) and MUST NOT be folded into the T5a immediate
`Killed` plan; the future unsafe-logoff owner may compose the same pure
calculation with `logoff = true`. T5a takes no logoff boolean.

Frozen Normal+Frenzy contradiction guard: `plan.Disposition ==
DeathNormal && FrenzyActive -> ErrInvalidDeathInput` unconditionally
(zero hook output), regardless of newbie/murderer/angel eligibility.
Frenzy routing is a cheap real death before immediate hooks are planned.
`DeathCheap + FrenzyActive` remains accepted; an avoided death's
early-return takes precedence so it is not over-constrained.

#### 9.5.15 Underworld target is resolved, not hard-coded

No RID_UNDERWORLD, no Meridian row/column coordinates, no invented
Voxilian coordinates in T5 tasks. Newbie-range deaths respawn at the
resolved newbie-home placement; other deaths at the resolved
 Underworld-placement seam; both are T5c3b live-integration inputs (M10-T2b
 authors the real classic Underworld source). T5a performs NO world
 lookup. The newbie-home route enters no Underworld and creates no
 durable pending-death state (§9.5.8b); T5c3b owns the owner-local
 placement primitives over resolved `world.Vec3` (no hard-coded
 coordinates); T5c3c1/T5c3c2/T5c3c3/T5c3d/T5c4 remain blocked.

#### 9.5.16 Wire ownership (unchanged)

The frozen codecs stand: C→S `120 respawn_ack {}`; S→C `214 death {victim
u32}`; S→C `215 respawn {pos}` (§6.3). No second death wire protocol.
T5a touches no proto/gateway code. T5c4 owns routing/state-machine
integration incl. opcode 120 handling (rate-gated then delegated per
§7.3.2 until then). Frozen (v0.3.43): C→S 120 `respawn_ack` is NOT
the semantic synonym for Underworld `LeaveHold` /
`ApplyDeathPenalties` — T5c4 owns opcode 120 transport/state
routing while T5c3d owns the gameplay event "player actually
leaves the Underworld" (preserving the Meridian two-phase death
source semantics). The exact T5c4 transport/reconnect
boundaries (authoritative 214/215 moments, recipient
mapping, ordering, teleport AOI reconciliation, 120
correlation, typed owner ingress, error mapping,
disconnect/takeover semantics, reconnect bootstrap,
pending atomicity, crash states, critical failure) are
frozen v0.3.58 in §9.5.1l, which supersedes this section
for the T5c4 contract only.

#### 9.5.17 T5a pure surface and non-scope (binding)

T5a delivers small pure functions + plain comparable structs in
`internal/sim` covering: disposition decision (§9.5.2), double-death
guard (§9.5.3), corpse constants (§9.5.4), ordered drop plan + PK
metadata (§9.5.5), advancement plan (§9.5.6), post-death vitals
(§9.5.7), persistence-agnostic pending-death plan value (§9.5.8),
DeathCost validation (§9.5.9), Portal-of-Life cost (§9.5.10), delayed
cost normalization (§9.5.11), HP penalty via T4a composition (§9.5.12),
ability penalty plan + RNG order (§9.5.13), hook flags (§9.5.14).
NON-SCOPE: live entity mutation, Store/PG imports, corpse DB rows, item
mutation, gateway/proto changes, Underworld teleport, respawn, opcode
120, timers, `internal/sim` importing `internal/store`/pgx/sqlc, any
T5b1/T5b2a/T5b2b/T5c/T6/T7 work. Stale-revision/commit-ambiguity behavior for
T5b1/T5b2a/T5b2b follows §8.1/§8.3 exactly; no PG call occurs on the sim owner
goroutine.

#### 9.5.18 Test minimums (T5a)

Avoided/cheap/normal matrix with corpse/drop/penalty/Underworld-plan
differences and each cheap condition pinned separately (frenzy, newbie
room, honor, token + token-still-loses-artifact ordering); corpse
constants; post-death vitals boundary vectors (low/non-divisible/high
vigor, cap 50, 0→1 floor, frenzy branch, angel-mana override) all
`Validate()`-clean; advancement exact results; ordered drop plan
 (droppable/undroppable/mixed/cheap/PK vs non-PK); Portal-of-Life golden
vectors (ages 0/59/60/61/later/lifetime-edge, power min/max, bounds 5
and 80, truncation, invalid inputs); cost scaling (ordinary/newbie/3/
murderer/zero); HP roll boundary (roll == cost) independent from ability
boundaries (stamina ==, cost ==); eligibility 5/6/99; murderer clamp
6−2→4; spell-vs-skill separation; scripted-RNG full-consumption-order
proof (HP → spells → skills; ineligible and saved rolls consume exactly
as frozen); hook flags; bounded property loops over DeathCost/vigor/
BaseMaxHP/Stamina 1..70/ability 1..99/power 1..99/corpse ages with
value invariants and no panics on hostile integers (overflow-safe
arithmetic). Newbie-home matrix (§9.5.8b): avoided → None; cheap
newbie-zone (incl. +token, +frenzy combinations) → None with corpse
plan intact; cheap frenzy-only / newbie-honor-only-outside /
token-only-outside → Pending cost 0 (cost zero alone never suppresses
pending); normal → Pending default cost; composed through real
`PlanDeathDisposition` + `PlanCorpse` + `PlanPendingDeath` (no
impossible plans).

### 9.6 Personal actions and chat (M5-T6)

**Routing and outcomes.** After the §7.2.9 intent bucket, decode once using
§6.3. Every command uses the current controller's EntityID, the bounded
§5.2.10 mailbox and the Alive check. Sim owns all game decisions. A missing
or stale item/target handle is 202/12, malformed input (including undefined
union tags, states and channels) is 202/2, operational unavailability is
202/6 and a legal request refused by game rules is 202/13. Keep 202/1 for
session state. No rejection consumes an item or broadcasts success.
Use the normal writer and ACK path. Never expose a database identifier.
The following assignments are Voxilian wire decisions.

* **115** accepts 1 to start and 0 to stop. Use the existing §9.4b.13
  timer. Repetition is idempotent. Starting breaks an interruptible trance.
  **119** toggles safety, initially on. Persist the inverse in bit 0 of
  character flags, preserving all other bits. Safety protects against
  initiating unlawful PvP, never supersedes a volume prohibition.
* **105** kind 0 requires a learned, executable skill. Kind 1 resolves
  a private inventory handle and dispatches by trusted prototype. Food
  shares the **116** path. Kind 2 resolves a visible mana node (§9.7.22).
  Reject unknown, passive-only or unowned uses.
  Accepted actions mark acted-since-entry. Chat alone does not.
* **Second Wind** uses skill 405, level **4** per the supplied
  `secwind.kod` (correcting the earlier level-1 summary). Test automatically
  after positive exertion and on explicit use. Require learned ability A,
  inactive effect, and post-spend vigor strictly below 25. With effective
  Stamina S, set threshold 10 and apply −10000 × (40 + S/2 + A) via §9.4.19.
  Block food, negative exertion and rest recovery while active. Rest still
  re-arms. Duration in simulated seconds is 600 − 3 × (S + (100−S)×A/100).
  On expiry before that tick's rest recovery, restore 80 + (A+1)/5.
  Integer divisions truncate. Preserve across handoff and bound recovery
  across reconnect to prevent relog reactivation. Mint's mana-only effect
  is exempt when defined in content.
* **Food** requires a positive directly owned quantity. Apply the whole
  seconds and capacity rules in §9.4.23 and §9.4b.15. On success add
  filling and apply −10000 × nutrition through the general accumulator.
  Charge exactly one unit. Commit character and item together (§9.8)
  before publishing 211 or 206. Failure preserves possession and vitals.
* **117** uses 0 for private services (§9.8.3). Chat accepts 1 (speech within 50 m), 2 (yell within 96 m) or
  6 (emote within 50 m), inclusive 3D distance. **118** selects 4
  (same nonzero server-assigned group only). No membership means refusal.
  All chat is proximity scoped to ready viewers with a visible sender,
  including the sender. Never fall back from group to public. Text must
  be nonblank valid UTF-8 of at most 512 bytes, with no control characters.
  Preserve accepted text. Apply active mutes and the shared intent budget
  before delivery. Send 209 with each viewer's own handle via TryCritical.
* **HUD** uses 207/208 on the owner's own handle. Stat IDs 1–7 are HP,
  mana, vigor, stomach, resting, safety and Second Wind respectively.
  Flags use 0/1. Send initial state after the 219 and self-create barrier,
  and publish changes during play. Use 211 for private inventory. Allocate
  from the same non-reusing per-session counter as world handles, with a
  separate lookup and no AOI subscriptions. Invalidate with 206 on removal.
  Clear private mappings on teardown. Re-entry gets a fresh inventory.

#### 9.6.1 Durable consumption and recovery

`vitals.wind_seconds` is an optional integer (absent means zero) holding
remaining active seconds in 0–600. While positive the threshold is 10.
A fresh entity starts the current second again. Keep the fractional
counter on the live entity through handoff. Tick in simulation time only.

Player operations with item costs have three stages.

1. In one owner turn validate the complete action. Reserve the player by
   non-reused EntityID and increasing attempt. Freeze the after-image and
   sorted direct-inventory debits. While held, do not advance movement,
   timers, gameplay, snapshots or removal. Keep sampling stationary history.
2. Use the existing Saver critical set for the character and debited items,
   keyed by recovery revisions read together with the materialized values.
   Each debit must still have the expected direct owner, prototype, quantity
   and revision. CAS the full character and all affected item roots, append
   ledger kind 1 with negative quantity per item, and commit once. A stack
   reduced to zero retains the root for audit and loses its location.
   A nonempty container cannot be consumed. No physical root deletion.
3. On success install only the reserved after-image in the owner and send
   private deltas. Pre-execution failure releases the hold unchanged.
   Callback errors fence all participants per §8.3.17. Disconnect on
   unproven commit and recover from a fresh materialized snapshot before
   accepting more gameplay. A failed operation is never replayed to infer
   its outcome. Admission pressure is bounded independently of PG latency.

### 9.7 Live combat, progression and world population (M5-T7, M6, M7)

1. Resolve a currently visible target at ingress. Validate existence,
   ownership, alive state, volumes, safety, reach and line of sight again
   on the owner. Use positions at processing time, inclusive 3D distance,
   2 m default melee reach, content-defined ranged and spell reach. Sample
   flags even at spawn. Use §9.1 cooldown order and §9.2 defenses, the
   actual learned powers, equipment and six recovered attributes. Recheck
   the target on trance completion. §9.3 payment precedes trance, including
   failed-cast costs. Interruption never refunds payment. Emit 210 for
   results only to viewers with valid local handles. Send changed HUD
   values to owners. Never let the client choose damage or a roll.
2. On lethal damage reserve bounded death work and compose §9.5 in the
   same owner turn. An unavailable reservation must leave no live zero-HP
   victim or published death. After commit expose the corpse and the separate
   protected ground drops at the death position (§9.5). Release remains 120. Portal of Life and leaving
   the Underworld invoke the distinct §9.5 durable transitions.
3. Advancement uses mechanics reference §6 with deterministic injected rolls.
   Persist points, remaining window, swing counters, school casts and
   gain chance in the advancement object. Preserve unknown fields across
   advancement, forget and death. Clamp effective stats to 1–70, ability
   to 1–99 and base HP to 100 + Stamina (150 maximum). Advancement and
   learning use write-through. Trainers validate current proximity, roster,
   prior level, budget, prerequisites, duplicate and live-character status.
   Atrophy defaults off. Distinguish temporary suppression from permanent
   school removal (§9.7.6).
4. Spawn only validated prototypes, within configured volumes and caps.
   Seed RNG once per simulation. Order simultaneous actions by owner
   worklist and stable ID. A mob has one target, bounded path work and
   explicit tick deadlines for movement, attack, casting and respawn.
   Respect collision and handoff. Bind loot and advancement to one kill,
   validate drop ranges, and materialize rolled items exactly once.
   Age out corpses, enforce PK protection and invalidate stale handles.

#### 9.7.1 Live resolutions and wire assignments (M5-T7, M10)

Use one bit per world volume attribute. In ascending order starting at
bit 0, assign safe death, no PK, no combat, sanctuary, triple heal,
hometown, kill zone, no magic, no mob combat, Underworld, interior,
dueling arena and newbie area. Multiple covering volumes contribute
the union of flags. Triple heal takes precedence over sanctuary.
No combat forbids hostile actions at either endpoint, no PK forbids
player hostility, no magic forbids spell use and no mob combat protects
against mob hostility in either direction. A fight crosses no restricted
boundary by attacking a protected target from outside. Both endpoints
must share an arena or kill zone for the corresponding exception.

A player is PK-eligible at base HP 30 or above or with murderer 0x02,
outlaw 0x08 or PK-enable 0x400. Outside an arena or kill zone, require
both players eligible. Safety blocks aggression against a lawful target.
An unlawful attack flags the aggressor as outlaw on execution, including
a miss. An unlawful kill adds murderer. Arena and kill-zone opponents may
fight without incurring these penalties. Safe death and non-real dueling
arenas select §9.5 Avoided (HP 1). A kill zone permits a real duel.
Newbie-area deaths are Cheap, others Normal by default. Supply the
settings value for default death cost (1–100, default 100). Preserve the existing §9.5 flag masks.

Resolve the six attributes from the character row. Missing combat
attributes on older test fixtures permit personal actions only. Equipment
comes only from a matching equipped location and prototype slot. The
backpack confers no bonuses. Reject unknown, mismatched and duplicate
equipped slots. Use Slash (421) for melee weapons, Fire (425) and Aim
for bows and Punch (430) with Brawling (450) when unarmed. Punch costs
5000 exertion and uses an inclusive d4 base. Use the §9.1 family range
in meters including quality modifiers with 2 m as the unarmed default.
Use a bounded segment against the same collision source as movement,
sampled at most 0.25 m apart. Physical attacks require clear sight.
Single-target spell sight changes chance per §9.3a unless a specific
spell requires clear sight. Explicitly cap targeted reach at 96 m.
Equip armor before shields in damage reduction order, with stable item
ID order inside each category.

Opcode 210 effect IDs 1–8 respectively mean miss, hit, lethal hit, spell
started, spell failed, spell resolved, spell interrupted and heal. Use
the authoritative target position, and the caster for start, failure
and interruption. Deliver only to viewers of the corresponding entity.
The target zero of 104 selects self for self-capable spells. A target
required by a hostile spell must be visible and distinct from the caster.
Trance starts only after payment. Accepted movement, rest, an executed
swing, damage and departure break it. A committed cast pays once even
if the target vanishes. No queued result may target a replacement entity.

#### 9.7.2 Spell execution choices (M5-T7)

Apply §5's two-second post-cast interval using the §9.3a.9 attempt-time
clock, separate from the one-second weapon clock. Do not start a second
cast during trance. Ignore an empty target only for a spell which
supports self-casting. Check no magic, eligibility and range at both
start and resolution. A failed payment roll is a paid failed cast.
An unavailable persistence path cannot begin a cast. Use a character
CAS for costs without item debits. For ordinary reagents, debit held
pack stacks in increasing item ID order, atomically with the caster
snapshot. A worn reagent ring represents remaining charges as the
quantity in its slot. Only substitute for a missing requirement, taking
one charge and applying the ring success override. Never mix a partial
ordinary debit with a substitute. Disconnect discards any paid trance.
Use stable spell IDs on server-side plans, never client-supplied costs.

Spell power is half learned ability, plus school primary (0–30),
secondary (0–10) and equipment modifiers, clamped to 1–99. Primary
environment bonuses are zero where unavailable. Use the current active
cell population for Kraanan. Secondary is absolute karma divided by
10 for Shal'ille and Qor, current HP × 10 divided by max HP for Kraanan,
vigor divided by 20 for Faren, held bulk ratio × 10 when available for
Riija and max HP divided by 12 for Jala. Halve negative equipment
modifiers for Kraanan. Resolve the success stat as Mysticism for
Shal'ille, Qor and Faren, Stamina for Kraanan and Intellect for
Riija and Jala. All divisions truncate toward zero.

#### 9.7.3 Lethal disposition and publication

Reserve work before a lethal change. The owner may stage zero HP
privately for the existing death orchestration precondition. Roll back
that private value and the double-death timestamp on failed admission
or a blocked attempt. Never publish a transient zero or lethal effect
from an unsuccessful attempt. Successful activation interrupts the
victim's trance and holds the death lock through durable completion.
The §9.5 presentation sink publishes death and relocation. The separate
world drop records appear only after proven commit. A failed
post-activation persistence result must fence that session, remove
its live state and recover by the materialized reload path. It must
never resubmit the same kill as a fresh operation.

#### 9.7.4 Spatial spell choices

Blink, touch, line walls and earthquake use the caster as the initial
target. Blink always succeeds on the payment roll. Choose a walkable
point within 8 m in the same gameplay volume, including across a cell
edge. Bound candidate tests to 16. Leave the player in place on failure.
Move the owner and AOI together, clearing pre-teleport history and
held movement. Touch replaces the effective attack until its timer
expires. Death removes it and discards illusion refunds. Apply each
live illusion refund once using the actual loss recorded at application.

Earthquake applies the squared-distance falloff out to 20 m, including
the caster. Exclude zero-percent targets. Check all other targets
for hostility individually. Apply the caster's self-hit last. Center a
wall 2 m forward, place nine points 1 m apart perpendicular to the
caster's heading, alternating active and passive from the first point.
Skip obstructed placements. Use 1 m inclusive reach and clear sight at
each active point. A bounded owner pass checks occupancy after movement
and shares the per-element, per-period suppression in §9.3b.12. Discard
expired elements and remove a departing caster's walls. At most one
formation per caster is active. Only due elements reroll intervals.

#### 9.7.5 Ground visibility and handles

Entity kinds on 203 and 204 are player 1, hostile 2, NPC 3, ground
item 4, player corpse 5, monster corpse 6, mana node 7, wall
element 8 and rift 9. Walls and rifts use the spell namespace (§9.7.23,
§9.7.26). A node
uses the node ID namespace (§9.7.22). Player and player corpse
use prototype zero. NPCs, hostiles and monster corpses use the mob
namespace. A ground item uses the item
namespace. Use the existing visibility table, including its non-reuse
rules, for these handles. A visible handle never confers possession.
Publish world items and corpses from the same repeatable-read load
at startup and from the death position following a confirmed kill.
Deduplicate by kind and durable ID. Validate the complete projection
before exposing a handle. Keep the protection owner and expiration
server-side. At expiry hide the corpse and preserve the separate
dropped items. No gameplay operation can infer a PG ID from a handle.

#### 9.7.6 Advancement and training (M6)

Resolve the following ambiguities in the mechanics digest using the
supplied `player.kod` (AdvancementCheck, PlayerCanLearn, SwingWeapon),
`skill.kod` and `spell.kod` (ImproveAbility), `system.kod`
(vlLevelPoints), and `forget.kod` (CastSpell). Use integer truncation.
Keep abilities, game time, bonus rolls and target eligibility server-side.

* The first improvement gate draws 1–100 inclusive and succeeds on
  **≤** chance. Add Intellect's truncated percentage of the base chance,
  then faction, then the percentage flag bonus. The second draws **0–100
  inclusive** and succeeds on **<** chance. Use the actual skill row
  for a skill. Floor the difficulty-adjusted chance at 5, add school
  cast or swing bonus, apply the soft cap, floor at 1, scale by the
  advancement rate and percentage flag, then divide by 20 in hard
  training areas. Apply the final [1 + requisite / 10, 99] clamp.
  Default rate is 100%, bonuses zero. No improvement in safe death or
  non-lethal arenas. Ignore unsupported, unlearned and maxed abilities.
* Each resolved cast increments its school's count. Reset on a gain in
  that school. Count each resolved, eligible weapon swing including
  misses. The first swing with a different proficiency starts at one.
  At every base HP, a hit on swing 75 or any later swing triggers
  a check. A miss or unsuccessful check keeps all practice. Loading
  a save preserves the total without rolling. For example, after a miss
  at 75 and a failed check at 76, a hit at 77 gets another check.
  Roll 1–60 for stroke or 61–100 for proficiency. Add one to the
  second chance per complete group of 75 swings. Reset the total on
  a committed weapon gain. Check successful active skill uses and the
  applicable defense on an eligible kill. Do not count payment,
  interrupted casts, cooldown denials or repeated kill notifications.
* Use the existing advancement JSON object. Preserve unknown members.
  `adv_points` and `gain_chance` default to zero. `adv_timer_due` is an
  absolute Unix millisecond deadline, absent while inactive. Sample the
  first 900000–1320000 ms window on the first award, never extend it on
  use or login. Store `school_casts` by decimal school key,
  `weapon_swings` and `weapon_prof` as counts and stable ID. A gain costs
  1, a new spell 2 and a new skill 4. Never exceed 10 per window.
  Expire before using a stale window. At expiry reset points, deadline
  and atrophy markers. Normal death retains the §9.5 reset rules.
  A non-award counter change joins the next snapshot. Commit awards
  through a held player change. The owner never waits on the database
  and only a confirmed change can expose new powers or HP.
* Charge each school once at its highest level, levels 0–6 costing
  0,1,2,4,6,8,10. Exclude free Blink and administrative abilities.
  Compare the projected total against the previous level's three best
  percentages. Use 297 at level 1. Need is
  `max(75, 7*points + 185 - Intellect*14/5)`. If there are only one
  or two available abilities at the previous level, scale need by
  one or two thirds respectively. Use the catalog count, independent
  of how many the student knows. Same-level purchases after qualifying
  still require the roster, karma, prerequisites and a live character.
  Initial ability is `clamp(random(req/2,req)/2,1,25)`.
* Trainer role NPCs expose lessons using 220 and 114. Their listing is
  the spell ID, or 32768 + skill ID, both with IDs 1–32767. Quantity
  must be 1. Lessons are free in the starter region. Check visibility,
  distance ≤3 m, clear sight, the NPC's exact roster and any required
  unlocks again on the owner. Trainer lists use a separate vendor
  identity from item merchants. Reuse 202/13 for ineligible lessons.
  After validating the trainer, listing and range, give the student
  the preceding tier, current point total and requirement when the
  learn-point check fails. The denial text is for display only.
  Use the catalog's fixed skill/spell namespace. A previously qualified
  level needs no new point check when the player knows a higher level
  in that school, a peer at level 3 or above, or at least two peers.
  Otherwise require some previous level knowledge above level 1.
  For temple schools require the level's karma and no learned opposing
  school. Check server-issued prerequisites against a string array in
  `advancement.unlocks` (empty if missing). Use `shalille_disciple` or
  `qor_disciple` for their level 3+ lessons and `scimitar` for skill 453.
  Creation entitlements are separate from trainer access.
* Only award HP for eligible opponents actually damaged. Apply §6.5 of
  the digest with these details. At defeat capture assistants and the
  killer within the 96 m area who damaged this opponent as their current
  target. Credit a still-alive generation on confirmed death only. Never
  transfer a pending award across a logout or show a speculative gain.
  Near-level +1 requires a monster kill,
  killing blow and damage taken. Halve and suppress the roll when
  MaxHP > twice base and the opponent is below MaxHP. Use strict
  less-than on the highmark roll, cap base at min(100 + Stamina, 150)
  and reset gain chance from the **new** base. Preserve active modifiers.
* After the initial HUD and inventory, send learned abilities privately
  using a separate 208 when there are learned rows. This group is a
  complete replacement. First send stat 8 with Value equal to the total
  row count. For each spell in ID order, then each skill in ID order,
  send a pair. Stat 9 (spell) or 10 (skill) has the stable ID as Value,
  followed by stat 11 with the learned percentage, Min 1, Max 99,
  CurMax 99 (0 while suppressed). Unspecified fields are zero.
  Keep pairs together, at most 511 pairs per 208. Continuations do
  not repeat stat 8. Send a replacement on a committed ability change,
  including count zero on removal of the final learned row. No such
  groups are public. Existing frame layouts and versions are unchanged.
* Send weapon practice to the owner in a separate private 208 once a
  proficiency exists. Stat 17 carries its stable skill ID. Stat 18 has
  Value equal to the saved swing count capped at 75, with Max and CurMax
  both equal to 75. A full counter means each eligible hit can improve a
  skill. Keep the full total server-side. Other fields are zero. Send
  the pair on entry, refresh and each counted swing. Publish a held
  result only after commit. Only ability changes establish a gain.
* A school potion permanently removes that school's rows and consumes
  the potion atomically. Preserve free Blink. Riija Forget is temporary.
  Select a spell or skill at random for each started 24 power, with
  replacement. Suppress these abilities for 60000 + 787 × power +
  random(−60000,60000) ms. Do not delete learned rows. No stacking.
  Optional atrophy defaults off. For each unused entry above 2 the
  enabled check draws 1–200 below points + (50 − min(50, Intellect))
  × points / 20. Lose 1 with a used school mate or 2 otherwise.
  Mark each ability unused for the next window. Check deadlines at least
  once per simulation second while alive, including after a reconnect.
  Configure via YAML `atrophy` or `VOX_ATROPHY`. Commit an expired
  window once through the same revision gate as an award.
* Reserve potion prototypes with `school` 1–7 for forgetting that school.
  Only 105/item may consume them. Refuse an empty operation. Follow
  `pforget.kod` and warn on first use (202/13, permanent removal,
  use again to confirm). A second use of that same item by the same
  owner can commit. Clear the warning on transfer and on logout. The
  weaponcraft potion also reduces base HP by at least 1 subject to
  the normal floor. Use `max(1, random(sum/40, sum/20))` where sum
  is the prior Slash and Dodge percentage sum (`forgetsk.kod`).
  Apply the actual base delta to maximum HP and preserve current HP.
  Forget
  suppression uses `advancement.forget` with `until_ms` in Unix
  milliseconds and `abilities` as a list of typed keys
  `{id,spell}`. Persist this effect on the target before publishing.
  Ignore expired suppression during recovery, clear it at the next
  owner opportunity and refresh the private group on expiry.

#### 9.7.7 Population, encounters and loot (M7)

Use the level, difficulty, attack, resistance, spells, loot, teacher
and vendor fields in §8.2.1. The source of formulas is §8 of the
mechanics reference and the supplied `monster.kod` GetMaxHitPoints,
GetDamage and Fuzzy. Use the existing RNG and §9.1 MonsterRating.
Take one draw per inclusive random range, even if both endpoints match.

* Let `fuzzy(n) = n - n/4 + random(0, 2*n/4)` for nonnegative integers.
  A monster starts with `fuzzy(level)` below 40 and
  `fuzzy(120*level/100)` otherwise. Offense and defense are each
  `clamp(3*level + 60*difficulty,1,1500)`. Default raw damage is
  `max(1,fuzzy(level/random(10,15)))`. A defined inclusive
  `min_damage` and `max_damage` range replaces both damage draws.
  Use §9.1 hit and §9.2 equipment against players. Against monsters
  apply the target's resistance and floor ordinary damage at one.
  Keep illusion damage nonlethal. Only hostile roles are attackable.
* Spawns are horizontal discs at the specified Y, coordinates and radii
  in whole metres. Each `count` slot has its own `respawn` in seconds.
  Limits per disc are radius 0–96, count 1–256, respawn 1–86400,
  with at most 16384 slots per simulation. Validate the entire manifest
  before installation. Use prototype ID, authored disc order, then
  slot index. Reject solid positions and hostile placements in no-combat
  or no-mob-combat volumes. Bound placement work. A blocked slot retries
  after one second. On a committed defeat, retire the old handle and
  wait the full respawn interval before allocating a fresh EntityID.
  NPCs with trainer, priest, vendor and banker roles are stationary.
* Mob decisions run on owner ticks with due times staggered by identity.
  Follow §5 cadence, chase 150 ms, idle movement 1500 ms and attacks
  1000 ms, each rounded up to ticks, inclusive at the deadline.
  Acquire the nearest eligible visible living player within 16 m,
  or 32 m for hyperaggression. Break ties by lower EntityID. Neutral
  monsters retaliate. Karma aggression requires opposing signs.
  Clear dead, migrated-away, protected and out-of-leash targets.
  Constrain pursuit to the spawn disc plus 32 m. Return home after
  losing a target. Support flee at one-quarter HP, regroup, immobile,
  frequent switching, caster priority and preferred range. Use speed
  bands 2, 4 and 6 m/s. Respect collision at every sample, even for
  incorporeal profiles. The voxel movement decision supersedes legacy
  room wall exceptions. Never teleport a stuck mob. Replan after
  obstruction, abandon an unreachable pursuit after 15 seconds and
  report blocked decisions for diagnostics.
* Resolve contact and casts against the current owner positions and
  flags. Player attacks on mobs do not require PvP eligibility or
  mark a player outlaw. A lethal mob attack enters the same §9.5
  lifecycle, with the mob prototype as killer. For caster decisions
  try known, affordable, in-range spells in stable ID order, drawing
  1–100 per candidate against its own chance. Start at most one per
  attack deadline. Pay the actual mana once. No inventory or vigor
  charge. §9.3a.16 covers the generic spell routine only. The AI
  pays its own mana like the supplied orcwiza.kod. Standardize the
  AI power at 75, use §9.3a.4 with zero reduction and §9.3a.13 timing,
  and restore one point per full second after the first spend, up to
  the authored pool. Do not refresh this timer on subsequent spends.
  A pending cast precludes movement, melee and a second cast through
  the release tick. Recheck the original target at release, including
  range, sight, leash and volume protections. Interrupt on damage,
  defeat or invalid release without refund. Use the monster origin
  for damage. M7 implements direct attacks, drains, illusion wounds,
  self-heal, dispelling touch (purge) and Forget. Only eligible effects
  participate in the chance draws. M9 supplies remaining effect data.
  Without an eligible success try contact once.
* Enchant each selected equipment entry independently. Draw 1–100
  when its table chance is nonzero. On success draw one strength from
  1 through the authored strength and use it for both hit and damage.
  Keep unenchanted instance metadata as an empty object. Order entries
  by authored row even when the item prototype repeats.
* Loot chances use basis points (1–10000) with one independent draw
  per ordered entry, inclusive quantities and an optional equipment
  enchantment percentage and strength. One loot TID denotes one
  consistent ordered table. Empty loot still commits a kill. Decide
  drops once at lethal admission. A bounded worker commits the kill,
  materialized mob corpse, items, locations and ledger together with
  a unique operation identity. Retain the identity across a retry of
  a known failure. Reconcile an unknown outcome by that identity.
  Never reconstruct current ownership by replaying the audit log.
  Use separate ground items at the defeat position (kind 1) with no
  player-victim protection. A monster corpse identifies its prototype,
  has a separate durable identity from player corpses and expires in
  180 seconds. It never creates a character pending-death row.
  Use a separate mob_corpses row with unique operation UUID, unique
  kill reference, killer and mob IDs, position and timestamps. Persist
  the immutable request and minted item IDs for idempotent comparison
  and reconciliation. Append one ledger entry of kind 2 for each new
  loot root with killer character as actor, item ID and positive
  quantity. Loot generation precedes possession. This does not change
  the player death audit policy. Keep rows after visibility expiry. A duplicate
  operation with differing intent fails closed. Re-read only surviving
  original ground placements, never reissue a moved or spent stack.
  Completion is the only point that releases loot, credit and the
  respawn timer. Stale and duplicate completions have no effect.

#### 9.7.8 Cross-cell combat delivery (M7)

Use the §5.5 generator and receiver on the live path. Production supplies
a configured worker (single-process default 1) and the Unix millisecond
clock. Deterministic simulation fixtures may use worker 1 and elapsed
simulation time from the §5.5 epoch. Keep a single owner and deliver
synchronously within its turn. The target cell and generation come from
the resident registry. A source may validate, pay and compute a result
using a resident snapshot, but remote damage, miss reactions, timed
losses, healing, dispel and suppression apply through the target
receiver. Do not retry a release as a new cast, recompute its hit roll
or award the attacker twice. If a target is already migrating during
intent admission, fail before applying any effect. Once delivery starts
a handoff cannot interleave with a synchronous turn. Any redelivery
must preserve the OpID and refresh a stale route (§5.5). Never deliver
to a new entity that occupies a retired slot. Before allocating an
OpID, check same-cell locality. Local changes need no dedupe entry.

#### 9.7.9 Restorative spells and personal effects (M9-T14a)

Resolve eligibility before the success roll, then recheck on release.
Only the payment receipt starts a cast. A new failure at release
interrupts it without refund. Use the existing target, volume, sight,
trance and combat rules and §9.7.8 receiver. Unspecified target types
on earlier test catalogs keep their §8.2.3 behavior. Use integer
division toward zero and inclusive random endpoints. Power is the
accepted, snapshotted cast power. The karma and vitals in a target
formula are the recipient's current values. Karma awards belong to
the later justice system.

* For player-targeted Minor Heal, Hospice and Major Heal require HP
  below MaxHP. Use normal healing. Minor Heal gains 1–5 plus
  (power + 1)/20 plus karma/20, bounded 1–10, then an extra 2–5 for
  a player ineligible for PK. Hospice gains −3 to 3 plus power/5 plus
  karma/10, bounded 0–25. Major Heal gains 7–13 plus power/5 plus
  karma/5, bounded 0–50. Report the applied gain only.
* Breath of Life requires another player and caster HP above 10.
  Transfer floor(caster HP × clamp(karma, 10, 80) / 100), leaving at
  least ten HP. The recipient gains floor(transfer × (75 + power/2)
  / 100). Cap their HP at the lesser of 130 and 1.5 × MaxHP, or
  the lesser of MaxHP and BaseMaxHP when marked with dishonor.
  Reject a recipient already at
  their effective cap or a zero gain. Use §9.4.8 overcap healing.
* Relay requires another player with vigor below 150, outside Second
  Wind, and caster vigor above 15. Use the lowest of power, caster
  vigor minus ten and 150 minus recipient vigor. Charge 10,000
  exertion per unit and grant 12,500 negative exertion per unit,
  with §9.4.19 conversion and residuals. Plan both sides of each
  transfer before publishing either. A failed route changes neither.
  Both are vitals changes subject to ordinary snapshot persistence.
* Store transient personal effects on their owner across cell handoff.
  Take no second cost for a duplicate nonstacking enchantment.
  At most one active record per effect key. An explicit catalog
  duration in seconds overrides a default duration for a timed
  enchantment. Use unsigned tick differences with duration below
  half range. Expire at equality. Zero-duration indefinite effects
  terminate on the specified event. Discard these transient effects on
  real death or removal. Preserve the separate durable Forget and
  Second Wind rules. Trigger visible combat effects through 210.
* Mana Focus is indefinite and cannot stack. Apply its power to the
  existing mana regeneration and attack damage formulas. A move,
  taking damage, resting, an ordinary swing or a paid non-attack
  cast breaks it. A direct attack or drain spell retains it. Do not
  restart armed regeneration timers or overwrite supplied base inputs.
* For Purge choose beneficial personal enchantments on a hostile
  player. For Purify choose harmful personal enchantments on self.
  Reject an empty candidate set. Include Touch as beneficial and Hold
  as harmful. Exclude room effects, durable suppression, item modifiers
  and pending illusion refunds. Iterate in stable spell ID order. At
  power ≥60 with at least two candidates, first remove one uniformly
  chosen candidate. Roll 1–100 per remaining candidate and remove
  when strictly below power. Cures and dispels keep the original
  expiry on any surviving condition.

#### 9.7.10 Poison and disease (M9-T14a4)

After a damaging, nonlethal monster contact, test the ordered
`exposures` of its current profile. Use one inclusive draw from
1 through the authored `one_in` denominator for each absent effect.
A one applies that condition via the normal target receiver. Do not
stack, refresh or charge for a second instance. Use IDs 15 (poison),
16 (palsy) and 69 (dementia) only as effect identities. No lessons.

* Death Spider uses poison 1/10 at rate 5000 for 180 s. Dusk Rat uses
  1/6 at 10000 for 30 s. Spider uses 1/30 at 2500 for 180 s and the
  queen uses 1/15 at 2500 for 30 s. Lose 20 vigor on exposure with a
  floor of one. Every ten seconds before expiry lose floor(rate/1000)
  HP, never below one. Suppress pulses in safe-death or no-combat
  areas. Preserve the cadence on a partial cure. No catch-up damage
  after quiescence. Resist Poison lasts a uniform 450000–900000 ms
  and resists when a 1–100 draw is strictly below clamp(power,10,99).
* Battered Skeleton has separate 1/10 chances for palsy and dementia.
  Evil Ent, Scorpion and Thrasher deliver palsy at 1/10, 1/5 and 1/20.
  Zombie delivers dementia at 1/5. Each disease lasts 600 s and lowers
  effective Might or Intellect respectively by up to 15. Keep the
  natural attributes unchanged and clamp affected values to 1–70.
* Require an appropriate condition to cast a cure. Roll 1–100 once.
  A result strictly below power removes the poison or both diseases.
  Otherwise reduce each matching penalty by floor(amount × power /
  100). Clear a disease at two or less, and poison if the old rate was
  at most 100 or the new rate is below 100 or below one tenth of the
  old rate. Preserve all unrelated effects and original deadlines.

#### 9.7.11 Personal defenses (M9-T14b1–3)

Use the personal enchantment lifecycle in §9.7.9. Only one instance
of each effect can be active. A ward accepts a living player. Reject
a duplicate before the success roll, and check again at release.
Self-only spells keep their original restriction. Convert duration
to milliseconds, sample uniformly between half and full inclusive
where marked variable, then round up to ticks. Explicit catalog
durations are exact. Here p is the snapshotted cast power.

| Effect | Strength or modifier | Duration in seconds |
|---|---|---|
| Resist Acid | acid p/2 + 15 | variable 300 + 6p |
| Resist Cold | cold p/2 + 5 | variable 300 + 6p |
| Resist Shock | shock p/2 + 25 | variable 180 + 3p |
| Resist Fire | fire p/2 + 25 | variable 180 + 6p |
| Holy Resolve | unholy p/2 + 15 | variable 300 + 6p |
| Unholy Resolve | holy p/2 + 15 | variable 300 + 6p |
| Resist Magic | all spells p/3 + 7 | variable 40 + 2p |
| Magic Shield | defense +50 + 2p | 60 × (1 + (p + 5)/10) |
| Armor of Gort | absorption below | 60 × (1 + p/8) |
| Umbrella | defense +250 and undead reduction | variable 40 + 6p |
| Shadow Form | defense +30 in normal light | 60 + 3p |
| Deflect | clamp(3p/4, 10, 75) | variable 20 + p |

* Combine spell resistances with equipment before applying §9.2.16
  once. Retain the best plus worst rule after like-tag addition.
  After worn defenses and before resistance, Armor of Gort rolls
  0 through p/25, clamped to 1–4. Against weapons subtract that roll
  and cap at 15. For mixed hits subtract half and cap at 20. For
  pure spells subtract nothing and cap at 25. For an undead attacker,
  Umbrella then reduces remaining damage by damage × (p/20) / 10.
  Both preserve zero damage and have a floor of one on positive
  damage. Shadow Form adds the local light deficit to its defense
  bonus and bounds the result to 10–150 when light effects are active.
* Check Deflect after successful revalidation of a harmful,
  single-target direct attack or drain. On a 0–100 draw strictly
  below the strength, resolve the paid spell once against its caster
  at half power (minimum one). Do not reflect again. Keep the
  original attacker's cast origin and apply its defenses as the new
  target. A lethal reflection credits the defender. Only a surviving
  caster can gain drain healing. Keep the original legal check and
  avoid any extra payment, advancement or outlaw decision.

#### 9.7.12 Battle modifiers (M9-T14b4)

Use the timing and power conventions of §9.7.11. Apply temporary
attributes to the resident only. Derive effective values from
unmodified attributes and clamp once to 1–70. An effect ending in
the same tick as a new cast does not extend its original deadline.

* Hold prevents translation, attacking and spellcasting for players
  and monsters. Applying Hold interrupts trance. Process and
  acknowledge player control sequences and turns while held, clear
  held direction and run controls and emit a stop for moving players.
  Movement resumes only from fresh input after the hold. A held
  combatant can still be targeted. Ordinary Hold cannot refresh a
  live Hold. Treat expiry as exclusive, including on tick wrap.
* Bless lasts a variable (40 + 6p) seconds. Add p to offense and
  a 0–p/33 roll to landed physical or touch damage. Super Strength
  adds 1 + p/5 Might for a variable (300 + 6p) seconds.
* Karahol's Curse lasts 40 + p/2 seconds on the caster. Add 100 + 2p
  to offense and 1 plus a 0–p/20 roll to landed damage. Apply both
  attack bonuses before the offense cap, and damage bonuses in the
  order Bless then Curse after raw damage and before defenses.
  Expiry or Purge replaces any Hold with a Hold lasting one sixth of
  the full curse duration in milliseconds. Free Action cannot stop it.
* Enfeeble and Dement cause Palsy and Dementia respectively with a
  penalty of 1 + p/3 for a variable (300 + 16p) × 100 ms. Use the
  disease identity for duplicates, dispels and cures. Palsy removes
  Super Strength on onset. On creatures Palsy scales melee offense
  and raw damage to three quarters and leaves defense unchanged.
  Dement and Vertigo target players only. Vertigo subtracts 15 + p/10
  from each of Might, Agility and Aim for a variable (10 + p/2) ×
  250 ms. As a separate harmful effect it admits Purify and does not
  count as a disease.

#### 9.7.13 Disabling spells and counters (M9-T14b5)

Hold, Blind and Dazzle are hostile directed combatant spells. Exclude
the caster, Revenants (explicit creature trait) and targets already
affected by the same condition. Check these rules before payment and
again at release, including creature casts. Interrupt an affected
target's trance. Resistance at release consumes a paid spell and
produces a resolved event with zero effect. A resisted application
does not interrupt the target.

* Hold follows §9.7.12. Draw a variable 2000 + 40p ms. Free Action
  lasts a variable 180 + 3p seconds with strength s = clamp(5 + p/2,
  10, 50). Resist on a 0–100 draw ≤ 15s/100. Otherwise subtract
  duration × s / 150 milliseconds.
* Blind rolls whole seconds from n/2 through n for n = 5 + p/6.
  Dazzle starts with clamp(p/12 + (caster karma − target karma)/20,
  3, 15) seconds. Eagle Eyes lasts a variable 120 + 2p seconds with
  strength s = clamp(1 + p, 10, 100). Resist on a 0–100 draw ≤
  5s/100 for Blind or 10s/100 for Dazzle. Otherwise subtract
  duration × s / 200 whole seconds. Finally bound Blind to 3–20
  and Dazzle to 3–15 seconds. Both block attacks and magic while
  allowing movement. Creatures use their ordinary wander bounds
  without pursuit or attacks. Eagle Eyes also adds s to offense and
  one to raw damage on real projectile attacks.
* Gaze of the Basilisk lasts p seconds on the caster. When the
  defender is attacked, after legality and any shot payment but
  before the hit roll, attempt to hold the attacker for
  clamp(p × roll(20,25), 500, 2500) ms. Skip Revenants and existing
  holds. A ranged player avoids Gaze on a 1–100 roll below 50.
  Apply Free Action, bounding any shortened Gaze hold to at least
  500 ms. The current swing still resolves. Never retaliate through
  the spell-damage path or on unpaid shots.

#### 9.7.14 Dishonor and movement exertion (M9-T14b6)

* Mark of Dishonor is a nonstacking hostile combatant spell.
  Following the supplied `dishonor.kod` and `player.kod NewHealth`,
  it caps HP at BaseMaxHP immediately and during healing, including
  regeneration, drain and Breath of Life. Apply normal spell caps
  as well. A player remains marked for 120 + 4p seconds. Negative
  karma also charges 200,000 exertion once and reduces rest recovery's
  upper limit by (threshold − 10) × (−karma)/100, rounded down.
  Capture the reduction on application. Bound the effective limit
  below by ten, including during Second Wind. Reflect that limit on
  the private vigor stat. Preserve the underlying durable threshold
  and never replay the initial cost on removal. Reconcile health
  deadlines on removal. It imposes no separate casting restriction.
  A creature is marked for 120 seconds and switches to the caster
  if eligible under its ordinary pursuit rules.
* Use the authoritative speed in decimeters per second for each
  successful player movement tick. As in `user.kod`, compute an
  exertion rate of 2 × floor(speed × 5/6)² per moving second.
  Haste lasts a variable (5 + floor(15p/100)) minutes and scales
  this rate by (100 − p)/100, truncated. It leaves movement speed,
  run eligibility and ordinary spell costs unchanged.
* Average over each tickHz successful translation ticks, carrying
  fractional exertion forward. A partial step into a wall counts
  once at its attempted speed. A fully blocked or failed move, a
  stationary turn, a teleport or a generic nonplayer costs nothing.
  Account after successful handoff and before the vitals deadlines.
  Held directions cost the same as fresh controls. Keep the transient
  subsecond accumulator through handoff and reset on death or exit.
  Preserve the exertion conversion and Second Wind rules in §9.4.

#### 9.7.15 Special monster actions (M9-T14b7)

Use explicit seed traits. Keep §9.7.7 movement, visibility, volume
and pursuit limits for all creatures, including Revenants. Resolve
on the owning cells. The following actions are innate. They have
no reagent, mana or inventory debit and no separate trance.

* Guards initiate pursuit of murderers only. Outlaw status alone
  does not qualify. Preserve neutral retaliation. A Revenant has
  a one in ten chance per legal melee attempt, before the hit
  roll, to charge the target current vigor × 1,000 exertion.
* Before ordinary spell selection a ranged creature may try one
  missile per attack opportunity. Require sight. Chieftains and
  Icepeople throw a spear at distance² < 666, with chances 1/6 and
  1/5 respectively. An Iceperson regenerates its spear after 10,200
  ms. The Mollusk Monster throws a rock on a 1–100 draw below 50
  at distance² > 4 and ≤ 100. A successful attempt consumes the
  opportunity even on a miss. Use the same attack tags and creature
  damage, excluding parry and contact transmission. A failed
  attempt allows ordinary attacks. Keep line-of-sight decisions
  independent of NoMagic for these physical missiles.
* A hostile Lich can Blind for 20–30 seconds before ordinary
  Eagle Eyes and duration bounds. A Lupogg King can Hold for 30–45
  seconds before Free Action. These replace their earlier approximate
  spell weights. Require allowed magic, pursuit, sight and ≤ 32 m.
  Against an eligible target outside melee use this innate attack.
  Within melee try it with probability 1/15 and 1/12 respectively.
  The normal spell list and melee remain available otherwise.
* These two bosses can counter a paid directed hostile spell at
  release or a committed ranged shot before the hit roll. Use 1/7
  for the Lich (always for a Qor spell) or 1/5 for the King. Use
  the same eligibility, control duration and protection rules as
  above. A counter consumes the incoming paid action without damage,
  including when the caster resists the control. Never roll a
  counter on an aborted debit, invalid target or other reaction.

#### 9.7.16 Seamless room effects (M9-T14c1)

* A room spell uses the caster's authoritative location at release
  as a fixed center. Its default radius is 20 m. Use inclusive 3D
  distance and clear sight across cell boundaries. NoMagic protects
  an occupant from these effects. Recheck combat and PvP protections
  for hostile actions. Movement into or out of a region changes
  eligibility directly, independent of network visibility.
* Index effects by the cells their bounds intersect. Iterate in
  release order, including for simultaneous expiries. For the same
  effect at a point take the strongest eligible instance, then the
  oldest on a tie. A finite duplicate centered inside an existing
  field of that kind is ineligible. Permit one live instance per
  caster per effect, with at most eight active fields per caster and
  4,096 for the process. Check capacity before payment and release.
* Store immutable casting inputs and the full source EntityID. A
  finite enchantment survives a handoff, never follows the caster
  and ends at its exclusive tick deadline. End on source death,
  removal, dispel or invalidation. Do not retain source entities,
  mint loot, use goroutines or persist an area across restarts.
  Sustained effects additionally require a live channel (§9.7.17).
  Never charge for an unsupported effect. In particular Truth,
  Civility, Conciliation, Sacred Resonance, Profane Resonance and
  Disharmony keep their catalog metadata without the §1 excluded
  hinder matrix.

#### 9.7.17 Sustained channels and restorative songs (M9-T14c2)

* One sustained room channel per caster. Charge initial mana and
  reagents through the normal player transaction. Start the field on
  successful release. Each full drain interval, before vitals
  deadlines, spend the configured recurring mana once on the owner
  through the ordinary mana mutation and dirty snapshot path. If
  fewer than one payment remains, end at the next deadline without
  overdrawing. Do not retry a missed interval as multiple payments.
  If a player write is still pending at a payment boundary, suspend
  the effect until the charge can run. Never edit a held image.
* End on damage, movement input, attack, starting rest, another paid
  cast, entry into NoMagic, dispel or loss of the source. Stop
  voluntary performance by starting rest or moving. Broadcast one
  interruption when ending a live channel. A failed payment cannot
  start a channel. Disruption does not refund any prior charge.
* A song requires a carried lute (3055) or fine lute (3052) directly
  in the pack. Check before payment, at release and during service.
  The equipped Jala necklace (2522) keeps a performance active through
  damage, movement or physical attacks. The area stays anchored and
  ends when its performer leaves it. A song's volume is
  max(1, power × drain × 1000 / drain_ms). Only a strictly louder
  performance can replace the songs covering a new center. Where
  performances overlap, use the loudest and then the oldest.
* At health, mana and rest timer creation or rearm, sample the local
  Restorate, Rejuvenate or Invigorate power respectively. Fall back
  to the resolved player runtime input when no matching song is
  active. Existing deadlines never restart merely because a song
  starts, ends, or changes occupants. Keep §9.4's original formulas.

##### 9.7.17.1 Instrument power and replacement

Use the strongest directly held instrument for the Jala primary bonus.
The lute supplies 20 and the fine lute 30. Neither stacks. Preserve
the secondary MaxHP/12 bonus capped at ten. Use the resulting power
for the performance even after a later instrument swap. Compare
volume at admission and release. A new performance at an occupied
point ends all quieter performances covering that point only after
the new field has started. A dormant field cannot regain precedence
after such a replacement. A pending transaction never creates two
running performances for the same caster.

#### 9.7.18 Combat and utility songs (M9-T14c3)

All use §9.7.17. Sample the winning song on player entry, after
movement, on change of performance and before a dependent action.
No effect stacks through overlapping song areas.

* For Mirth or Melancholy, roll 1–100 once per listening player
  per entry. On a result strictly below power, add 100 offense
  and a 1–5 raw damage roll against negative karma for Mirth,
  positive karma for Melancholy. Zero karma never qualifies.
  Resolve at actual attack time, after any ammunition payment.
* Mana Convergence adds 25 + p/2 to local spell power before
  equipment adjustments and the final bound. Exclude Antimagic Aura.
* Warp Time stretches player trances by (100 + p)/100. At admission
  use integer milliseconds before tick rounding. At release of the
  debit and each owner tick, recheck area membership. On power
  change rescale just the remaining ticks by the new factor divided
  by the previous factor, rounding up. A completed deadline is due.
  Do not reset progress or apply a second charge.
* Jig suppresses monster combat for all occupants and item use
  and equipment changes in the area. Nonperforming players dance
  with hands free, temporarily suppressing hand and offhand gear
  for combat without changing ownership or durable slots. Use
  opcode 210 resolved Jig for dance entry. Remove these restrictions
  as soon as the player is outside the winning song. Keep normal
  player safety checks, movement and noncombat transfers.

#### 9.7.19 Local magic restrictions (M9-T14c4)

Check the current position both before player payment or monster
mana debit and at release. A blocked paid cast is interrupted once.
An item use is not a learned cast. For the harmful restrictions
below require PK eligibility outside kill zones and arenas. Deny
admission in no-PK or no-combat areas. Enforce these protections
at the affected player too. In ordinary territory the outlaw
declaration on Silence and Shalillebane requires safety off for
lawful players. Include the flag in the committed payment.

* Silence is a channel with the §9.3 drain. It is banned in arenas
  and blocks learned casts including the caster's. Physical attacks
  do not break Silence. On release roll p/2 through p once against
  any winning song. A strictly higher roll ends that performance.
* Spellbane follows the Jala rules. Compare spell power, not song
  volume. A strictly stronger Spellbane blocks a learned cast.
  Both restrictions always stop silenciable monsters, including
  innate control and counters. Dark Angels and Xeochicatl ignore
  Silence and the unconditional monster block. A stronger Spellbane
  still wins. Respect no-mob-combat and no-combat areas.
* Antimagic Aura lasts a uniform whole number of seconds between
  (60+p)/2 and 60+p. Subtract 25+p/2 from local player spell power,
  except Mana Convergence. Combine both area modifiers before a
  zero floor, equipment and the final bound. Sample at admission.
  Multiply the upper bound of a monster casting or missile chance
  roll by 3/2, truncating once. Keep guaranteed actions guaranteed.
* Qorbane and Shalillebane last a random half to full (45+3p)
  seconds in milliseconds. Once after a successful Qor or Shalille
  release respectively, apply holy or unholy damage equal to
  p × released level × d(8..12) / 300. Use the strongest covering
  field and the live source. Require a legal hostile magic hit
  including reach and safety. Apply §9.7.1 attribution, defenses,
  death reservation and event delivery. Feedback is damage only
  and never triggers another cast or school check.

#### 9.7.20 Combat fields and death reactions (M9-T14c5)

Use the strongest covering field of each kind with no stacking.
Resolve attack modifiers for current player occupants at the
actual swing or paid shot, including touch attacks.

* Truce prevents monster combat in either direction as for Jig.
  Duration is a random half to full (20+p) seconds in milliseconds.
  Reject in arenas and where monster combat is already disabled.
  In no-PK towns require a real hostile other than a Revenant.
  A non-PK caster cannot shield another player who attacked a
  player in the previous 15 minutes. Track that window in-session
  for directed hostile actions and inflicted area damage.
* Killing Fields adds 2–5 raw damage per landed attack and lasts
  50+p seconds. Forces of Light adds 50+p offense for positive
  karma and lasts 6 × (p/3+1) seconds.
* Discordance requires a local room enchantment at both checks.
  At p ≥ 60 remove one uniformly selected field. In release
  order, remove each remaining field on d100 strictly below p,
  halved for Jala. Apply channel cleanup. Exclude walls and
  personal conditions. The Yeti uses its seeded 50% spell chance,
  ordinary mana, range, silence and trance checks and power 75,
  and cannot cast it on an empty area.
* Death Link lasts 70+p+d30 seconds. On a real death in the
  field capture its source and grant two independent d5 gains
  to that player for normal HP and capped mana after persistence
  confirms the death. Multiply both by four on player death.
  Skip the victim, illusions and non-reward spawns. Capture at
  the lethal position before relocation, grant once regardless
  of later field expiry. Hold gains behind existing payment
  barriers. Discard if that entity dies, disconnects or is fenced.
* Martyr's Battleground lasts a random half to full (45+3p)
  seconds in milliseconds. Use player.kod RevenantChance with
  guild and faction modifiers absent. On unlawful player death,
  sample the killer's field and HP. Compute 10 + 10 × killer
  base HP / victim base HP + absolute karma difference / 20
  + clamp(20 × remaining HP / killer base HP, 0, 20). Clamp
  to 2–30 then add 5 per unlawful kill this life in the current
  session including this one (cap count at 20). In the field
  add (50+p)% of this result. On d100 strictly below the result
  mark the killer haunted (0x100) after confirmation.
* Create one Revenant (1050) per haunted player, targeting that
  player only, at level 110% of base HP + 7 per counted kill,
  difficulty clamp(base HP/12, 4, 9), opposite karma. Recreate
  from the flag on recovery at 150% and difficulty clamp(base
  HP/10, 4, 10). Keep §9.7.15 movement and protection rules.
  Retry blocked placements at most once per second. Remove on
  target loss, safe entry or leaving the leash. Killing the
  pursuer clears the flag. Keep the existing death penalty clear.
* Reserve configured spawn slots inside the global population
  cap. Use spare capacity for ephemeral creatures with their own
  identities and optional deadlines, without consuming a static
  respawn slot. Retire on expiry, owner death or exit. No loot,
  advancement, Death Link reward or permanent respawn for these
  creatures. Handle their deaths on the simulation owner.

#### 9.7.21 Light and local spell effects (M9-T14c6)

These are local enchantments. The global weather and hour cycle
remain out of scope. Use the existing 207 and 208 stat format on
the owner's handle. Extend §9.6 with ID 12 for perceived light
(0–255, neutral 164) and ID 13 for transient visual effects
(0–255, bits 0–5 for blind, Jig dancing, Flash, Winds, Sandstorm
and Heat). Send the current state on entry and changes on owner
ticks. These values carry no authority and are never saved.

* Light adds 25+p and Darkness subtracts 25+p. Durations are
  random half to full (45+3p) and (30+2p) seconds respectively,
  rolled in milliseconds. Use 164 at baseline. Night Vision
  adds 50+p to the observer's light and lasts a random half to
  full (1500+25p) seconds. For Shadow Form use the light at
  the defender plus the attacker's personal light in place of
  constant neutral lighting. Add clamp(30+164−light,10,150) to
  defense against each attack. Personal light never benefits
  another observer.
* For Flash, check a legal hostile magic action in sight at
  each occupant except the caster. Roll d100 ≤ 33+2p/3 once
  for each. Interrupt player casts and channels, show a 750 ms
  whiteout to affected players and the caster, and hold eligible
  monsters for one second without Free Action. Keep other
  eligibility and Revenant immunity. Use §9.7.19 outlaw rules.
* Winds lasts 60 to 60+p seconds (millisecond range). Reduce
  Aim by p/4 in Winds and p/3 in Sandstorm, floor 1, for
  offense and ranged damage. After the ammunition debit check
  Winds then Sandstorm for a spoiled shot. A d100 strictly
  below clamp(10+p/2,25,60) or clamp(10+p/3,15,40) respectively
  produces a miss. Stop at the first successful interference.
* Heat and Sandstorm use §9.7.19 area admission and affect
  players including the caster. Check live source, legality,
  distance and sight before damaging other players. Allow
  seeded monster Sandstorm casts against legal targets only.
  No damage into protection, across a blocked ray or during
  a locked player change. Per effect use the strongest field.
  Check entry after movement and on creation. Apply at most
  once per effect per player per tick. No backlog on resumption.
* Heat lasts 300 seconds, with period floor((170−p)/10) seconds.
  On later entry or each period inflict fire damage from worn
  chest armor. Assign leather 1, chain 2, scale 3, plate 4 and
  Nerudite 2. Require an integer heat value in 0–255 only on
  chest armor, omitted means zero.
* Sandstorm lasts 80+p seconds with ten-second pulses. For
  each pulse apply (1+p/10) × 10000 exertion and 1+p/30
  generic spell damage. Use power zero for the immediate entry
  effect including creation. Apply defenses and cap final loss
  at current HP−1. For both periodic spells skip a full pulse
  if its following period reaches or passes expiry, leaving
  just the final expiration timer.

#### 9.7.22 Area actions and mana nodes (M9-T14c7)

* Mana Bomb needs at least 12 player mana and the §9.7.19
  permission checks. On successful release consume remaining
  mana M once. A monster uses M = p/3 instead. Affect legal
  targets within 6+p/20 meters with clear sight. Other players
  lose M/2 + (M/2) × p/100 mana. Monsters affected by a player
  cast get +1000 to the upper bound of casting and missile
  rolls for ten seconds after the Antimagic Aura adjustment.
  Do not stack this penalty or charge monsters the player pool.
* Only relevant, legal monsters in range and sight respond to
  Bait or Holy Symbol. Bait retargets on d100 < 25+p/2 for
  idle creatures and 25+p/4 for occupied creatures. Holy Symbol
  affects only undead. Compute 3p/4 + caster base HP − level/2
  + caster karma − creature karma, subtract 5 if already targeting
  and clamp to 2–98. A strictly lower d100 turns the undead
  against the caster in fear for 540000/difficulty milliseconds.
  Flee from that caster and suppress attacks against them until
  expiry. A roll above chance+25 causes ordinary aggro instead.
* Install static mana nodes as kind 7 world entities using the
  §9.7.5 create/remove and visibility path. Use the single-bit
  prototype IDs 1 through 4096 from blakston.khd except 1024
  (guest-only). Reserve 512 for the Fey double and 4096 for
  the Avar node with a world-provided alignment −1, 0 or +1.
  Reject a nonzero opposite karma sign on that node. M10 places
  the 12 nodes in both world modes. Extend §6.3 and §9.6 with
  105 kind 2, using the existing u32 ID for a visible world
  handle. Check the actual node, clear sight, distance strictly
  below 3 m, active state and no-magic at both endpoints.
  No duplicate meld. Apply §9.4.12 to current effective Mysticism,
  increase maximum mana without refilling and store the exact
  bonuses under advancement.mana_nodes (decimal ID to bonus).
  Melding uses the critical character write and HUD refresh.
* Nodeburst requires an owned node and no successful use today.
  Use UTC days from the injected server clock and persist
  advancement.nodeburst_day as floor(unix seconds / 86400).
  Reject clock rollback. On paid release pick uniformly in
  descending ID order among ordinary nodes, only considering
  512 and 2048 when others are exhausted. Strip the selected
  bonus from maximum mana. With n nodes before removal, gain
  g = n² + n² × p/100. Add g mana up to 250 without reducing
  a preexisting overage and g/2 HP using normal healing. Commit
  the node list, day and adjusted vitals together. Only a
  confirmed release emits success, school feedback and practice.
  Failed, interrupted and repeated completions cannot consume
  two nodes. Preserve unknown advancement fields.

#### 9.7.23 Additional wall formations and Sweep (M9-T14c8)

The existing fire, lightning and illusion lines retain §9.7.4.
Publish each placed point (including fillers) as a transient kind 8
object with its own non-reusable handle and the spell ID. Use the same
AOI lifecycle as ground drops. Reject solid, out-of-world, obscured
and NoMagic positions, and NoCombat for harmful elements. Prepare
the complete formation before replacing an older one. An obstructed
cast with no valid points leaves the old formation alone. Retire
each point exactly once on expiry, destruction, replacement, caster
death or departure. Only brambles accept attacks. Ordinary Fog is
visual cover, with no blindness or change to server collision.

Use the supplied wall scripts and a 1 m voxel footprint for the
following new formations. Orient lines to the caster and square
formations to the world axes. Center a 3×3 square two metres forward
for Fog, Poison Fog and Spider Web. For Ring of Flames require a
hostile combatant in range and clear sight at release, then place the
eight adjacent points around its current position. Leave the center
empty. Test at most one new point per target per formation at once
using half-open squares [−0.5, 0.5) on both horizontal axes, vertical
difference ≤1 m. Apply §9.7.4 safety and sight from each point.
Each active point has its own affected set and §9.3b.12 cycle. Round
lifetimes to ticks after applying the following inclusive rolls, where
p is spell power.

- Ring uses active fire with maximum damage clamp(p/5,1,20) and
  normal fire lifetime. Keep the §9.3b.12 fire line cap unchanged.
- Fog lifetime is clamp(750 × random(b−15,b+15),22500,150000) ms
  with b = clamp(p+20,15,95). Fog has no active cycle.
- Web and poison use b = clamp(4p/3+20,20,130). Roll b±20 seconds,
  clamped to 20..150 for webs and 30..200 for poison. Poison players
  for 180 s at loss rate 5000 on d100 < min(90,50+p/2), subject to
  resist poison. A live poison can refresh on a further 1-in-30 roll.
  Keep a single pulse schedule.
- Spider Web affects actual horizontal movement only. Hold for an
  inclusive random h−2..h seconds with h = min(5,3+p/33). Multiply
  whole seconds by 3/2 for monsters, truncating. Honor the supplied
  Web exclusion list as a creature trait. Bind movement only. Discard
  held direction and stop motion without interrupting combat or
  extending an active web.
- Bramble Wall is a five-point line one metre forward. Set HP to
  clamp(p/2,10,50). Use the usual ±20 s jitter and 30..200 s clamp
  with base clamp(3p+45,45,270). Deal 0..min(5,p/15) slash damage.
  Zero is a miss. Brambles are stationary and grant no rewards.

Sweep takes no manual target. Resolve at the caster's feet within
the catalog reach of 3 m and clear sight. Choose up to clamp(p/6,2,15)
eligible ground roots without replacement using the injected RNG
over stable handle order. Apply normal ownership, protection, bag
and capacity checks to every root. Exclude corpses, claimed objects
and all statics. An empty release collects nothing. Use one operation
to reserve every selected root and commit all moves, ledger entries
and revisions together. Keep the paid cast distinct from item movement.
Emit success and practice only on proven completion. Abort releases
all claims, and uncertainty fences the affected player and hides
unverified roots until recovery.

#### 9.7.24 Mystic Touch and Spore Burst (M9-T14d1)

Complete the direct transfer and cloud families using the supplied
MysticTouch, SporeBurst and ActiveSporeCloud scripts. For Mystic Touch
require another live player, caster mana > base cost + 5 before
charging and target mana below min(75, 3×MaxMana/2). On release take
clamp(p/2,10,55) percent of remaining mana, at least one, keeping
at least the base mana cost in reserve. Limit the debit to the gain
the recipient can use. Apply both sides as one owner action, allow
overcap and reconcile both mana timers. Retain the normal cast charge.

Spore Burst is a stationary cloud centered on the caster at release.
Use one active center with inclusive radius r = clamp(p/30,1,3) m,
a passive visual footprint of unobstructed integer offsets inside
the disc, and an exact lifetime clamp(2p,30,200) seconds. Require an
active center. Use §9.7.23 cleanup, safety and sight. Each periodic
cycle only clears suppression. Apply the normal Hold including Free
Action for 5+r seconds on actual movement through the cloud. Never
charge a second spell cost. Web-specific immunity does not apply.

For the M9 coverage gate, §8.2.3 excludes Shatter Lock (139) with
guildhall access, plus the six Jala school counters. Test all seven
as recognized but ineligible before payment. Resolve every other
catalog ID, including multi-caster spells through their stated
Voxilian rules.

#### 9.7.25 Rescue and Elusion (M9-T14d2i–iii)

Both are self casts. Use the supplied settings.kod values. Deny
departure for 600 s after attacking a player. Use the same timestamp
as the 900 s aggressor flag, evaluated at admission and departure.
Exclude Arena, Underworld, NoMagic and solid or invalid endpoints.
Recheck the destination and caster at departure. A failed departure
does not refund payment. Relocate like Blink, retaining the session,
clearing held input and rewind history, and publishing a stop at the
destination. Break other ongoing trances and cancel out-of-reach trades.

- Rescue schedules one return to the server's home after
  15000 − floor(15000p/400) ms plus a 50% chance of adding an inclusive
  5000..10000 ms. Round up to ticks. A second Rescue cannot stack.
  The timer survives movement, unrelated casts and damage, waits behind
  pending writes and is discarded on death or departure from the world.
- Elusion requires a named travel site within 12 m and at least one
  other valid site. The world supplies up to six distinct public
  settlements, never a client coordinate. Draw clamp(p/16,1,6)
  alternatives without replacement, limited by available destinations.
  Send the choices privately. Accept the first unmuted 117 speech
  during the next 30 seconds as an exact case-insensitive name after
  trimming outer whitespace. Consume that message privately. An invalid
  choice, interruption or timeout ends the paid trance without travel.
  Spend the cost and roll for practice at most once.
- Use channel 0 of 209 on the current controller's own visible handle
  for private spell prompts and outcomes. Only successfully validated
  speech can supply a spell answer. Preserve the existing routing of all
  other chat. Never broadcast answers or forward names to observers.
  The same prompt and answer rules apply to other spoken-choice spells
  except where a spell defines its own timeout.

#### 9.7.26 Prism rituals and Shadow Rift (M9-T14d2iv)

Supply a three-sided prism as a single portable miscellaneous item
(3103) at the Saltwind provisions vendor, one per listing for 500
coins. This increases the shipped totals to 182 items and 97 listings.
Use the normal commerce, drop and pickup paths. The ceremony is an
ephemeral effect over an actual unclaimed ground root, never a new
inventory location or client-chosen operation. Reject attempts to
join a different ritual on an occupied prism.

- Resolve the closest clear compatible prism within 8 m, breaking
  ties by entity ID. Respect NoMagic, ownership protection and
  pending claims at admission and release. Refuse a fourth participant
  and duplicate contributors. The first release exclusively claims
  the item until the last contributor leaves. Ordinary pickup and
  Sweep obey the same claim. Use the existing catalog cast times for
  forming the circle, then the exact drain intervals.
- Following MultiCastSpell and Prism, add p/2 power at each entry and
  clamp((p+1)/25,1,4) per paid pulse using that caster's power. Keep
  charge as casters rotate. Stop on movement, damage, death, departure
  or insufficient mana. A pending critical write suspends participation
  until reconciled. Release once with all three distinct casters active
  and enough charge. Reset on release or when the last caster leaves.
  Train and publish success only on effect resolution.
- Thresholds follow the supplied scripts. Shadow Rift needs 1500,
  Hunt 5000, Blood Inheritance 3000, Bond 6000 and Summon Cow 2250000.
  A threshold is shared across the circle. No guildhall ritual.
- On first completion of Shadow Rift remember the prism's location.
  Store the attunement by durable item identity in the running world
  so it follows ordinary pickup and re-drop. Attunements, like other
  spell effects, reset at process restart. Bound to 4096 active
  attunements and rifts. Repeating the ritual at least 20 m from the
  remembered site opens a one-way rift at the new location for 30 s
  and consumes the attunement. Reject overlapping portal endpoints,
  invalid destinations, Arena, Underworld, NoMagic and solid points.
  Emit kind 9 creation and retirement once. Actual movement into 1 m
  of the center with sight may transport a live player, subject to
  §9.7.25. Clear movement and history, keep identity and recheck both
  ends. Stationary occupants stay put.

#### 9.7.27 Perception, communication and tracking (M9-T14d3)

Use the supplied user, player and spell scripts for formulas.
Only public character names participate in spoken targeting. Do not
forward account names, tokens, private messages, precise coordinates,
database keys, raw karma or hidden inventory. Use §9.7.25 private
notices and retain the handle, visibility and mute rules in §9.6.

- Foresight is hostile and player-only. Report up to clamp(p/4,1,10)
  distinct learned spells and skills to the caster. Follow the source
  interleaving and bounded random hops. Identify abilities by namespace
  and catalog ID. Show bands separated at 16,32,48,64,80,90.
- Eavesdrop is a self channel costing one mana every
  500+100×floor(p/10) ms. While active, hear ordinary public speech
  within yell reach (96 m) from visible senders. Never widen emote,
  group, service or spoken-choice delivery.
- Detect Good, Evil and Invisible each last half to all of
  2400(100+p) ms. A positive viewer with Detect Evil highlights
  enemies below −10 karma, and a negative viewer with Detect Good
  highlights those above 10. For creatures require greater absolute
  karma than the viewer. Detect Invisible replaces the hidden drawing
  effect with a highlight. As in user.kod these are display flags.
  Retain ordinary combat targeting and the same AOI handle.
- Fade hides for 120+5p seconds until trance interruption. Invisibility
  hides for half to all of 20+2p seconds and adds 25+p defense.
  Cloak lasts half to all of 300+33p seconds, with a tracking
  misdirection chance d100 < clamp(p/2+5,10,50).
- Send viewer-specific 207 stat 14 as an appearance bit mask on the
  subject's handle. Use hidden 1, detected invisible 2, evil 4, good
  8, anonymous 16, feigned death 32, disguise 64 and morph 128. Use
  stat 15 for an apparent prototype and 16 for an apparent kind.
  Zero clears each override. Send nonzero cues after creation and
  changes including clears to current viewers only. Recompute existing
  subjects for changed observers. Render appearance independently
  from authoritative kind, interactions and handles.
- Seance requires the last confirmed player murderer to be online.
  Report a 32 m cell, substituting a distinct cell on a failed check
  or a successful Cloak roll. Success requires d100 ≤ clamp(p/2 +
  karma/3 + min(MaxHP,100)/4,15,99). Cache a false reading for half
  to all of clamp(300−7p/5−karma,60,300) seconds. Notify a located
  target. Never change the tracked identity on an aborted death.
- The first Hunt caster names a live player during a ten-second
  private prompt. Later contributors join that prism's target.
  Forbid self-hunts and contributions by the quarry. Require a live
  target through ritual completion. For the next 1800 seconds
  privately report its cell and changes to those contributors,
  applying Cloak at each change. Notify the target and retire on
  expiry, death or departure. A new session inherits no tracking.

#### 9.7.28 Personal illusions and their removal (M9-T14d4)

Use the supplied Denial, Anonymity, IllusionaryForm, Morph,
FeignDeath, player and room scripts. Keep the authoritative identity
throughout. Use §9.7.27 flags and clear each affected field at expiry,
dispel or interruption. Temporary modifiers never become permanent
through saves, commerce, death or reconnect.

- Denial requires missing health. Grant the missing normal HP and
  after clamp(random(10000,20000)+1000p,20000,120000) ms take back
  gain−floor(floor((p+1)/5)×gain/100), leaving at least 1 HP if alive.
  Do not interrupt a new trance on repayment. Persist the value that
  would remain after teardown. Never revive a dead player.
- Anonymity lasts (1+floor(p/10)) minutes. Anonymous and morphed
  victims do not cause outlaw or murderer status for attackers.
  Still enforce both players' PK eligibility, volume and range rules.
  No changes to account or chat ownership.
- Support the 42 CanMorphTo templates from the shipped creature
  roster, in ID order. While casting, a private spoken creature
  key can steer either form early if p > level+random(0,10)
  (Morph at 99 always succeeds). Otherwise resolve the normal
  weighted choice at trance expiry. Set w=p for Morph, floor(1.3p)
  for Illusionary Form. Weight is level for level≤w, else
  w−2(level−w), clamped to 1..100. Exclude weights below −99 for
  Illusionary Form. Draw 0..sum inclusive and subtract to first ≤0.
- Illusionary Form lasts half to all of 90+2p seconds. Show the
  chosen creature's prototype and kind. It cannot replace either
  active form. Morph replaces Illusionary Form, never another
  Morph. Scale creature level by a 90..110 percent roll to H ≥ 1.
  Apply −trunc((MaxHP−H)×p/100) to MaxHP with normal minimum 20,
  storing the actual delta. Duration in seconds is
  floor(floor((60+3p)×originalMaxHP/H)×random(80,120)/100).
  Restore MaxHP with the inverse delta. Current HP follows ordinary
  overcap and decay rules. Use the template's melee damage, signature,
  rating, exposures and resistances. Suppress worn gear except the
  soldier shield (2406) while morphed and deny equipping. This is
  reversible without rewriting durable slots.
- Feign Death breaks either form. Project a corpse on the same
  player handle, without creating any lootable corpse or actual
  death. Add 3p defense and prevent ordinary monster pursuit.
  End on normal channel disruption or depletion, draining 5 mana
  per 5000 ms. Drop eligible hand and head items, and other eligible
  carried roots on d100 < clamp(10−floor(p/10),1,10). Use death
  retention policy and always exempt Riija Sword (2009). Move whole
  subtrees once by ascending root ID. All drops use one critical
  transfer and one revision receipt per dropped root. Publish them
  and start the channel only after commit. A failed transfer cannot
  start the illusion. No fabricated server death or chat event.
- Dispel Illusion requires a PK-enabled caster for personal and
  object effects (explicit PK flag or §9.7 PK eligibility). Within
  20 m and sight outside NoMagic, roll d100 ≤ clamp(p,10,99)
  independently in stable order for Riija conditions, Fade,
  Invisibility, Forget, illusionary losses, personal Riija channels,
  illusion wall elements and transient illusion creatures. Skip
  frozen participants and respect NoPK and target eligibility for
  other players. Use existing teardown, refund, private ability
  refresh and retirement paths. Never cancel pending durable work or
  generate rewards for removing an illusion.

#### 9.7.29 Summoning, allegiance and copied attacks (M9-T14d5)

Use the supplied SummonReflection, EvilTwin, Apparition, Seduce,
SummonCow and monster scripts. Adapt the room census to 20 m around
the caster. Count living hostile templates, including summons. Deny
summoning if the current count exceeds 25 (15 for Apparition) or if
more than 18 summons already exist. Apply the source's additional
limits below, the global entity budget and a valid open placement
outside NoCombat, NoMobCombat and NoMagic. Check again at release.
Temporary creatures never generate treasure, respawn or grant health
gain on defeat. They belong to the caster's live session.

- Summon Cow uses the existing prism rules. Deny when more than
  five cows are present. Spawn one 1009 at the first remaining
  contributor on success. Use ordinary non-aggressive creature AI.
- Controlled allies follow the owner's current eligible opponent,
  or approach the owner within 2 m. Fixed-target summons never
  retarget another bystander. Use existing chase, attack and sight
  deadlines, pathing, 32 m leash and cross-cell routing. No attacks
  while owner or target is frozen. Recheck owner and target
  eligibility at each attack, including PK protection, safety,
  line of sight and volumes. Credit controlled damage, unlawful
  attacks and kill processing to the owner. Never duplicate payment,
  ammunition or weapon training. End fixed-target summons on owner
  or target departure, death, recovery fence or leash loss.
- Reflection requires PK eligibility. Deny if over ten reflections
  nearby. Spawn 1049 with max(1,p/5) HP at the caster. Each copy
  independently debits the owner one mana every eight seconds.
  Defer due drain and activity during pending writes, drop the copy
  if unpaid. Evil Twin forbids a second local twin, self or a
  morphed victim. Spawn 1021 on the chosen player. Redirect to one
  of that player's existing local copies on a successful one-in-two
  roll in entity order. Display copies as players through stat 16.
  Copy the original player's current attack rating, defense and
  ordinary melee damage and signature, using an unarmed stroke for
  missing or incompatible equipment. No copied private inventory
  or learned abilities cross the wire.
- Apparition is a hostile combatant cast. Exclude NoPK, require
  a legal opponent and select a uniformly random local natural
  creature template. If none are available, roll 1..60 against
  thresholds 5, 15, 35. Below power 35 choose Scorpion, Spider,
  Spider Baby, Giant Rat. At powers 35..65 choose Red Ant, Slime,
  Spider Baby, Centipede. Above 65 choose Troll, Fungus Beast,
  Red Ant, Slime. Spawn the chosen illusion at the opponent with
  max(1,normal HP/5). It only uses template melee.
- Seduce 103 accepts a combatant. Correct the earlier creature-only
  seed target. Player casts convey private flavor notices and no
  forced actions. Refuse previously controlled or summoned creatures,
  brambles, Revenant, Lich, Dead Lich, Lupogg King, Ghost, Spider
  Queen, Orc Pit Boss and Yeti. Compare
  min(2×MaxHP,(MaxHP/2+Intellect+random(0,25))×clamp(p,25,100)/100)
  against the creature's actual maximum health. Above it, stop
  hostile activity and follow the caster as an ally. Below a
  quarter, provoke retaliation. Otherwise leave behavior unchanged.
  Follow the live EndEnchantment loop, draining floor(level/10)
  mana every two seconds until unaffordable, separated beyond
  20 m, dispelled or either participant leaves or dies. Preserve
  the existing natural creature and its original profile and slot.
  Do not convert a summoned object into a durable possession.

#### 9.7.30 Corpses, Final Rites and alignment (M9-T14d6)

- Final Rites 133 targets living undead combatants in a hostile
  20 m room cast. The supplied GetTargets never consumes a corpse.
  Apply the existing room, safety, sight and volume checks. Use
  max(0, random(1,5)+p/20+2×((casterKarma−targetKarma)/40)) holy
  spell damage per eligible undead, through normal mitigation and
  defeat. Only MobUndead profiles qualify in this catalog. There
  is no Necromancer Amulet. Shadow Amulet does not qualify.
- Portal of Life 110, Animate 114 and Defile 49 require a specific
  live player corpse, kind 5. Recheck the same handle at release,
  with clear sight, 3 m reach, magic allowed at both endpoints
  and whole seconds strictly before expiry. No loot, mob remains
  or Feign Death projection is a substitute. Serialize by corpse
  through asynchronous resolution. Do not retrain on retry.
- Portal of Life requires the victim online with a matching
  unclaimed pending death, no conflicting transition, and an
  available reserved worker. Follow §9.5.10 and §9.5.10a exactly,
  including recovery and the lower-only cost rule. Signal success
  and train after owner acceptance. Keep the body. Portal changes
  the delayed penalty and never forces a release or world exit.
- Preserve two server-only booleans per player corpse, both false
  for older rows. Freeze positive karma at death. For Animate and
  Defile, compare body ID and victim, good status if required,
  expiry at release and unused state. Mark consumed atomically
  with the caster snapshot under its next revision. Exclude these
  bodies from projection and further Portal use. Preserve existing
  pending death and all separate ground placements. No spawn or
  reward before confirmation. Abort frees the claim. An uncertain
  outcome fences the caster and withdraws the handle until reload.
- Animate forbids NoPK. Require legal summons under §9.7.29. Roll
  uniformly from p/3 through p. Select the first matching row,
  clamping level p to its interval. Preserve template difficulty,
  karma and melee. Control for (p/2+random(25,50))×12 seconds.
  Then reset behavior to the template, without treasure, credit or
  respawn. End temporary creatures on owner loss as in §9.7.29.

  | Draw | Template | Level |
  | --- | --- | --- |
  | <20 | Mummy 1039 | 1..25 |
  | <40 | Zombie 1070 | 1..50 |
  | <60 | Battered Skeleton 1005 | 1..55 |
  | <75 | Skeleton 1053 | 25..75 |
  | <90 | Tusked Skeleton 1063 | 50..85 |
  | otherwise | Daemon Skeleton 1010 | 75..99 |

- Defile requires positive victim karma at death and current mana
  below 3×MaxMana. Grant 10+p/3 uncapped mana. Suppress karma
  change and practice for repeat victims among the last five
  distinct successfully defiled characters on this shard. Use
  character IDs in place of mutable names. Reserve concurrent
  first credit once. Apply act −min(abs(karma),p+1), swing 4.
- Keep the §9 creation and eligibility unit, whole karma −100..100.
  Preserve the signed remainder in advancement JSON as hundredths.
  Use the supplied player CalculateKarmaChangeFromAct. For zero
  act or same-sign karma already beyond the act return zero.
  Otherwise with d = current whole karma − act, change in hundredths
  is −(d³/2500+5d)/(11−swing), truncating toward zero. Clamp total
  to ±10000 before splitting. On confirmed eligible killing blows,
  use act −victimKarma, swing 10 for players or 6 for monsters
  (monster delta capped at ±150). The neutral swing override
  returns zero under the same-sign rule. Exclude NewbieArea,
  Arena and existing excluded or safe-death kill credit. Preserve
  whole and fractional changes together through the critical
  progression path. This makes spells requiring |karma| > 20
  reachable in normal play.

#### 9.7.31 Spell item transactions (M9-T14e1)

Cast payment and release have separate outcomes (§9.7.2). A paid
interruption cannot mint or alter an item. Release revalidates the
caster, target, private ownership, capacity and any affected player
before freezing both players if applicable. Use the existing critical
transfer path (§9.8). No client opcode accepts a spell movement or
a proposed item image. The caster is the first player in the plan.
Follow canonical lock order independently of that order. Revalidate
item prototype, expected revision, direct location, original quantity
and childlessness under lock. Never retire or replace a container
tree through magic. Enforce the wire inventory and per-stack limits
on the final result. Use one ledger row per affected item.

| Ledger kind | Operation | Requirements |
| --- | --- | --- |
| 20 | Conjure | A fresh, positive pack stack, specified hits and JSON object attributes, generated identity at revision zero. |
| 21 | Modify | Keep ID, prototype, owner, quantity and slot. Replace hits and JSON attributes through root CAS. |
| 22 | Expend | Remove a positive quantity up to the exact original count. Use negative ledger quantity. Retire a depleted location, retaining the zero-quantity instance. |
| 23 | Swap | Exactly two reciprocal whole item movements between two players into their packs. Preserve instances and attributes and name the counterparty. |

Do not mix ordinary movements with these operations. A spell may
combine ingredient expenditure and one product, update multiple
items, or swap two items. No mixed swap. Reuse server-authored
stats, progression and metadata in the character snapshots. Apply
any staged vitals change to both the durable and live image.
Never publish an invalid or mismatched generated-ID receipt. Track
new instance revisions and untrack retired roots before the owner
can accept another operation. Reconcile or fence ambiguous writes.
Only a confirmed cast gets completion and practice, exactly once.
Autonomous expiry or periodic debits never grant practice.

#### 9.7.32 Conjured supplies (M9-T14e2)

Use the supplied CreateFood, CreateWeapon, CreateSpiritualHammer,
SpiritualHammer and ItemAttMade rules. All three are non-hostile self
casts. Resolve only with a working transfer sink and the required
trusted prototypes. Validate final capacity after payment. A full pack
cannot receive an item. Release chooses one result and issues a new
direct pack stack (§9.7.31) with no practice until acknowledged.

- Create Food 63 rolls between p/2 and p inclusive. Using exclusive
  upper thresholds 30, 40, 60, 70, 80 and 95, choose Apple 3,
  Bread 3001, Grapes 3009, Turkey Leg 3005, Meat Pie 3002 and
  Cheese 3008. At 95 or higher choose Inky Cap 3003 on one in
  three and Cheese otherwise. Quantity one except five Grapes in
  the island region. Use the same IslandAt region predicate in
  both M10 worlds. No food timer or bonus rolls on receipt.
- Create Weapon 56 rolls from p/3 through p. With exclusive
  thresholds 20, 30, 45, 60, 75, 95 choose Mace 1, Short Sword
  2004, Hammer 2002, Axe 2001, Longsword 2003, Scimitar 2005
  or Mystic Sword 2006. Grant floor(initial hits × (p+100)/200)
  and expire in 2p minutes.
- Spiritual Hammer 100 creates 2010 at full hits with floor(3p/2)
  added to the hit modifier. Retain the prototype holy signature,
  forbid enchantment, Swap, Brittle and Shatter. Expire after
  10+floor(p/2) minutes. Only instances created by these spells
  carry the creation deadline.
- Store absolute server expiry seconds under `made_until` in the
  instance attributes. Never use a client clock or restart a timer
  on transfer, login or handoff. At or after expiry exclude the
  weapon from loadout immediately. Retire the entire instance
  through ledger 22, retrying admission while busy. Do not revive
  an expired weapon after a disconnect. Batch simultaneous expiry.
- For bounded expiry in the persistent world, keep timed weapons
  directly held, retaining them through real and feigned death.
  Allow equipment toggles and whole direct handoffs through gifts
  and trades while live, preserving deadlines. Exclude drops,
  nested storage and vaulting of these temporary instances. A
  trade cannot postpone expiry. A transfer committed across a
  deadline subjects the recipient to the same guard.

#### 9.7.33 Distill and Crystalize Mana (M9-T14e3)

Use the supplied Distill, CrystalizeMana and ManaCrystal rules.
Only verified catalog links may select a product. Use the same
spell-bearing potion identity for Distill and §9.3a.16 item use.
Reserve 3060 for the mana crystal, with no sale or loot source.
Use opcode 105 kind 1 for both kinds of product. Distilled and
pre-existing potions use the same dispatcher in M9-T14e7.

* Distill 159 is a non-song self cast. After normal confirmed payment
  prompt privately for one spell key, accepting spaces for underscores
  and ignoring case. Capture one local speech answer for exactly 30
  seconds regardless of power, then end the trance. Reject timeout,
  interruption, unknown or unlearned spell and missing potion recipe.
  Following SomethingSaidDuringTrance, the d100 must strictly **exceed**
  the known target spell ability. Do not reverse this test.
* Multiply the recipe spell's reagent amounts by
  8 − clamp(floor(p/20),1,4). Select direct pack stacks in ID order
  without a substitute. Require all amounts. The labelled product
  records maker, Distill skill and potency. Start at
  clamp(floor(target ability × (skill+1)/100),20,99), subtract
  max(0,15 × target level − (base max HP − 20)), add a uniform
  integer from −20 to floor(p/10) and clamp to 5..99. No spoilage.
  Expend ingredients and issue one potion atomically under §9.7.31.
  Only confirmed creation gives practice. A failed answer cannot
  refund initial payment or consume ingredients.
* Crystalize Mana 181 is a Jala song. On each paid one-second pulse
  charge the caster's single direct crystal, creating it if absent.
  Add 1 plus 1 if d99 ≤ p. Cap at min(250,floor(1.3 × max mana)).
  Persist the pulse's two mana cost with the product or modification.
  Stop on insufficient mana, no room or failed admission. No pulse
  may mint a crystal or credit mana without a confirmed transfer.
  Reject duplicate crystals and malformed or foreign charges.
* Store the maker character and stored mana in instance attributes.
  Crystals remain in the maker's direct pack through real and feigned
  death. No drop, container, vault, gift, trade, Swap, Brittle or
  Shatter. Apply to self only. In one critical debit restore stored
  mana up to the absolute 250 ceiling and consume the crystal, even
  if full. Stop a trance only when that debit commits.

#### 9.7.34 Magic on held equipment (M9-T14e4)

Use the supplied equipment spells, Item, Weapon, WeaponAttribute,
WeapAttCursed, WeapAttEnchanted, WeapAttSpellType, ItemAttShroud
and ItemAttMisdirection behavior. Resolve v1 targeting as follows.

* A nonzero 104 target can denote a private inventory handle from
  this presence. Dispatch separately from world entities. Keep the
  resolved item identity out of entity IDs and all client messages.
  Require a non-hostile equipment spell, one directly held equipment
  instance in pack or matching worn slot, no ammunition, valid
  prototype, live creation timer if any and magic allowed here.
  Never infer equipment from a zero target or another player.
  Check both before payment and at release. A vanished item interrupts
  without retargeting. The caster anchors 210 effects.
* Apply §9.7.31 modification with unchanged identity and location.
  Edit only owned attribute keys. Preserve unrelated JSON values,
  including exact integers. Use absolute UTC seconds for attribute
  deadlines. Round positive fractional seconds up. Expired attributes
  have no gameplay or inspection effect, even immediately on reload.
  Prune expired records on the next attribute write. Never reset
  timers on movement or ownership change. Disallow enchantments on
  Hunter Sword, Spiritual Hammer, Unique Weapon and Black Dagger.
* Mend 13 requires 0 < hits < current maximum. Allow weapons and
  durable body, hand, head and shield gear except Hunter Sword,
  Black Dagger, Royal Shirt, Soldier Shield, Torch and faction
  shields. Set both hits and instance maximum to floor(current
  maximum × clamp(75+floor(p/5),75,95)/100). Preserve that maximum
  through subsequent wear, repair and ranged hit calculations.
* For Glow 153, Shroud 82, Enchant Weapon 61, Holy Weapon 60
  and Unholy Weapon 59, use (d4 + floor(p/3)) hours. Glow requires
  a working weapon. Sample once at admission from floor(L/2)..L,
  L = 20 + floor(p/3). Replace only a strictly weaker glow. Use
  the stronger of current personal light and equipped weapon glow.
* Enchant Weapon replaces the mundane weapon bit with magic. Holy
  and Unholy add their respective spell bit to the weapon signature.
  Exclude all three if the weapon has intrinsic magic, any spell
  element or a live dedication. Preserve physical tags and any ranged
  ammunition tags. Expiry returns to the base signature.
* Curse Weapon 85 adds a single curse for clamp(floor((p+1)/4),
  1,25) hours plus 1..3600 seconds. Roll strength from floor(p/20)
  to floor(p/10). Subtract twice the respective hit and damage
  modifiers indexed by strength 0..9. Hit modifiers are
  [50,0,100,50,0,100,50,150,100,0], damage [0,1,0,1,2,1,2,0,2,3].
  A worn cursed weapon cannot be unequipped, displaced or surrendered
  while alive, including through trade, vault or disarm. Actual death
  still uses its own policy. Shroud uses the same strength roll.
  It blocks new enchantments, weakening, swapping and shattering,
  while allowing repair and identification.
* Artifice 84 adds a single false description for 1+floor(p/25)
  hours plus 1..1800 seconds, without changing actual combat stats.
  Use the base misdirection strength zero, support stored stronger
  values. Select one plausible bonus description at creation.
  Identify 80 gives a private full description without changing the
  item. Reveal 81 persists discovery of previously hidden bonuses
  and curses, stripping misdirection only if twice its strength
  is strictly below p. Practice Reveal only on new discovery.
* Reserve channel 0 of 117 for `/inspect <item handle>` alongside
  banking commands. Return a bounded, private 209 description with
  typed, visible details only. Include misdirection on ordinary
  inspection, show its presence and real attributes on full inspection.
  Never expose internal IDs, absolute timestamps or raw JSON. Keep
  inspection commands out of public chat and leave 211 unchanged.

#### 9.7.35 Magic on another inventory (M9-T14e5)

Use the supplied RemoveCurse, Brittle, Shatter, Swap, GetRandomItem,
IsCursedByItems and RemoveCurseAllItems rules. All targets are live
players. Use 104 with a visible player handle. Use the same target
and payment checks at admission as other player magic and revalidate
eligibility at release. The three hostile effects require a distinct
legal victim and forbid arena use at either endpoint. Equipment and
inventory contents are server facts. Do not send a list of the
other player's possessions. Hold both affected players through the
one committed transfer (§9.7.31), with the caster first. Publish
changes and grant practice only on success.

* Remove Curse 31 is helpful and permits self. Require at least one
  worn cursed item. Force all such items into the current owner's
  pack under ledger 8, bypassing only the unuse lock. The supplied
  method calls UnuseItem. The curse remains on the weapon, so
  equipping it again before expiry will bind it again.
* Brittle 58 requires an eligible wielded weapon. Subtract
  10 + a roll from 1 to max(1,floor(p/2)), leaving at least one
  hit without raising a broken weapon. Use ledger 21. Preserve all
  attributes including the maximum.
* For Shatter and Swap sample direct roots in stable item ID order,
  uniformly with replacement. Include protected items in the draws.
  Compare values using the lowest per-unit merchant price, rounded
  down with a floor of one. Use one per coin and max(10,bulk) per
  unlisted unit. For gear with durability apply the ratio of
  instance maximum × remaining hits to the prototype maximum squared
  in whole percent, bounded to 0..100. Use a minimum of 10 coins up
  to the original value. Multiply by quantity for stacks. These are
  selection weights only. No purchase, sell or credit operation occurs.
* Shatter 57 draws 1 + a roll from 0 to floor(p/33). Ignore protected
  samples. Keep the highest value, first on ties. For a stack, let
  m = clamp(p−29,20,70). Draw a percentage from floor(m/2) to m+30
  and expend floor(qty × percentage / 100), at least one. Retire a
  singleton. Use ledger 22. Respect the worn curse lock.
* Swap 55 samples the caster once. Keep the most valuable of
  1+floor(p/25) victim samples, first on ties. Check protection
  **after** selection. Exchange both whole roots into the opposite
  packs under ledger 23, keeping identity, attributes and deadlines.
  Check final inventory limits for both. Never split or reroll.
* Shroud, Hunter Sword, Spiritual Hammer, Unique Weapon and Black
  Dagger prevent all three hostile item effects. No Shatter or Swap
  of containers, mana crystals, Soldier Shield, reagent rings,
  expired creations or held quest objects flagged for retention.
  Helmets resist Shatter. Forget potions resist Swap. A worn curse
  forbids surrender. No eligible selection or failed persistence
  leaves the paid cast spent and items unchanged.

#### 9.7.36 Equipment rituals (M9-T14e6)

Use §9.7's three-caster prism rules and §9.7.34's private equipment
selection. Both spells require the leader's own direct, eligible
equipment. Apply the existing Shroud, unique and special gear wards.
The leader casts 104 on that handle at a free prism. After the
leader starts channeling, each helper casts the same spell with
self/zero target at the nearest matching circle. Pin the prism and
the circle's claim during trance. Never expose a second player's
item handle. Losing the leader ends the circle. Other contributors
can rotate. Recheck gear, ownership, active participants and prism
contact at completion. One ledger 21 edit affects only the owner.
Publish success and attempt practice for the three present casters
only after confirmation. No refund on later interruption or abort.

* Bond 145 adds permanent death retention to one item. Reject repeat
  application and temporary creations. Follow Bond and
  ItemAttTranscendant in the supplied source. The item stays with
  its current holder through death and Feign Death. Permit normal
  transfer, storage and ordinary wear. Prevent putting the item
  inside a bag since death distributes whole roots. This attribute
  confers no protection against item attacks.
* Blood Inheritance 146 requires an unmodified melee weapon. Reject
  existing instance attributes. Roll 1..10 once at resolution as in
  BloodInheritance. Store the result permanently. 1 grants vampirism,
  2 blinding and 3 paralysis. Each requires proficiency ≥50 to equip.
  On landed blows use one d100. At ≤10 heal the vampiric wielder by
  clamp(raw damage,0,8) up to normal max. At <15 try Blind with power
  50 for blinding weapons. At ≤15 try Hold with power 99 for paralyzing
  weapons. Respect their wards and never refresh the target's active
  condition. No separate cost, practice or offensive action.
* Rolls 4..10 apply a permanent version of the existing worn curse.
  For strength use WeaponAttribute.InitialWeaponPower. Take the
  greatest of three d100 for Mace and Short Sword, two for Axe and
  Hammer, one otherwise. Use the zero-based index of the first
  strictly greater bound in 19,36,51,64,75,84,91,96,99,100 and fall
  back to 0 at 100. Remove Curse can free the hand as usual.
  Inspect exposes known labels only. Discovery rules still apply
  to cursed items.

#### 9.7.37 Spell-bearing items (M9-T14e7)

Use the provided SpellItem, Potion, Scroll, Wand and SpecialWand
scripts and §9.3a.16. An item cast uses the verified prototype link
or one of the four explicit special effects. No client spell, power
or charge selection. Only a direct pack instance is eligible.

* Use 105 kind 1 for the holder, including room effects centered on
  the holder. For targeted wands use 117 channel 0 with
  `/apply <wand-handle> <target-handle>`. Intercept privately like
  /inspect. Use two positive decimal session handles. Identify accepts
  only direct gear in the same inventory. Other targets use visible
  entities. No implicit last combat target. Check again at resolution.
* Admit an active holder with no ongoing trance and respect the normal
  two-second spell cooldown (three seconds for jolting), prohibitions,
  minimum base HP, range, combat safety, consent rules where applicable
  and target availability. Require clear sight for wands. No need to
  know the spell, no trance delay, success roll or learned-cast payment.
  Honor the source's potion karma exemption. Scrolls and spell wands
  check school karma. Ordinary spell drains still apply to channels.
  Suppress school feedback and practice for item releases. Roll generic
  attack damage raw and apply normal mitigation. Earthquake self-hits
  use §9.3b.11. Never issue follow-up effects before confirmed debit.
* Potions 4001–4028 apply to the drinker. Use 20..60 power or fixed
  Distill potency 5..99. Apply the normal stomach check with filling
  10 and no nutrition. Scrolls 4101–4110 use 30..60. Debit one from
  the stack in the same player change as any stomach update. Reserve
  the spell and item on admission. Preflight refusal costs no item.
  Later target loss or interruption cannot refund a committed payment.
* The eleven linked wands use 30..60 power, including Slitherbolt
  117. Use a single root with positive hits. Persist the decrement
  with ledger 21 and retire a linked wand's last charge with 22.
  The four special implements retain the spent item at zero hits.
  Commit any unlawful status and Vampire Wand karma with the charge.
* Fire Wand 4205 and Vampire Wand 4214 use a single hostile target
  within 16 m. A d100 strictly below clamp(mysticism+aim,10,90)
  lands. Fire deals 4..10 fire damage. Vampire applies karma act −80
  with swing 6 on activation, deals 2..6 unholy shock on hit and
  restores roll−1 normal HP. Both include the all-spells tag. Heal
  Wand 4207 restores 2..10 normal HP to one player in 16 m. Disallow
  cross-arena healing. Staff of Jolting 4215 disrupts concentration
  within 20 m. Check legal player combat and sight per opponent.
  Skip a target on 1 of 1..8. No damage. Use the existing combat
  event with spell zero for implements without a spell ID.

#### 9.7.38 Active catalog boundary (M9-T14f)

Preserve the 150 registered spell IDs (§8.2.3), the intrinsic attack
117 and the free Blink entitlement. The executable set contains 143
player spells. Keep Shatter Lock 139 and hinder IDs 88, 170–174 as
data for the excluded guild and Jala features (§1). Prior stored rows
remain readable and recoverable. These seven cannot be selected at
creation, taught, counted toward the previous level's availability,
used to qualify for training, practiced or cast. Exclude them from
the roster materialized for shops and reject an offered or taught
inactive spell during seed validation. Version the affected entries.
Level 2 of Jala therefore uses the one-available-ability rule for
the level 3 gate. Offer 142 spell lessons plus 16 skill lessons.
Free Blink still occupies no learn points and has no trainer.

#### 9.7.39 Trainer trials (M9-T14f5)

Lesson checks already require three server-issued unlocks (§9.7).
Use the supplied quest templates 12–14, 42–44 and 45–48 in
`kod/util/questengine.kod` for their sequence and time limits. Adapt
the participants to Saltwind's tutors, using the opposing tutor as
each temple's fixed messenger destination. Use original dialogue.
These three journeys are the v1 scope for lesson prerequisites.

* Send 117 channel 0 with `/trial <trainer> <name>`. Use a visible
  trainer handle in canonical unsigned decimal and the literal
  `shalille`, `qor` or `scimitar`. Reject public use or bad syntax
  as 202/1, stale handles as 202/12 and ineligible contacts as
  202/13. Recheck the live trainer prototype and the same service
  contact as a lesson, including 3 m, sight and lawful restrictions.
  Return only to the caller on 209 channel 0. Requesting the same
  trial at its giver reports the outstanding objective when there
  is no eligible transition. A successful visit represents the
  necessary conversation, including carrying the temple's message.
* A student of Shalille starts at tutor 2001, delivers to 2002 within
  three hours and returns to 2001 within three hours of delivery.
  Qor starts at 2002, delivers to 2001 within two hours and returns
  to 2002 within three hours of delivery. Issue the matching
  `shalille_disciple` or `qor_disciple` on return. The independent
  karma and opposing-school gates still apply to buying a lesson.
* At armsmaster 2007 start by hunting Cave Orc 1007. Return to the
  armsmaster to start a Yeti 1069 hunt, then return to start a
  second Yeti hunt. Return a final time for `scimitar`. Each stage
  permits twelve hours including the return. Count a killing blow
  from its eligible live participant only, subject to normal
  monster progression rules. No summons, assistants or kills before
  acceptance. Match the stage and deadline at defeat and on applying
  confirmed credit. Only one credited kill can await each return.
  Persist this mark with any HP and karma gain in the same character
  change. Tell the hunter to return only after that change commits.
* Use a character-owned `advancement.lesson_trials` object keyed by
  trial name. Each entry holds `step` (1-based), `deadline_ms`
  (absolute Unix milliseconds) and optional boolean `credited` for
  hunts. Require server time strictly before the deadline. Restart
  an expired journey at its giver. No repeated grant, timer reset by
  querying, coin cost or practice charge. Clear the entry and append
  the key once to `advancement.unlocks` on the final visit. Keep all
  other advancement fields, including unrelated unlocks. Save each
  transition through the normal character CAS before revealing it.
  Existing skill, karma and learning checks always run on purchase.

### 9.8 Inventory and economy (M5–M8)

* Every externally referenced object has a typed handle. Sim checks
  possession, target kind, consent, quantity, distance and any lock or
  protection. Revalidate durable preconditions inside one PostgreSQL
  transaction. No self-trade or container cycles. Never silently narrow
  quantities or prices. Reject nonpositive quantities, arithmetic overflow,
  insufficient funds, stale listings or unsupported operations.
* Serialize affected roots in canonical order (§8.3.17). Freeze mutations
  while work is pending. Execute on a bounded off-owner path. A single
  commit covers CAS, affected locations and children, and the ledger.
  Retire exhausted stacks from inventory. Only publish confirmed results.
  On ambiguous completion fence affected state and reload from PG before
  another mutation. Never replay a possibly committed purchase or transfer.
* 110 opens a bilateral offer, 111 replaces the caller's entire side.
  Empty sides are permitted, duplicate handles are rejected. Each change
  clears both confirmations. Both peers must accept the same revision.
  113, teardown, death, invalidated ownership or range loss cancels.
  Publish 212 to both sides, 213 only for terminal results. Offer handles
  shown to the other party never grant ownership. A race can commit once.
* 114 names a visible vendor and a listing scoped to that vendor. Look
  up item, unit price and lot size on the server. Multiply with checked
  arithmetic. Coins, region-specific vault access and per-system bank
  balances reconcile against ledger entries, including fees. Never route
  a private banking operation via public chat.

#### 9.8.1 Item actions and ownership (M7)

Keep §6.3 framing. All action handles are nonzero and scoped to the
sender's current session. A sender can name its own inventory at any
depth, but actions on individual items require direct ownership unless
explicitly handling a child. Resolve a world handle only through current
visibility. Reject malformed or wrong-kind pairs before applying state.
After admission, the owner validates living, available participants,
ownership, exact item locations, quantity and current permissions. For
world pickup and player transfer, require clear sight and at most
2 metres inclusive between server positions. No implicit stack merging.

* 106 on world items uses the same visible ground handle for entity and
  item. The optional alternate source is an inventory container, with
  the two private handles naming the immediate parent and its child.
  Move the entire selected item to the actor's pack. An unexpired PK
  pointer permits the victim or a PK-enabled character (§9.7.1).
  At expiry allow ordinary pickup. Verify the protection in PG and
  delete it in the successful pickup transaction. Corpses are separate
  descriptive objects and never serve as handles for these drops.
* 107 moves the selected direct stack to the ground at the acting
  character's position. Use the existing millimetre conversion.
* 108 moves a direct stack inside an owned item of catalog kind
  container, with location kind 4 and slot pack. Reject self, ancestry
  cycles, stale parents and depth above 16. A bag travels with its
  descendants. Do not separately reparent or roll its contents.
  A nonempty container cannot be consumed or split.
* 109 gives a positive quantity no greater than the stack to a distinct
  consenting player. Gifts default off at each admission. Interpret
  exact speech commands `/gifts on` and `/gifts off` privately, with
  a 209 confirmation only to the sender. A partial gift decrements
  the original and inserts a fresh item and pack location. Preserve
  hits and enchantment metadata. A whole gift keeps the durable ID.
  Use bilateral trade when the recipient wants to review an offer.
* 105 item use on equipment toggles its authored slot and pack.
  Swapping an occupied slot moves the previous item to pack in the
  same transaction. Enforce the loadout quantity and slot checks.
  Food, potion, skill and cast intents keep their own rules.

The M5 death shadow, debit and held-item policies continue to enumerate
direct items only. Maintain a separate tree of contained items in player
and ground views. Load the complete reachable tree and all revisions
in the same read snapshot as its direct roots at login and startup.
Never admit an incomplete, duplicate, cyclic or unrepresentable tree.
Reparenting the outer container or dropping it on death transfers
visibility and Saver registration for the subtree, with no second
location for a child. Inventory presentation is private. Send 211 with
location 1 and a parent handle for contents. Retire invalidated handles
using 206. Send only confirmed changes. Newly acquired world and private
handles are independent. Bound each private projection at 1024 items.

The existing single writer coordinates local and cross-cell actions.
Reserve each participant and any ground claim together, retaining
private, immutable proposals. Allocate one §5.5 OpID, preserve current
routes and use the same ID for each participant at commit. A held player
cannot move, hand off, spend, die, leave or start another mutation.
Use the Saver critical set in canonical order, including all participating
character snapshots and changed existing item locations. Lock and verify
every old placement and revision in PG, check the containment graph
under its transaction lock and commit once. Insertions get database IDs.
Create one ledger entry per moved stack with positive moved quantity,
actor, item ID and optional recipient. Kinds 3–8 respectively denote
pickup, drop, put, unpack, gift and equipment change. A split records
the new destination ID. Complete only a matching operation. On known
rollback release all holds with unchanged views. On stale or uncertain
writes quarantine the affected state, remove stale handles and recover
from PG before new use. Recovery may require disconnect and re-admission
or world restart when ground state is uncertain.

#### 9.8.2 Bilateral exchange (M8)

Use the unchanged §6.3 v1 frames. Trade has one current pair per
participant. 110 creates a pair of distinct, living players within the
same contact rules as a gift, including across a cell boundary. Both
must be available. Neither a gift preference nor the lawful merchant
restriction applies to bilateral exchange. An invitation conveys no
consent to transfer. 111 replaces all the caller's offered items.
Only whole, distinct, directly owned stacks are selectable. A container
includes its descendants. Cap each side at 32 items including contents
to bound the private disclosure and rollback work. Each side may be
empty, but no empty exchange can commit. Recheck the projected inventory
limits on both sides. Reject a wrong source, any active PK tag, duplicate
placement, unauthorized root or overlapping tree before committing.

Use a new owner-issued revision for every offer or counter, including
an identical replacement. Do not send durable IDs. Each participant
gets 211 previews of the other side through temporary read-only handles
from the same session-local allocator. Reserve inventory location 2
for an offer preview. Container is zero for roots, a preview handle
for nested items. Include quantity, prototype, hits and slot. The
preview never resolves as a world, inventory, shop or vault handle.
Retire previews with 206 on replacement and termination. Each 212
contains the peer as `with`, and the offered roots (own private
handles first, peer previews second). In `state`, bit 0 means the
recipient has accepted, bit 1 the peer has accepted. All other bits
are zero. A change to either side clears both bits.

112 is empty. Bind it to the last complete offer delivered to that
session. Associate the first 212 of each revision with its actual
outbound sequence in the physical writer (§7.1). Require cumulative
125 coverage of that sequence before admitting 111 or 112. Compare
using §6 serial arithmetic. Until delivery, reject without effect.
A later acceptance update of the same revision needs no new barrier.
The sim independently checks that the session's acknowledged revision
still identifies this exact pair and terms. Repeating an acceptance
never counts for the other party. Check live positions and ownership
again on the final acceptance. Reserve both parties together through
§9.8.1. From this point cancellation is too late.

Cancel uncommitted offers on 113, teardown, death, loss of contact,
change to an offered tree or 120 seconds of inactivity. Revalidate
before processing a command and at least once per simulation tick.
Do not resurrect a canceled offer when an item returns. Commit both
inventories, CAS and one ledger kind 9 row per transferred root
(actor, other party, item and whole quantity) in one PG transaction.
Install committed inventories before 213 with ok=1. Send ok=0 on
cancellation or proven rollback. An uncertain outcome fences both
participants. Disconnect and reload, without asserting a rollback.
Only the two controllers receive offer updates and terminal messages.

#### 9.8.3 NPC services, bank and vault (M8)

The sim owner validates a visible, stationary service NPC, the server's
current role, a living customer without a pending action or trance,
clear sight and distance ≤3 m. A lawful NPC refuses murderers, including
for lessons and balance reads. Resolve the NPC's live prototype and
immutable seed version on the server. Recheck both the NPC service and
any listing version before committing. No prices, bank systems, regions,
balances or database IDs come from the client. A stale service view
cannot authorize a transaction after reseeding.

Reserve channel 0 of 117/209 for private service requests and responses.
This is never part of chat fanout. Apply the same intent budget and text
limits. Reject unknown or malformed commands. Also intercept attempted
bank/vault commands on speech, yell, emote or group channels before
any public delivery. Keep 117's UTF-8 envelope and separate tokens by
one ASCII space. Use positive unsigned decimal numbers without signs
or leading zeros. Each `npc` and `item` is a session-local u32 handle.
Use the player's own handle as the source for private 209 replies.

```text
/bank npc balance
/bank npc deposit amount
/bank npc withdraw amount
/vault npc list
/vault npc store item
/vault npc retrieve item
```

* Banker definitions may name a `bank` system, a `vault` region or
  both. Require at least one. Valid keys are `mainland` and `island`.
  Banks are shared among branches of the same system. Vault regions
  are independent. Refuse an unsupported service.
* A bank command handles 1–65535 coins per change. Use nonnegative
  signed BIGINT balances. Open a missing account at zero on first
  authorized access without changing an existing account. Bank
  deposits debit carried coins. Withdrawals insert a new pack stack.
  The balance returned in 209 is the confirmed balance. No interest,
  transfer, overdraft or implicit currency conversion.
* Store and retrieve entire stacks with their trees. Vault placement
  uses location 3, current character, region and slot `vault`. Limit
  each private region view to 128 items including nested items.
  Deposit charges are one coin per unit of bulk on the mainland and
  two on the island. Sum each item's authored `bulk` (default 1,
  max 65535) times quantity, counting descendants once. Retrieval is
  free on the mainland and costs one coin on the island. Exclude the
  deposited stack from payment. Refuse protected items. Retire direct
  and nested inventory handles and registrations when storing. Restore
  all of them on retrieval with newly allocated pack handles.
* Listing the vault or completing a vault action replaces the previous
  vault view. Send 206 for obsolete handles then parent-first 211 with
  location 3 and a zero container for roots, a vault parent handle for
  children. Only root handles from this view may be retrieved, at a
  matching branch, after checking ownership, region, placement and
  revision. Vault handles never resolve for ordinary item actions.
  Reply on 209 even for an empty list. Clear the view on world exit.
* A 114 merchant purchase is a positive u16 number of lots. 220 states
  the lot price and quantity for a stable listing in that NPC's
  catalog. Check the product fits one u16 item stack. Multiply price
  in signed 64-bit arithmetic. Use fresh, unenchanted pack stacks with
  catalog hits. Never sell currency. MVP item listings are repeatable
  templates. Trainer listings keep their separate §9.7.6 rules.
* Resolve the coin prototype from creation metadata. Spend from direct
  pack stacks in ascending durable ID order. A charge may span stacks.
  Exclude bags, occupied stacks, vault, ground and equipped items. Fail
  without partial payment if the final stack or amount is unavailable.
  Critical writes include character, spent and moved items and bank
  balance where applicable. Use a single PG transaction, verify final
  inventory limits and return inserted identities before releasing
  holds. No speculative balance, item or fee updates.
* Extend the ledger in migration 0008 with nullable `service_id`
  (stable mob prototype), `service_scope` (system or region) and
  `listing`. Keep historical entries intact. Kind 10 deposit and
  11 withdrawal carry signed bank deltas (+deposit, −withdrawal).
  Kind 12 storage and 13 retrieval record the root, positive quantity
  and region. Kind 14 records a nonzero negative vault fee. Kind 15
  records a purchase with negative amount, issued item, positive
  quantity and listing. Record each coin stack debit as kind 16 with
  negative quantity and no amount, including exhausted stacks. A bank
  withdrawal names the newly issued stack. Reconcile money from bank
  and inventory changes, never counting a fee or purchase twice.

### 9.9 Executable composition and content (M9–M12)

* Versioned seed files supply catalog rows and creation metadata. Validate
  the complete set, unique IDs, references, creation policy and CHECKs
  before a single registry transaction. Equal-version drift and downgrade
  fail. Verify the running manifest against PG before admission.
* `serve` composes configuration, schema checks, registry, world, cached
  validator, account and character services, Saver, sim, persistence
  workers, presence, fanout, liveness and handlers. No production fake
  baseline, no generic-player fallback. Register character and item
  revisions from the same recovery snapshot as their values. Snapshot
  periodically and quiesce plus flush on logout, takeover and shutdown.
  Keep the owner available until admitted completion work drains.
* A playable baseline is centered on the recovered position. Order cells
  and fragments deterministically, cap reliable streaming per session,
  then physically write 219 before any live updates. Portal remaps retain
  session identity and invalidate stale visibility. Reconnect starts a
  new baseline. No partially streamed player may issue gameplay.
* Release evidence is separate from build success. Run deterministic
  tests with injected time and RNG, PG18 integration and race checks.
  Record hardware, version, world, client count, duration and raw percentile
  results. Require p99 tick work below one 50 ms period at 20 Hz, bounded
  queues, zero lost/duplicated transfers and zero unaccounted coins.
  A short smoke run cannot certify a 24-hour soak or a restore drill.

#### 9.9.1 Live checkpoint and retirement order (R1)

One registration lifetime runs from the repeatable-read recovery
snapshot through physical retirement. Register the character, direct
items and nested items at their matching revisions. Register bank and
vault roots on demand. Retain ground registrations across player exits.
Use the same Saver for all periodic, operator, exit and critical work.

* Live movement and ordinary vitals belong to the character root.
  At each configured snapshot interval, capture live characters in
  stable order. Enqueue complete, detached snapshots in owner order
  before any newer critical generation can start. Do no store I/O
  on the owner. Include position in millimetres, durable vitals,
  flags, karma, progression and both ability sets. Never save a
  provisional entry or overlay transient health effects on base HP.
  Item, location, bank, trial and economic mutations already write
  through their own critical transactions. Never replay these as
  periodic gameplay operations.
* Bound retained work by live roots. Coalesce queued jobs. Elide an
  unchanged image only when it matches a clean acknowledged revision.
  Flush outside the owner through §8.3. An operator checkpoint waits
  for actual results for the selected players. A hold may finish
  within the request budget. Report unresolved work as unavailable.
  Continue other players after a failure. A periodic worker survives
  a failed pass. Never start overlapping periodic passes.
* Serialize retirement with the existing account lifecycle guard.
  Match both character and entity. Wait within budget for admitted
  changes, transfers, death work and outstanding credits. Quiesce the
  resident on the owner, retaining its character reservation. Capture
  the final image and await the per-key write gate before removal.
  Already committed death state awaiting respawn remains authoritative.
  No movement, attacks, AI targeting, timer updates or re-entry can
  mutate the detached player. Resolve the matching retirement once.
  Restore the same resident on transient failure before returning
  retry. Successful retirement removes the entity before visibility,
  presence and revision cleanup. Preserve the existing reaper retry
  policy for physical disconnects.
* Stale or uncertain state requires recovery. Fence the exact
  incarnation, disconnect its controller and exclude stale memory
  from later captures. Retire a fenced player without flushing
  untrusted state. Resolve blocked registrations against materialized
  PG revisions after removal. Every next admission loads a complete
  fresh aggregate. Reconciliation never just replaces an expected
  revision on a retained image. A failed cleanup stays retryable.
* Shutdown stops new work, drains admitted work with the owner still
  available, quiesces active players and flushes within the service
  deadline (§10). The owner and store close last.

#### 9.9.2 Executable world service (R2)

One process hosts one world, one simulation owner and one operation
ID generator. Configure the worker ID explicitly per deployment, using
1 for the single-server default (§5.5.3). Only one active process may
own a given world database. No overlapping rolling replacement.
The production composition must use the following order.

1. Parse configuration and initialize structured logging. Validate
   world constants, the selected descriptor, seed data, creation policy
   and complete catalogs. Verify the applied Goose migration set equals
   the embedded set and the live content matches the release manifest.
   Start on an already migrated and seeded database. Serving never
   migrates, seeds, creates an identity provider or accepts a development
   identity in place of a verified access token.
2. Require the initial verified JWKS and PG probe. Construct isolated
   diagnostics, shared session and presence registries, fanout, a single
   Saver and the authoritative owner. Install landmarks, population
   and unexpired durable ground before ticks. Attach all handlers and
   workers before admitting gameplay. Start the owner and workers,
   await actual readiness, then expose the service. Abort incomplete
   initialization and release acquired resources on any failure.
3. Serve the binary protocol at `/ws` and the three §10 endpoints
   on the configured private HTTP listener. The TLS proxy exposes
   the upgrade route only. Require the same world descriptor in
   welcome, entry, collision, remapping and terrain. Route all gameplay
   through the existing presence, rate, authority and visibility
   checks. Use §9.9.1 for periodic saves, save-now and every exit.
   Run one key refresher and one PG monitor. Monitor worker exits and
   surface fatal failures to the supervisor. Never log DSNs, token
   contents, raw request bodies or secret-bearing configuration.
4. On TERM, INT or fatal service failure, clear readiness and reject
   new admissions first. Cancel startup, monitors and periodic
   scheduling. Bound existing gameplay requests and admitted durable
   work. Quiesce ticks while keeping the owner mailbox available to
   complete accepted work. Flush and retire live players under account
   guards, finish outstanding writes and close upgraded connections.
   Join workers, fanout and the owner before releasing the pool. Share
   one shutdown deadline across phases. An incomplete drain is a
   process failure. A new process reloads only materialized state.
   Never claim successful persistence after an unproven result.

A Portal of Life executor result that proves neither successful
delivery nor a definitive pre-Store abort must notify the runtime.
Match victim entity, character and active portal epoch on the owner.
Keep that attempt locked and fence the victim for §9.9.1 retirement.
Ignore stale notifications. A late success or abort must not resolve
a fenced attempt. Do not retry the transaction or undo the caster's
committed charge. Re-entry recovers the actual pending-death row.
This is the live-service response to §9.5.1k's unresolved case.

Acquire database ownership after the read-only startup checks and
before loading mutable world state. Migration 0010 stores one opaque
identifier in `world_owner`. Replace it only while holding the exclusive
transaction advisory lock for this world. Retain the matching shared
session lock on a dedicated connection before commit. Every physical
game pool connection must take the same shared lock and verify that
identifier before use. Reconnect under the same identifier after PG
recovery. A different owner means permanent loss of authority. Refuse
writes and exit with failure. Never reacquire a new identity within
that process. Closing the connections releases ownership even after
a crash. A stored identifier by itself never blocks a fresh boot.
Use a direct PG connection or session pooling. Allow one extra session
beyond the configured game pool. This protocol requires one writable
primary. Stop the old process before migrations, reseeding or failover.
See [PostgreSQL session and transaction locks](https://www.postgresql.org/docs/18/explicit-locking.html#ADVISORY-LOCKS)
and [pgxpool connection hooks](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool#Config).

At the shutdown cutoff reject new WebSocket upgrades with HTTP 503.
Finish upgrades, frame handling and disconnect cleanup already admitted.
Keep idle transports open for the final flush. Ignore subsequent client
intents. No wait for another client message or close handshake may delay
retirement. Stop the heartbeat and sweep loops. For a raw disconnect
after the cutoff, the shutdown pass takes over §7.4.7 cleanup. Enumerate
all remaining sessions including previously failed exits. Retry retained
bindings under their account guards within the same process deadline.
After successful retirement of each session, stop its outbound queue
before removing the registry entry that supplies its wire sequences.
Fail queued waiters and discard unwritten state. An interrupted writer
must not force-close that transport when it finds the retired queue.
Keep pending exits retryable and keep network closure with the process
supervisor. After the final flush close and join upgraded connections and
their writers. On deadline, interrupt transports and pending handlers,
report failure and never treat an unfinished retirement as a save.

A graceful join runs before executor cancellation. Closing admission
rejects new reservations and direct submissions. Previously issued
reservations can still prepare, activate or cancel. An empty queue
alone proves nothing about active I/O. Wait for these reservations,
queued jobs, worker execution and final owner delivery. On a timeout,
keep admission closed and allow a later join to observe completion.
Executor cancellation retains its existing forced-shutdown behavior
(§9.5). Never count cancellation as a successful durable commit.

During quiescence the owner may retry only already frozen proposals
and deliver their dependent results, including the awards from an
earlier defeat. These are admitted obligations even when the off-owner
queue was full. No new gameplay, reroll or timer advancement is
permitted. Keep downstream workers available until their producers
have finished. Seal the automatic character workers last. A failed
or unresolved drain must be observable.

## 10. Config / deployment / ops

- Config: env + file (`config.yaml` default, env override `VOX_*`); MUST
  include: PG DSN, WS bind, world constants path, tick rates,
  snapshot interval, rate limits, seed data paths, log level.
- Separate Compose projects for development and production (§13.6)
  - dev profile: `postgres:18-alpine` + `voxilian` local build target; named
    volume; healthcheck; `voxilian migrate up` as init step.
  - prod profile: `voxilian` image from GHCR (`ghcr.io/dlukt/voxilian`;
    published by CI) + connection to the **existing prod PG instance**
    (dedicated database + owner user, DSN via env `VOX_PG_DSN`); no PG
    container of its own. `voxilian migrate up` runs as a one-shot init
    container against that database.
- Observability: `/healthz` = process/sim liveness ONLY (never PG-gated);
  `/readyz` = world loaded + PG reachable + migrations compatible;
  `/metrics` (ticks, AOI fanout, intent rates/errors, saver lag, WS
  sessions, queue saturation, stale-snapshot writes);
  structured slog with `tick`, `cell`, `charID` fields.
- PG-outage behavior: outage flips `/readyz` to unready (NEVER `/healthz`
  — no supervisor restart loops). While unready: reject new logins and
  all critical persistence ops (trades, char create/delete, purchases);
  already-connected clients keep limited movement for a 60 s grace
  period, then are held (no state progression) until PG returns or the
  operator drains. Every gameplay service follows this policy — no local
  exceptions.
- Graceful shutdown (replaces best-effort panic cleanup): `SIGTERM` →
  `ready=false` → stop accepting sessions → stop new critical
  transactions → quiesce sim → flush dirty entities with deadline → close
  connections → exit. A real crash/panic is assumed to bypass ALL of this
  — which is exactly why §8.1 (txn + revision) must survive it.
- Admin (cobra `voxilian admin ...` + WS admin role): create account/character,
  grant/revoke, kick/ban, save-now, spawn/teleport (logged), give (logged,
  dev-only flag).
- Seed data (`voxilian seed`, DECISION §13.7): all spell/skill/mob/item
  protos load from versioned structured data files — one per school plus
  bestiary (e.g. `seed/shalille.yaml`, `seed/bestiary.yaml`) — upserted
  into the §8.2 catalog tables by stable `u16` ID, so the full-scope port
  is reviewable in chunks. Seed files are validated against the same
  CHECK constraints as live writes; re-running seed is idempotent.

### 10.1 Service configuration and diagnostics (R2)

Apply defaults, one YAML document, then environment overrides. Keep
the existing offline and maintenance commands independent of sign-in.
The following settings extend the common configuration for `serve`.

| YAML | Environment | Default and meaning |
|---|---|---|
| `oidc.issuer` | `VOX_OIDC_ISSUER` | Required issuer URL (§11.2) |
| `oidc.jwks_url` | `VOX_OIDC_JWKS_URL` | Required public key endpoint (§11.2) |
| `oidc.audience` | `VOX_OIDC_AUDIENCE` | `voxilian-server` |
| `oidc.client_id` | `VOX_OIDC_CLIENT_ID` | `voxilian-game` |
| `trusted_proxies` | `VOX_TRUSTED_PROXIES` | Empty. Comma-separated canonical network prefixes. Never trust a default route. |
| `worker_id` | `VOX_WORKER_ID` | 1, range 1–1023 |
| `death_cost` | `VOX_DEATH_COST` | 100, range 1–100 before zone and frenzy rules (§9.5) |
| `development` | `VOX_DEVELOPMENT` | false |
| `allow_give` | `VOX_ALLOW_GIVE` | false. Requires development and verified operator authority. |
| `startup_timeout_seconds` | `VOX_STARTUP_TIMEOUT_SECONDS` | 60, range 1–300 |
| `shutdown_timeout_seconds` | `VOX_SHUTDOWN_TIMEOUT_SECONDS` | 30, range 1–300 |

Reject unknown settings in the file, malformed overrides and overflow
before serving. No insecure identity fallback. Keep the §13.2 movement
limit at or below ten per second. Publish per-process Prometheus
metrics (§10) with finite label sets. Include tick work duration and
overruns, accepted and refused owner commands, processed frames and
bytes, active sockets, queue outcomes, stale writes and saver delay.
No player, address, cell or session identifiers in labels. Report
stalled simulation in liveness separately from a persistence hold.
During an intentional hold the owner must still respond to control
and completion messages.

### 10.2 Database outage admission and movement (R4)

Use the same readiness decision at all game entry points. One failed
database probe while ready closes admission and starts one 60 second
window. Repeated failures do not extend it. A successful current probe
under the same world owner restores readiness. Startup, loss of
authority and shutdown have no movement grace. During an ordinary
outage the listener stays up and transport liveness still runs.

- Apply the frame, lifecycle and authorization rules first. For 100
  retain the normal decoder, budget and access-token checks. Refuse a
  valid login with 202 retry before provisioning while unready. Recheck
  under the account guard before querying sanctions and before publishing
  the session. A refusal leaves the connection unauthenticated. Preserve
  101 reauth, 125 ACK, the hard deadline and disconnect cleanup.
- Return 202 retry for 121–124 and 126 before accessing storage or
  changing a binding. Recheck after waiting for any account guard and
  before acting on a lookup. Keep the existing provisional-entry rollback.
  For 102–120 retain §7.3.2 decoding and charging order. Refuse 103–120
  with 202 retry after charging and before action dispatch. Refuse 102
  the same way once grace ends. Never buffer requests for recovery.
- Preserve the rate, authorization, argument and audit rules for 127.
  Unauthorized requests still get 221 denied. An otherwise permitted
  operation gets 221 unavailable while unready. Recheck availability
  and current operator authority after a wait for a target account
  guard. Refuse an expired or disconnected operator. Never interpret a
  successful transport write as evidence of database commit.
- Sample policy again on owner execution. Refuse queued gameplay,
  new entry, grants and operator actions whose admission has closed.
  A command already executing may finish, including an admitted
  transaction and its dependent results. Keep cleanup, retirement,
  recovery fencing, shutdown and read-only monitoring available.
  No new periodic saves during the outage. Preserve §9.9.2 for drain.

During grace run only fixed-step movement and its presentation at
the configured rate. Advance the public tick, sample history and
use the usual input and AOI rules. Freeze gameplay time, including
cooldowns, resource timers, AI, trades, attacks, spells, spawns and
automatic actions. A timer measured in gameplay ticks retains its
remaining duration on recovery. Absolute wall deadlines such as JWT
expiry and durable timestamps retain their own clock. Run no catch-up
steps. A full hold advances neither clock (§5.2.3).

Limit grace to ordinary walking by living, mobile players. Use fresh
controls after entering and leaving grace. Apply yaw, serial input
checks, static collision, cell handoff and speed limits. No running,
vigor charge, remapping, portal or rift crossing. Do not advance or
interrupt a pending death, transaction, trade, spell, hold or other
action to permit movement. A rejected request consumes no simulation
input sequence. Clear residual motion at the cutoff and on resumption
without replaying held directions. Publish a stop for moving players
even if ordinary throttling would defer it past the last pulse.

Sample readiness, grace and the outage generation together on the
owner. A database outage that begins and ends between two owner
observations still invalidates the former controls. Observe each mode
change before accepting its first control or advancing its first pulse.
Clear pending as well as held controls, including those of a temporarily
detached player who may return. Retain the last accepted input sequence
and the actual processed anchor. A discarded pending control never
becomes a processed input.

Retain the normal action denial for a dead character. An otherwise
valid grace move that would interrupt an action or move an immobilized
character gets 202 retry without consuming the input. This includes
rest, active trades, trances, channels and interruptible concealment
or focus. Continue to ignore the run bit for translation during grace.
Stop at the first collision sample entering a portal or a live rift.
A player standing inside a transport volume may walk back out.

### 10.3 Production release (M12)

Deploy one approved Linux/amd64 image by GHCR index digest. CI publishes
a tag for every validated main commit. Only the current main revision
can promote the floating tag, with serialized updates. Use the same
digest for migrations, seed and serve. Keep the corresponding commit,
schema manifest and content fingerprint with the release record.

Use the standalone `compose.prod.yaml` with the `prod` profile and a
separate project name. [Compose profiles](https://docs.docker.com/compose/how-tos/profiles/)
always include unprofiled services. The local default database and
migration workflow stay in `compose.yaml`. Production has no local
database, development identity provider or source build. Require
explicit settings for both PG connections, issuer, keys, certificate
directory and image. Keep the existing identity realm and database.
Drain the previous server before migration or seed. Failed setup must
prevent the new server from starting.

- Run `migrate up` and `seed` with a dedicated database owner supplied
  through `VOX_PG_MIGRATE_DSN`. Supply only the distinct restricted
  `VOX_PG_DSN` to the game. Use session-capable connections, private
  transport and verified TLS for remote services. Check privileges
  after migration. Keep operator credentials outside the checkout.
- Give the game read access to deployment metadata and catalogs, the
  writes required for live game state, and append-only audit access.
  Preserve merchant row locks through select-only, owner-created views.
  [PostgreSQL locking reads](https://www.postgresql.org/docs/18/sql-select.html)
  require update privileges on the locked tables. Resolve these checks
  with [view ownership](https://www.postgresql.org/docs/18/sql-createview.html)
  while retaining ordered product, NPC and price checks in one transaction.
- Terminate TLS at NGINX with a supplied certificate chain and key.
  Forward only the [WebSocket upgrade](https://nginx.org/en/docs/http/websocket.html)
  on the exact `/ws` path. Overwrite `X-Real-IP` with the transport peer.
  Keep the game listener on shared loopback and trust only the proxy
  there. Do not publish the private diagnostics or log credentials.
  Allow the application shutdown budget to expire before force removal.

A local restore drill demonstrates the procedure. Require separate
operator evidence of the external backup window, a recovery target,
the actual restore result, reconciliation and the date checked. Never
test recovery by replacing the live database. See the [PostgreSQL
recovery guide](https://www.postgresql.org/docs/18/continuous-archiving.html).

#### 10.3.1 Database permissions

Provision two distinct logins for this database. Run
`voxilian migrate grant-runtime ROLE` as the owner after migrations.
This command assigns permissions to an existing dedicated login. It
does not create accounts, manage passwords, remove unrelated grants
or change role membership. Apply grants atomically, reject a live
world and roll back on privilege mismatch. Repeating the command
after a successful deployment is safe. Run seeding as the owner.

Production sets `pg_runtime_role` (`VOX_PG_RUNTIME_ROLE`) to this
login name. Leave it empty for the local single-role workflow. When
configured, verify the connected and effective roles and their actual
privileges before claiming the world. Check the game relations in
the public schema, schema and database creation rights, elevated
attributes and role memberships. The game login may read the migration
history, catalog and locking views. It may read and append audit
events. Only mutable gameplay relations receive the specific additional
writes needed by the server. No grant options or administrative rights.
Keep the existing [PostgreSQL role model](https://www.postgresql.org/docs/18/ddl-priv.html)
and fail closed on missing or excessive grants. Report only the
operation and safe error class in service diagnostics.

#### 10.3.2 Release safeguards

Use the same advisory key as the world claim for deployment writes.
A migration holds an exclusive session lock on its own connection
through the last transaction. Catalog seed and permission setup
hold the exclusive lock through their writing transactions. Refuse
conflicts immediately. Read-only inspection of an initialized schema
and an already-current upgrade remain available. Drain the previous
server before the first deployment step. Do not start a competing
world between steps.

Once the world claim succeeds, verify the login, schema and catalog
again on the claimed pool before loading mutable state. Deployment
can finish during the interval between the initial checks and the
claim, including during discovery of identity keys. Discard the
claim and exit if the new deployment differs from the release.

The production profile sets `production: true` through
`VOX_PRODUCTION` for every game command. Require authenticated
PostgreSQL TLS with hostname verification on every configured host,
including fallbacks. Reject unsafe connections before sending credentials.
Use [PostgreSQL verified TLS](https://www.postgresql.org/docs/18/libpq-ssl.html)
with `sslmode=verify-full` and the appropriate trusted roots.
For serving require the runtime login name and HTTPS identity
endpoints. Disable development and item grants. The production proxy
accepts only upgrades at the literal path `/ws`, without a query
string. Keep the upstream and diagnostics on loopback. Keep access
logs off and avoid error logs carrying request targets. Keep local
defaults unchanged.

## 11. Security

- Auth (D6): no local credentials — no password hashes, no reset/mails in the
  backend. Keycloak public client, Authorization Code + PKCE (S256), loopback
  redirect; scopes `openid profile email` (+ `offline_access` for refresh
  tokens surviving restarts). No client secret in the game binary; direct
  grants forbidden. Backend validates access JWTs against cached JWKS
  (`iss`/`aud`/expiry/signature; key rotation via cache TTL + backoff);
  rejects expired/misissued tokens with `202 error{session_expired}`.
  Staged delivery: M3-T2 validates against an immutable startup JWKS
  (§6.2.1); M11-T2 adds the cache/rotation/backoff layer.
- Hard re-auth deadline: token expiry does not drop the session, but a
  **90 s grace period** starts at expiry. After grace: new gameplay
  intents are rejected, then the session is disconnected. A connected
  session MUST NOT persist indefinitely without fresh authorization.
- OIDC login MUST require `state` AND `nonce` (not just PKCE), validated
  at the correct stages: `state` at the authorization callback BEFORE
  code exchange; `nonce` AFTER exchange, against the returned ID token
  as part of full client-side ID-token validation (signature via JWKS,
  `iss`/`aud`/expiry/`nonce`). The Godot client performs this validation
  itself — it MUST NOT treat a successful code exchange as proof of
  identity without checking the ID token.
- Refresh tokens (`offline_access`) MUST use platform-secure credential
  storage where available (OS keychain / credential manager) and MUST
  NOT be written plaintext to `user://` or equivalent.
- Pre-auth rate limiting: the `hello`/JWKS-validation path is rate-limited
  per connection/IP (token bucket), independent of per-character gameplay
  limits — unauthenticated JWT verification MUST NOT be a free
  CPU-amplification endpoint. Staged: M3-T2 proves authentication
  correctness; M11-T2 adds this abuse-resistance layer.
- WS admin role is authorized by a Keycloak client role claim
  (`vox-admin`), never by mere authentication.
- WS requires TLS in prod (terminate at proxy or Go — DECISION §13.6).
- Apply authoritative movement and in-memory intent limits (§5).
  Correct, count and log displacement anomalies (§5.3.8). Hand diagnostic
  events to a bounded logger off the owner. Count all occurrences even
  if detailed logging is saturated. A server-computed candidate is
  insufficient evidence of client misconduct because 102 supplies no
  position. Investigate repeated anomalies. Use the audited operator
  ban command for confirmed repeat abuse (§11.3).
- No secrets in repo; `.env` local only; prod PG uses a dedicated database +
  owner user on the existing instance. Runtime app role is least-privilege
  (DML on game tables only); migrations run as owner (or a dedicated migrate
  role) via the one-shot migrate container.

### 11.1 Keycloak contracts (M11-T1)

Version the initial realm as
`backend/voxilian/deploy/keycloak/voxilian-realm.json`. Ship no users,
credentials, private signing keys, SMTP secrets or environment URLs.
This bootstraps a new realm. Reconcile existing realms explicitly
through their operators. Never overwrite an existing identity store
during game server startup.

Use realm `voxilian`, enabled public client `voxilian-game`, and
resource client `voxilian-server` for the access-token audience.
The resource client cannot initiate login. Issue signed RS256 access
tokens with the realm lifetime set to 300 s and no client override.
Enable only the standard authorization
code flow for the public client, with S256 required. Disable password
grants, implicit, service accounts and device grants. Use the Keycloak
native redirect `http://127.0.0.1` with an ephemeral loopback port at
authorization time and the identical redirect for exchange. No
wildcard or remote redirect. Use `openid profile email offline_access`
with offline access optional. Rotate refresh credentials on use.

Only an explicit `voxilian-server` client role assignment of
`vox-admin` grants operator authority. Read it from the verified
access token's `resource_access.voxilian-server.roles`. An ordinary
player still needs the API audience. Neither a realm role nor a
different client's identically named role grants authority.

The headless test client imports a disposable realm with generated
test identities and credentials. It drives the browser form only
inside that fixture, uses a fresh verifier, state and nonce for
each attempt and validates the callback before exchange. Verify
the signed ID token against trusted keys, issuer, game client
audience, time and nonce. Keep all test tokens in memory. The game
server receives access tokens only. These tests complement the
separate Godot browser and credential-storage checks.

In the same-host fixture verify the configured 300 s exactly. Check the
signed token against the time bounds of its own exchange. Keycloak
26.8.3 reads the clock separately for [issuance](https://github.com/keycloak/keycloak/blob/26.8.3/core/src/main/java/org/keycloak/representations/JsonWebToken.java#L142-L145),
[expiration](https://github.com/keycloak/keycloak/blob/26.8.3/services/src/main/java/org/keycloak/protocol/oidc/TokenManager.java#L1037-L1114)
and [remaining seconds](https://github.com/keycloak/keycloak/blob/26.8.3/services/src/main/java/org/keycloak/protocol/oidc/TokenManager.java#L1378-L1382).
For these fresh sessions require the following order in Unix seconds
for both login and offline refresh.

```text
request <= iat <= exp - 300 <= exp - expires_in <= receipt < exp
```

Check positive remaining time and all signed claims as before. This
test uses a shared host clock. The game continues to enforce signed
expiration independently of the client's token response.

See the [Keycloak native redirect rules](https://www.keycloak.org/securing-apps/oidc-layers),
[Keycloak administration guide](https://www.keycloak.org/docs/latest/server_admin/index.html),
[OAuth for native apps](https://www.rfc-editor.org/rfc/rfc8252.html)
and [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html).

### 11.2 Production access verification (M11-T2)

Keep the immutable M3 constructor for tests and one-shot integrations.
The server uses a supervised validator with administrator-supplied
issuer, key-set URL, API audience and game client ID. Use HTTPS
for issuer and JWKS, with literal loopback HTTP for local tests.
Reject credentials, fragments and untrusted redirects. Enforce the
§6.2.1 token and key restrictions and the 8 KiB bound. Require the
signed access claims `typ=Bearer` and `azp` equal to the game client.
Use only public RS256 verification keys with distinct nonempty key
IDs and appropriate signing use. Ignore unrelated encryption keys.
An unusable snapshot cannot replace a known-good one. Read operator
authority only from the verified audience's role array (§11.1).
Treat missing or malformed role assignments as unprivileged.

Fetch at startup and require success before serving. Bound each fetch
to five seconds and 1 MiB. Refresh after 60 seconds with a single
background owner. Replace a snapshot atomically on success and stop
trusting removed keys at that handoff. Retry failures after 1, 2, 4,
8, 16 and then 30 seconds, capped at 30 until success. Accept the
last good set only while its age is below 300 seconds. A missing
or stale trust source yields `202 error{retry}`. An invalid token or
unknown key ID against a usable snapshot yields
`202 error{session_expired}`. Never fetch or schedule a fetch from
token input. Failures do not extend established session deadlines.

Limit 100 and 101 together before token verification. Each connection
starts with four attempts, refilling at four per second. A shared
peer IP bucket starts with 24, refilling at 24 per second. Charge
the connection first. Excess attempts yield `202 error{rate_limited}`
without JWT, account, identity or deadline work. Normalize IPv4-mapped
addresses, omit ports and ignore untrusted forwarding headers. Only a
configured trusted reverse proxy can replace the TCP peer with a single
validated `X-Real-IP` value it overwrites. Bound the peer table to
16,384 entries. Reclaim entries idle for at least one minute. Reject
new sources when full until a slot is reclaimable. No address, token,
email or subject in rate-limit metric labels.

See [JWT Best Current Practices](https://www.rfc-editor.org/rfc/rfc8725.html)
and the [Keycloak administration guide](https://www.keycloak.org/docs/latest/server_admin/index.html).

### 11.3 Operator commands (M11-T3)

A command uses the same game WebSocket as play. The backend checks
the session's verified operator role and requires a still current
access token at dispatch. Gameplay grace never grants operator access.
Successful same-subject reauth replaces both role and expiry, including
role loss. Failed reauth changes neither. No client-supplied actor,
local admin credentials, role override, or privileged chat command.
Budget four operator requests per connection with four per second
refill. Excess uses `202 error{rate_limited}` before execution. Deny
unprivileged callers before parsing arguments or querying game state.
Fail closed during drain and persistence outages.

The Cobra client uses `voxilian admin --url URL VERB ARG...` and
one access token on standard input. Require WSS except for literal
loopback WS. Disallow URL credentials, queries, fragments and redirects.
Authenticate with 100, wait for 200, submit one 127 and correlate the
private 221. No automatic replay. On lost acknowledgement inspect the
result before retrying. Never echo credentials, server-provided error
text, private reason strings or raw command lines into logs.

The CLI and server share a strict, case-sensitive vocabulary. Each
line below is an argument vector, with no interpolation. SUB is the
exact Keycloak subject (1–255 visible ASCII bytes), SLOT is 0 or 1,
and all numbers are decimal. Seconds 0 means permanent, otherwise
1–31536000. Reason is a single nonblank argument without controls.

```text
create-account SUB
create-character SUB SLOT NAME
grant access|chat SUB
revoke access|chat SUB SECONDS REASON
kick SUB
ban SUB SECONDS REASON
save-now
spawn PROTO X Z
teleport SUB SLOT X Z
give SUB SLOT PROTO QTY
```

* Create-account idempotently maps a known external subject locally.
  Never create or modify issuer credentials. Create-character uses
  ordinary name and slot policies, stats 34/34/33/33/33/33 in wire order,
  default appearance and starter gear, only the free spell.
* Grant clears the account ban or mute. Revoke sets one. These control
  game access and chat only. Ban aliases revoke access. Forbid targeting
  oneself with kick or access revocation. Kick closes every socket for
  that subject. A ban commits before kicking and serializes with the
  login ban check and publication. Deny banned logins with `202
  error{kicked}`. Check active mutes for chat. A missing target account
  is an error except for create-account.
* Save-now requests an immediate checkpoint of the live world and
  waits for persistence. Return success only for a completed flush.
* X and Z are signed whole world units at surface Y=0, subject to the
  loaded atlas, collision and destination checks. Teleport a live,
  available character via the ordinary relocation and visibility path.
  Preserve death and Underworld restrictions. Spawn one transient
  hostile from a valid stable prototype at a combat-legal point within
  population limits. Expire it after five minutes. It has no respawn,
  advancement or loot. Only the simulation owner changes the world.
* Give requires explicit development mode and a separate server
  opt-in flag, both off by default. Require an offline character
  under its account guard. Validate item and quantity (positive u16
  within stack limits), carry capacity and revision. Give one new
  unenchanted pack stack at catalog durability. Currency, ammunition,
  reagents, food and potions may stack up to 65535 units. Issue
  weapons, armor, shields, containers and miscellaneous items singly.
  Reject a final inventory above 1024 instances including nested
  items. Advance the recipient's live character revision by CAS.
  Insert the item, placement and ledger kind 30 with issuing account,
  recipient character, quantity and item in that same transaction.
* Record structured operator attempts and outcomes with actor account,
  canonical action, target identity where resolved, and safe numeric
  operands. Record no raw subject, name, reason or token. An unexpected
  failure is unavailable, including an uncertain commit. Never report
  success for mere queue admission.

## 12. Testing

- Unit: formulas (hit/damage/regen/advancement/learn-points) with golden
  vectors from `meridian59.md`; property tests for caps/clips.
- Integration (testcontainers PG 18): creation, trade atomicity,
  death/corpse/respawn, snapshot restore, double-accept race.
- Load: bot harness (N clients random-walk + attack) measuring tick p99,
  AOI fanout bytes, saver lag — gates sharding decision with data.
- Protocol robustness (hand-written codec): Go fuzz tests for every
  decoder; malformed/truncated/oversized packet tests; encode/decode
  round-trips; Go ↔ Godot golden binary fixtures (checked-in
  hex vectors both sides decode identically).
- Resilience: slow-client/backpressure tests; crash injection during
  trade/death/snapshot (assert §8.1 invariants hold); PG-loss/recovery
  tests; cell-boundary handoff races; reconnect/full-resync tests;
  stale/duplicate intent tests.

### 12.1 Load and capacity evidence

Measure the compiled application with real binary clients, signed
test identities and a disposable PostgreSQL 18 database. Run the
driver only against its own loopback listener. No caller-supplied
target, tokens or database. Keep setup, warm-up, measured play, fault
injection and final retirement distinct. Exercise classic streaming
and seeded procedural baselines. Include concentrated viewers,
bounded random walks, successful attacks, public speech, acknowledged
economic changes and periodic saves. Renew expiring access tokens
over live connections. Never log individual tokens or database URLs.

The local mixed scenario keeps an unarmed pair outside the protected
square, with a health floor to avoid lethal sparring. Two other
players explicitly allow gifts, then pass the same mace back and
forth. Check the old handle disappears and the same condition and
quantity appear on the recipient. Alternate depositing and withdrawing
a complete coin stack on each banking character. Use distinct initial
amounts for all players. Require the private balance and the resulting
pack on each transaction. The remaining players share a small area
and send staggered movement inputs at 4 Hz plus public speech. Report
attempted and confirmed operations separately. A slow driver skips and
reports missed input slots instead of creating catch-up bursts.

All local clients share one source IP. Preserve the production
admission and renewal budget (§11). Pace groups of at most 16 login
or renewal requests with a one-second interval between groups.
Report the full time for admission separately from the time spent
playing. Include actual five-minute credentials and cross the first
hard authorization deadline in a sustained drill.

Record the revision, machine, effective application resource limits,
mode, seed, concurrency, scenario, duration and measurement boundary.
State which resources are outside the budget. A local comparison
budget is provisional. External hardware and the concurrent player
target remain unconfirmed. Keep application work separate from
driver load and database capacity. For local stepped and sustained
runs, report the CPU seconds, interval duration, mean cores and
lifetime memory peak for the game, driver and dedicated PostgreSQL
container separately. Record the driver's CPU affinity. State the
basis for each peak, including any page cache. Take samples around
the same admission, warm-up and measured intervals. Reject a reset
or a change of identity. Use a dedicated test database for the
capacity comparison. Record PostgreSQL version and verify
`fsync`, `synchronous_commit` and `full_page_writes` are on before
admission. Short functional tests on a faster disposable fixture
do not establish a performance baseline. Local loopback tests cannot
certify a player's network or client rendering.

- Use counter and histogram differences over the same interval.
  Validate every required series and bucket. Reject resets and
  incomplete runs. Report sample counts, sums and cumulative bucket
  counts with nearest-rank percentile bounds. Do not interpolate a
  precise time from coarse buckets. At 20 Hz the exact count of
  executed steps taking at least 50 ms proves the strict p99 gate.
  Report actual tick throughput, holds and missed cadence alongside
  work time. Require at least 99% of expected ticks for a healthy
  local comparison window, allowing one tick for interval alignment.
- Count outgoing application bytes including the protocol header.
  Separate 203–206 entity traffic, 218 terrain, 219 completion and
  220 listings from total output. Report rates, client counts, entry
  times and reconnect progress. Keep WebSocket and TLS overhead out
  of these figures. Observe actual work and responses in addition
  to attempted inputs. Report unsuccessful requests.
- Preserve the existing queue bounds and §8.3.14 saver histogram.
  Expose fanout queue depth, capacity and the existing cumulative
  movement drop count through the private registry. Sampling must
  never wait on the simulation or take a presence lock. Record
  ingress rejections, queue depth, ACK lag, coalescing, state drops,
  disconnect reasons, stale snapshots and failed saves. A missing
  measurement is not a zero observation. Initialize all bounded
  counter series at registration, including unknown protocol values,
  persistence outcomes and each stale aggregate. An unused opcode
  then has an explicit zero at both boundaries.
- For healthy runs require sustained play, successful saves, correct
  frame order, no unexpected disconnect, no saturation, no authority
  loss and no item or coin discrepancy. Reconcile from durable rows
  and confirmed operations after the drain. Keep slow-client,
  withheld-ACK and mass-reconnect results separate. Explicitly
  distinguish expected fault effects from failures of healthy peers.
  Require a complete fresh baseline after reconnection.

Use repeated measurements to identify the limiting stage. Recommend
spatial sharding only when the simulation owner is the demonstrated
constraint. Quantify any transport, storage or driver limit first.
Keep the approval gate open until the chosen target passes in the
intended environment. A bounded soak cannot close the 24-hour gate.

## 13. Decisions and remaining external dependencies

1. **Chunk/cell constants**: DECIDED — voxel chunk **16³**, sim cell
   **32 m**, AOI radius **96 m** default (tunable to 128 m on min-spec
   evidence); 1 M59 square ≈ 1 m for range ports. Low-end clients targeted:
   conservative streaming/AOI budgets, validated on min-spec hardware.
   Portal volume format is defined in §4.1. Use the same fixtures in
   the engine and backend. Keep the visual client sign-off separate.
2. **Movement authority**: DECIDED — **server-authoritative** (M59 was
   client-authoritative with log-only enforcement; we do the opposite).
   `102 move {inputSeq, heldDirs, runFlag, yaw}` ≤ 10 Hz, never positions;
   header tick = sampling tick; server integrates at 20 Hz and echoes
   `lastProcessedInputSeq` in `205`; client rewinds+reapplies on error >
   0.5 m (§6.3). Speeds: walk ~3.5 m/s, run ~7 m/s with M59 vigor gate
   (run needs vigor ≥ 10). Melee validated by server-side range check at
   processing time. **Lag compensation: skipped for MVP but designed
   for** — sim keeps a per-entity position-history ring (2 s @ 20 Hz) from
   day one and hit validation lives in one isolated function, so rewind
   plugs in later without protocol changes.
3. **Characters/account limits**: DECIDED — **2/account** (slots 0/1,
   partial unique index — transactional, §8) **and one `IN_WORLD` session
   per account** (second `enter_world` kicks the old world session, §6.1:
   no same-account multiboxing/self-trade by construction — reviewed and
   locked). Deleted names reusable via partial unique index.
   Display names DECIDED (§9 creation rule: charset/NFC/3–16/blocklist).
4. **Auth**: DECIDED — **external Keycloak IdP, Authorization Code + PKCE
   via system browser** (no Godot OIDC package needed: `OS.shell_open` +
   `TCPServer` loopback callback + `HTTPRequest` exchange + `HashingContext`
   S256; direct grants forbidden as insecure). Registration/reset/mails stay
   in Keycloak. Access JWT ~5 min + `reauth` over live WS; refresh via
   `offline_access`. Default realm `voxilian`, public client `voxilian-game`,
   API audience `voxilian-server`, access TTL 300 seconds. Age/rating
   handling remains a product decision outside the token validator.
5. **World authoring**: DECIDED — **two modes**: `classic` (hand-authored,
   M59-faithful regions for returning players; more work, ships incrementally
   starting with the starter region) and `procedural` (deterministic
   seeded generation). Mode + seed are server config (`world.mode`,
   `world.seed`); sim runs against a `WorldSource` interface so both feed the
   same cells/volumes/flags pipeline. Layouts are M59-*inspired*, not copied
   (trademark/content note in `meridian59.md` header). Use the shared TOML
   atlas and versioned descriptors in §4.1. Both modes use the same
   fixed sites, volumes, entry paths and interiors.
6. **Prod target**: DECIDED — **single VPS + compose**; app image from
   **GHCR** (`ghcr.io/dlukt/voxilian`, CI-published); PG is the **existing
   prod instance** (dedicated database + owner user, external to compose).
   Terminate TLS at the deployment reverse proxy. Keep the upstream
   listener private. Confirmation of backup retention and a successful
   point-in-time restore on the external PG service is a launch gate.
   **External evidence pending.** No operator record of retention or a
   completed restore was available for this review. Keep §10.3 and
   M12-T1g open until the service owner supplies verifiable evidence.
7. **MVP content scope**: DECIDED — **all spell schools, all skills, all
   mobs** (full M59 data port per `meridian59.md` §§5/7/8, not the cut-down
   slice). Consequence: seed data must cover every school/skill/mob proto +
   costs/effects/loot tables up front; phasing applies to meta-systems only
   (guilds/factions/justice stay phase 2).
8. **Protocol encoding**: DECIDED — **WebSocket + hand-packed binary,
   M59-style** (§6: opcode envelope, fixed-point positions, stdlib-only
   codecs both sides; JSON for admin/debug only). gRPC explicitly rejected
   for the game plane (wrong model for AOI fanout + immature native dep on
   low-end clients); protobuf is the documented escape hatch, envelope
   survives it.

## 14. Version history

- v0.4.92 — count legal misses and check every eligible hit from swing
  75 until a gain or proficiency change. Keep ready practice on re-entry.
- v0.4.91 — restore the 75-swing weapon check for all characters.
  Keep saved practice, private progress and earned skills.
- v0.4.90 — use Young Rats on the east road, check beginner weapon
  skills every 15 swings and report private practice and lesson requirements.
- v0.4.89 — target Godot 4.8 for the client. The wire protocol is unchanged.
- v0.4.88 — separate driver and database costs in the capacity and launch plan.
- v0.4.87 — check all three Keycloak clock readings within the token exchange.
- v0.4.86 — require durable database writes for local capacity evidence.
- v0.4.85 — preserve the live authentication budget during local load tests.
- v0.4.84 — exercise repeated two-player gifts alongside banking and concentrated movement.
- v0.4.83 — require explicit zero samples for bounded load counters.
- v0.4.82 — specify load measurements, reconciliation, fault isolation and capacity sign-off.
- v0.4.81 — order outbound retirement before removing the shutdown sequence allocator.
- v0.4.80 — specify canceled reply admission during forced shutdown.
- v0.4.79 — recheck the deployed release after acquiring world ownership.
- v0.4.78 — specify offline deployment locks and verified production connections.
- v0.4.77 — specify database grant and startup checks for the production role.
- v0.4.76 — specify isolated deployment, image promotion and runtime database access.
- v0.4.75 — specify motion cutoff, rejected controls and brief outage recovery.
- v0.4.74 — define movement and entry errors across the owner readiness boundary.
- v0.4.73 — specify database outage admission, movement grace and recovery.
- v0.4.72 — specify database ownership across reconnects and divide process supervision.
- v0.4.71 — roll back provisional terrain transfers when readiness clears.
- v0.4.70 — specify WebSocket admission and disconnect ownership while draining.
- v0.4.69 — preserve the final stationary movement anchor across throttled ticks.
- v0.4.68 — require evidence of repeat abuse before a movement sanction.
- v0.4.67 — specify cancellation precedence for queued and writing movement on one handle.
- v0.4.66 — expose the specified death cost through world service settings.
- v0.4.65 — require recovery after an unproven portal commit and plan the live world composition.
- v0.4.64 — separate persistence admission, in-flight completion and quiescent retries.
- v0.4.63 — define held owner pulses and distinguish a stalled owner from an intentional pause.
- v0.4.62 — specify executable startup, bounded shutdown and service settings and split production integration.
- v0.4.61 — specify live snapshot ordering and divide retirement and recovery verification.
- v0.4.60 — specify gift stack sizes, catalog durability and capacity checks.
- v0.4.59 — specify the shared WebSocket and CLI operator contract and split implementation.
- v0.4.58 — pin production token validation, signing-key rotation and authentication limits.
- v0.4.57 — specify the Keycloak realm, loopback client and test login contract.
- v0.4.56 — clarify live cell introductions and movement ordering for streamed worlds.
- v0.4.55 — specify staged entry, reliable world streaming, paced terrain and catch-up.
- v0.4.54 — pin procedural terrain v1 and its cross-engine parity checks.
- v0.4.53 — specify the Western Vaults, continuous gate traversal and district visibility.
- v0.4.52 — specify atomic Underworld exits and recovery through the live atlas.
- v0.4.51 — specify the shared atlas, authored terrain layers and settlement checks.
- v0.4.50 — specify shared world constants, portals, district visibility and classic voxel encoding.
- v0.4.49 — define playable temple and armsmaster trials for the three required lesson unlocks.
- v0.4.48 — keep inactive spells out of character choices, lessons and learn-point counts.
- v0.4.47 — specify trusted item casts and target selection for charged implements.
- v0.4.46 — specify permanent equipment rituals and split the ownership and combat checks.
- v0.4.45 — specify curse release and hostile inventory spell settlement.
- v0.4.44 — specify private equipment targeting and durable item enchantments.
- v0.4.43 — specify distillation recipes and durable mana crystal charges.
- v0.4.42 — specify creation probabilities and durable temporary equipment lifetimes.
- v0.4.41 — define critical item changes and divide the remaining spell work.
- v0.4.40 — specify spell effects on undead and corpses and progression past starting karma.
- v0.4.39 — specify player-controlled creatures, copies, summoned allies and seduce.
- v0.4.38 — define reversible illusions, creature forms and atomic feigned drops.
- v0.4.37 — define recipient-specific magical senses, eavesdropping and tracking.
- v0.4.36 — specify the shared three-caster prism and temporary shadow rift.
- v0.4.35 — specify delayed rescue, private spell choices and named travel sites.
- v0.4.34 — distinguish movement clouds, mana transfers and the seven deferred catalog entries.
- v0.4.33 — specify visible spell walls, overlapping hazards and atomic sweep pickups.
- v0.4.32 — cross-reference mana nodes in the wire and world handle tables.
- v0.4.31 — specify area control, mana node melding and nodeburst release.
- v0.4.30 — keep light and visual effect ids separate from the ability group.
- v0.4.29 — specify perceived light, private effects and weather spells.
- v0.4.28 — specify combat fields, discordance and committed death reactions.
- v0.4.27 — specify area magic restrictions and school damage.
- v0.4.26 — specify jala combat modifiers, remaining trance time and jig restrictions.
- v0.4.25 — distinguish instrument power and safe performance replacement from interruption policies.
- v0.4.24 — specify sustained spell payments and jala performance and regeneration rules.
- v0.4.23 — partition remaining room spells and specify bounded seamless area membership.
- v0.4.22 — specify guard aggression, ranged creature attacks, innate boss control and counters.
- v0.4.21 — correct dishonor against the supplied scripts and define haste and movement costs.
- v0.4.20 — define disabling spells and counters at attack and cast boundaries.
- v0.4.19 — specify reversible battle effects and common hold enforcement.
- v0.4.18 — specify resistance, absorption and deflection before integrating personal defenses.
- v0.4.17 — define on-hit poison and disease data, nonlethal pulses and cure thresholds.
- v0.4.16 — specify live healing, resource transfers, personal status and dispel rules.
- v0.4.15 — define bestiary, spawns, cast pools, loot normalization and service coverage.
- v0.4.14 — project confirmed corpses independently of database clock skew.

- v0.4.13 — resolve loot dependencies and specify durable ranged attacks.

- v0.4.12 — define automatic Disarm rolls, held mobs and durable item changes.

- v0.4.11 — clarify the six registered spell schools, costs, drains and eligibility.

- v0.4.10 — define private bank and vault controls, merchant pricing and audit.

- v0.4.9 — bind trade acceptance to acknowledged terms and define peer previews.

- v0.4.8 — clarify skill registration, starter choices and automatic Disarm.

- v0.4.0 — align project status and goose pin with the repository.
  Add §9.6–9.9, the 202/13 refusal code, executable and release
  requirements, and deployment defaults. Existing wire layouts unchanged.

- v0.3.59: correct M5-T5c4 reconnect bootstrap completeness
  (docs only; no schema/query/code change). New §9.5.1m
  supersedes the v0.3.58 L10/L11 materialization
  sentences after independent review found two blocking
  defects: reconnect installed `Durable.Items == nil`
  despite PG-owned inventory (no later hydration step),
  and reconstructed runtime inputs from hard-coded
  `10`/`10` instead of the durable base stats. Frozen
  corrections: complete bootstrap installs
  `CharacterID`/position/`PlayerVitals`/runtime inputs/
  full `PlayerDurableState` incl. the exact authoritative
  inventory item set/atomically-hydrated optional
  pending; inventory membership is exactly directly
  character-owned `kind = 0` rows in ascending item-id
  order (ground/corpse/vault/contained excluded as
  unrepresentable and not carried); dedicated read-only
  `LoadPlayerBootstrapRecovery` in ONE `REPEATABLE READ`
  / `READ ONLY` transaction (`LoadDeathCharacterRecovery`
  NOT widened); exactly one minimal read-only
  `ListCharacterInventoryItems` query authorized, no
  migration; `effective = bound(base + 0, 1, 70)` from
  the real durable base stats, powers `0`, multiplier
  `1`, no magic constants. All sixteen §9.5.1l transport
  boundaries preserved. No split, still TWENTY-THREE
  tasks; meridian59.md untouched. Checkbox state
  reverted: T5c4 `[ ]` (T6/T7 and M5 exit `[ ]`).

- v0.3.58: freeze M5-T5c4 death wire/state integration +
  reconnect contract (docs only; no schema/query/code
  change). New §9.5.1l freezes the sixteen
  transport/reconnect boundaries the v0.3.58 audit found
  under-specified: authoritative 214 at the successful
  owner `DeathPersisting` transition (new narrow
  non-blocking death-begin presentation seam; no HP
  polling, no Store-callback emission, no reconnect
  emission; one 214 per live attempt per recipient/session
  epoch); 214 to all currently-ready viewers incl. the
  controlling session, each with its recipient-local
  `VisibleHandle` (deterministic order, lock released
  before outbound, per-recipient failure isolation); 215
  only after accepted owner completion
  (`DeathCompletionApplied`, `AwaitingRespawn`) carrying
  the exact accepted position via `gateway.WirePosition`
  (no recompute, no PG read, no duplicate-215 recovery —
  reconnect is recovery); 214-before-215 via the existing
  per-session critical FIFO with no rollback on transport
  failure; post-death teleport AOI reconciliation through
  the existing Presence/fanout primitives plus one narrow
  relocation control on the existing fanout machinery
  (with `CancelState` for stale 205; no fake movement, no
  second viewer map); gateway-ephemeral 120 correlation
  established only on exact 215 admission
  (`{session, EntityID, CharacterID, DeathAttemptToken}`,
  no wire epoch, no CharacterID-only fallback, no
  cross-epoch inheritance, exact duplicate idempotent);
  additive same-mailbox `EnqueuePlayerReleaseRespawn`
  (§5.2.10 +1 kind); 120 error mapping
  (malformed→protocol_error, rate→upstream, saturation→
  retry, missing/diverged→internal fail-closed,
  stale→protocol_error, exact duplicate→silent Duplicate);
  disconnect-before-120 keeps `AwaitingRespawn` with no
  durable ack debt and fresh-baseline reconnect;
  takeover isolation via Presence mapping + exact token;
  reconnect player bootstrap from materialized state
  (fresh `Alive`, pending hydrated iff durable present;
  no old token/ack/epoch replay); one narrow
  `gateway.PlayerBootstrapLoader` seam with the concrete
  adapter in `internal/persist` over
  `LoadDeathCharacterRecovery` (explicit narrow scope
  widening; gateway still never imports store/pgx/sqlc);
  atomic `EnqueueAddPlayerEntityWithRecovery` owner
  bootstrap (§5.2.10 +1 kind) closing the
  add-then-hydrate intermediate; crash-state derivation
  from materialized PG only; `TryCritical` async fanout
  with per-recipient fail-closed and no gameplay
  rollback; `proto`/`testdata/protocol` unchanged.
  Repeats the binding rule with implementation force:
  120 != `LeaveHold` != `ApplyDeathPenalties`
  (pending bit-identical across 120). No split, still
  TWENTY-THREE tasks; `meridian59.md` untouched.
  Checkbox state unchanged: T5a/T5b1a/T5b1b/T5b2a/T5b2b/
  T5c1/T5c2a/T5c2b/T5c3a/T5c3b/T5c3c1/T5c3c2/T5c3c3a/
  T5c3c3b/T5c3c3c1/T5c3c3c2/T5c3d1/T5c3d2a/T5c3d2b1/
  T5c3d2b2/T5c3d3a/T5c3d3b `[x]`,
  T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.57: correct M5-T5c3d3a death-penalty retry and health semantics
  (docs only; no schema/query/code change). Freeze the anti-reroll
  rule in §9.5.1k: once the first death-penalty RNG draw has occurred
  for an accepted LeaveHold event, NO subsequent fallible persistence
  preparation or publication failure may return the player to an
  ordinary Alive state from which the event can be replanned/rerolled.
  Correct the canonical first-attempt order to structural validation,
  Reserve (synchronously/non-blockingly owning the queue permit +
  Saver critical slot; failure means zero RNG, Alive, pending
  unchanged, no epoch consumed), exactly one `PlanDeathPenalties`,
  build/deep-freeze the exact capture, consume `penaltyEpoch` +
  install the private attempt + lock to
  `PlayerLifeDeathPenaltyPersisting` BEFORE any remaining fallible
  Prepare/Activate, then Prepare, then Activate (superseding the
  v0.3.56 Prepare-while-Alive / Prepare-failure-Alive order); a
  Prepare or Activate failure after install keeps the lock, epoch,
  exact capture/plan, and pending with `persistenceActive == false`,
  and `PlayerRetryDeathPenaltyPersistence` reuses that exact
  capture/token/plan with zero RNG. Freeze completion health
  semantics: install the exact stored Vitals + Durable, run the
  existing owner-local `reconcileHealth` at the current tick, then
  clear pending/attempt and return Alive (no `commitVitals`, no
  observer event, no mana/rest reconciliation; mana/rest slots stay
  bit-identical; a MaxHP loss may arm/cancel/persist the health slot
  per the frozen `reconcileHealth` rule). Correct `meridian59.md`
  Justice wording identically (Outlaw cleared on the full-cost
  branch; Haunted on Frenzy/Chaos or the full-cost branch) with the
  frozen flag values. No split, still TWENTY-THREE tasks; the d3b
  recovery contract is unchanged. Checkbox state unchanged:
  T5a/T5b1a/T5b1b/T5b2a/T5b2b/T5c1/T5c2a/T5c2b/T5c3a/T5c3b/
  T5c3c1/T5c3c2/T5c3c3a/T5c3c3b/T5c3c3c1/T5c3c3c2/T5c3d1/
  T5c3d2a/T5c3d2b1/T5c3d2b2/T5c3d3a `[x]`,
  T5c3d3b/T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.49: freeze M5 proven death persistence recovery
  (docs only; no schema/query/code change). Freeze the c3c3b
  recovery contract in §9.5.1h: the failed/ambiguous
  `CommitDeathEntry` MUST NEVER be blindly replayed (only a
  successful acknowledgement or a PROVEN lost-ack may produce a
  sim completion; stale/conflict/newer-state/recovery-failure
  stays fail-closed in `DeathPersisting`); exact callback
  expected revisions observed from the actual
  `WriteCriticalSet` callback input (never pre-gate samples,
  placeholders, or guesses); recovery runs only on
  `ErrSaverReconcileRequired`; every participant (character
  root + every affected item root, deterministic ascending
  `ItemID` order) recovers through worker-local
  `NewReconcileState(E)` plus the existing
  `DeathCharacterReload` / `DeathItemReload` / `ReconcileSaver`
  with worker-local `Apply` closures; commit proof requires
  every recovered root at exactly `expected+1` plus semantic
  character/item content equality (JSON semantics, never raw
  bytes; unknown advancement keys significant; pointer presence
  significant), the exact newbie-home/Underworld pending-death
  shape (`CorpseID` never a strict identity), and the frozen
  PK-protection treatment; proven lost-ack delivers the frozen
  c3c3a completion with NO Store replay; unproven recovery
  returns the stable `ErrDeathCommitUnproven` sentinel with no
  completion and no replay; `Applied` and idempotent
  `Duplicate` are success; `ErrSimIngressFull` redelivers the
  SAME frozen completion on bounded worker resources while
  engine-stop/mismatch errors are terminal. Update the §9.5.1
  ownership split and the T5c3c3b row to frozen v0.3.49.
  `meridian59.md` untouched. Checkbox state unchanged:
  T5a/T5b1a/T5b1b/T5b2a/T5b2b/T5c1/T5c2a/T5c2b/T5c3a/T5c3b/
  T5c3c1/T5c3c2/T5c3c3a `[x]`,
  T5c3c3b/T5c3c3c/T5c3d/T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.48: freeze M5 immediate-death async completion split
  (docs only; no schema/query/code change). Split the former
  single T5c3c3 into T5c3c3a (authoritative immediate-death
  owner completion + typed completion ingress, `internal/sim`
  only, depends on T5c3b + T5c3c1 + T5c3c2) + T5c3c3b (bounded
  off-owner `CommitDeathEntry` + materialized recovery executor,
  depends on T5c3c3a + T5c2a + T5c2b; worker MUST NEVER mutate a
  live sim entity; recovery algorithm deferred to its own audit)
  + T5c3c3c (zero-HP/T5a orchestration + double-death gate +
  bounded execution submission, depends on T5c3c3a + T5c3c3b +
  T5a + T5c3c2; MUST NOT strand a player in `DeathPersisting`
  on executor saturation); new §9.5.1h freezes the c3c3a
  contract (store-independent `ImmediateDeathCompletion` value
  with token/placement/vitals/runtime-inputs/durable only;
  ephemeral runtime-input ownership with validation + install
  but no resolution and no PostgreSQL; owner-local completion
  operation as the canonical future c3c3b target with c3c1
  `PlayerAcceptPostDeathState` behavior-compatible; c3c1 token/
  lifecycle validation domain; duplicate-before-payload-
  validation zero-mutation ordering; full prevalidation with
  durable deep-freeze before any live mutation; atomic install
  composing `PlayerInstallPostDeathState` with durable shadow
  replacement only after success; `PlayerDurableStateOf`
  post-state proof; no `PlayerVitalsObserver` replay; typed
  same-mailbox completion ingress with frozen payload ownership
  and exact admission semantics; removal/ABA rule; no
  pending-death runtime state). Revised §9.5.1 (M5-T5 is now
  SEVENTEEN tasks; T5c3d now depends on T5c3c1+T5c3c2+T5c3c3a+
  T5c3c3b+T5c3c3c+T5b2a+T5b2b+T5c2a+T5c2b; T5c4 now depends on
  T5c3a+T5c3b+T5c3c1+T5c3c2+T5c3c3a+T5c3c3b+T5c3c3c+T5c3d + the
  M4 gateway/presence/fanout foundation) plus the v0.3.48
  supersede note in §9.5.1f. `meridian59.md` untouched.
  Checkbox state unchanged: T5a/T5b1a/T5b1b/T5b2a/T5b2b/T5c1/
  T5c2a/T5c2b/T5c3a/T5c3b/T5c3c1/T5c3c2 `[x]`,
  T5c3c3a/T5c3c3b/T5c3c3c/T5c3d/T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.47: freeze M5 complete death capture mapping (docs only; no
  schema/query/code change). Correct `ResetAtrophyFlags` against
  the normative upstream source
  (`Meridian59/Meridian59@095c07b69e957fb5c49593e6ad488b4c64ba088d`,
  `player.kod` `ResetAtrophyFlags` negates EVERY entry in BOTH
  `plSpells` AND `plSkills`): Voxilian durable mapping is
  `ResetAtrophyFlags == true` => `AtrophyFlag = true` for EVERY
  spell AND EVERY skill (the prior prose mentioned spells only;
  T5a boolean behavior already correct, unchanged). Correct the
  `meridian59.md` §9.5 wording identically. New §9.5.1g freezes
  the T5c3c2 capture/mapping boundary: store-independent
  `PlayerDurableState` shadow (karma/advancement/flags + complete
  spells/skills/items; no revision/pending/corpse/session/Store
  state; position/vitals stay live-authoritative), validation
  (advancement top-level-object JSON; catalog-unique spell/skill
  IDs; ability 1..99; ItemID > 0 unique; ProtoID 1..65535;
  Enchants JSON; int32 Qty/Hits; order-preserving, no silent
  sort, opaque capture-order T5a keys never equal to ItemID),
  deep-freeze/aliasing rules, additive full-state installation
  (`AddPlayerEntity` compatible; invalid durable state consumes
  no EntityID; legacy minimal players fail capture closed with
  `ErrPlayerDurableStateMissing`; no gateway ingress in c3c2),
  no world-entry PG loader (no SQL/migration/sqlc/Store-read),
  advancement JSON contract (`{}` creation; missing
  `adv_points`/`gain_chance` => semantic 0; pure sim-owned
  decode helper for T5c3c3; unknown fields opaque),
  no-timer encoding (absence of `adv_timer_due` == no deadline;
  Normal deletes the key; Cheap preserves bytes byte-for-byte),
  Normal advancement mapping (planned points/chance, `0x70`
  gain-flag clear, all spell+skill atrophy reset, deadline
  delete; karma/unrelated flags/abilities/membership/
  `school_casts`/unknown keys preserved; no durable
  kill-target), Cheap preservation (bytes/flags/atrophy
  bit-identical; avoided rejected), atomic owner-local
  begin+capture composing c3c1 (shadow verified first; same-turn
  quiesce/epoch/life transition; exact token; HP==0 owned by
  c3c1; no dispatch/disposition/double-death/Store/goroutine),
  pure real-death builder over base + resolved T5a outputs
  (disposition/placement/vitals/corpse/pending/advancement/drop
  consistency; no Store import; no persistence), Normal drop
  mapping (complete Qty/Hits/Enchants; ground at captured death
  position; inventory removal; base/T5a order; PK metadata from
  T5a only), Token special relocation (resolved Token ItemID
  exactly once; ground; zero PK; removed; generic cheap entries
  stay non-dropping; no threshold rediscovery), resulting
  post-death durable shadow carried for c3c3 install, sim-only
  killer identity, `ProtoID` immutable (never into
  `ItemSnapshot`), `internal/persist` mm conversion
  (`math.Round(meters*1000)` int64 per axis; NaN/Inf/int64
  overflow rejected; same helper for death/post-death/item
  positions), mechanical Store mapper (zero `ExpectedRevision`
  placeholders owned by T5c2b; complete character/items/killer/
  corpse/pending metadata; zero request on error; output
  aliasing independence), absolute revision ownership, no
  double-death timestamp state, no Saver/recovery/worker, no
  gateway/proto. Also correct the v0.3.46 history-text mistake
  that listed `M5-T5c3c1` as unchecked (tracker already `[x]`).
  Checkbox state unchanged: T5a/T5b1a/T5b1b/T5b2a/T5b2b/T5c1/
  T5c2a/T5c2b/T5c3a/T5c3b/T5c3c1 `[x]`,
  T5c3c2/T5c3c3/T5c3d/T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.46: freeze M5 death advancement timer fidelity (docs only; no
  schema/query/code change). Correct §9.5.6 against the normative
  upstream source
  (`Meridian59/Meridian59@095c07b69e957fb5c49593e6ad488b4c64ba088d`,
  `player.kod` `Killed` normal-death branch): the Normal-death
  immediate advancement result is FIVE effects (points → 0, gain
  chance integer-halved truncating toward zero, `ResetGainFlags`,
  `ResetAtrophyFlags`, advancement timer cancelled via
  `DeleteTimer(ptAdvancement)`), while a cheap real death leaves
  points/chance/flags AND the existing advancement timer/deadline
  unchanged and avoided death never reaches the plan. Freeze the
  pure-plan extension as one explicit boolean intent
  (`CancelAdvancementTimer`: Normal = true, Cheap = false — no
  duration/`time.Time`/tick/deadline/handle/sentinel; T5a creates no
  timer handle, returns only immutable plan intent) and the
  `ResetGainFlags` ownership split (`poKill_target = $` is
  ephemeral live combat state with no durable representation;
  durable reset = clear `PFLAG_DID_DAMAGE`/`PFLAG_TOOK_DAMAGE`/
  `PFLAG_DODGED` = mask `0x000070`, preserving unrelated
  `characters.flags` bits; no live kill-target field added; M5-T7
  MUST NOT carry a pre-death kill target across a Normal death).
  `CancelAdvancementTimer == true` means the resulting complete
  durable advancement state has NO active advancement timer/
  deadline (a Normal death MUST NOT persist the pre-death
  deadline; exact inactive `adv_timer_due` JSON encoding is
  T5c3c2's own freeze; no migration). Add the T5c3c2 dependency
   note in §9.5.1f. `meridian59.md` untouched (already
   source-faithful here). Checkbox state unchanged: T5a/T5b1a/
   T5b1b/T5b2a/T5b2b/T5c1/T5c2a/T5c2b/T5c3a/T5c3b/T5c3c1 `[x]`,
   T5c3c2/T5c3c3/T5c3d/T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.45: freeze M5 immediate-death lifecycle split (docs only; no
  schema/query/code change). Split the former single T5c3c into
  T5c3c1 (immediate-death lifecycle gate + attempt correlation,
  `internal/sim` only, depends on T5c3a + T5c3b) + T5c3c2 (complete
  immutable immediate-death capture + Store-domain persistence
  mapping, depends on T5c3c1 + T5a + T5c2b; exact capture API
  deferred to its own pre-implementation audit) + T5c3c3 (bounded
  off-owner death persistence/recovery + zero-HP orchestration +
  typed owner completion, depends on T5c3c1 + T5c3c2 + T5c2a +
  T5c2b); new §9.5.1f freezes the `PlayerLifeState`
  (`Alive`/`DeathPersisting`/`AwaitingRespawn`, no respawn release
  in T5c3c1) + initial-Alive/handoff-preservation/removal rules +
  stable errors (`ErrPlayerNotAlive`/`ErrPlayerNotDead`/
  `ErrDeathAttemptMismatch`/`ErrDeathAttemptExhausted`) +
  per-entity ephemeral `DeathAttemptToken` epoch +
  raw-vs-active player resolution split + owner-local begin-death
  (`PlayerQuiesceForDeath` composition, epoch increment,
  `DeathPersisting` transition) + ordinary gameplay gates
  (`SubmitMove`/`EnqueueMove`, player `SetPosition`, `Player*`
  mutation families, runtime inputs, rest) + `DeathPersisting`
  `Step` quiescence + `AwaitingRespawn` internal-regen rule +
  correlated completion wrapper (applied vs zero-mutation
  duplicate, failed install keeps the attempt live) + removal/ABA
  rule + the complete-state persistence gap (T5c3c1 constructs NO
  `store.DeathEntryRequest`; re-reading older PG state over newer
  in-memory state is forbidden). M5-T5 is now FIFTEEN tasks;
  T5c3d now depends on T5c3c1+T5c3c2+T5c3c3+T5b2a+T5b2b+T5c2a+
  T5c2b; T5c4 now depends on
  T5c3a+T5c3b+T5c3c1+T5c3c2+T5c3c3+T5c3d + the M4
  gateway/presence/fanout foundation (revised §9.5.1, §9.5.15
  pointer, v0.3.45 note in §9.5.1e). `meridian59.md` untouched.
  Checkbox state unchanged: T5a/T5b1a/T5b1b/T5b2a/T5b2b/T5c1/
  T5c2a/T5c2b/T5c3a/T5c3b `[x]`,
  T5c3c1/T5c3c2/T5c3c3/T5c3d/T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.44: freeze M5 death-safe runtime transition primitives
  (docs only; no schema/query/code change). Correct the
  `meridian59.md` §9.5 immediate-death timer wording against
  the normative upstream source
  (`Meridian59/Meridian59@095c07b69e957fb5c49593e6ad488b4c64ba088d`,
  `player.kod`): real death calls `NewHealth`/`NewMana`/
  `NewVigor`, but `NewVigor` only bounds `piVigor` to
  1..`viMax_vigor` and redraws Vigor — it creates NO
  rest/vigor timer. Post-death runtime reinitialization is
  therefore health deadline recreated per `NewHealth`, mana
  deadline recreated per `NewMana`, rest deadline ABSENT; the
  T5a post-death Vigor value is already source-resolved and
  `Validate`-clean, never `PlayerStartResting`. New §9.5.1e
  freezes the exact T5c3b API (`PlayerQuiesceForDeath` +
  `PlayerInstallPostDeathState`, `internal/sim` only with no
  `store`/`persist`/pgx/sqlc/`gateway`/`session`/`proto`
  imports): quiesce-only ephemeral runtime mutation with
  sequence-anchor/history/recent-OpID preservation and no
  lifecycle gate; caller-authority rule (post-persistence or
  reconciled state only); all-or-nothing prevalidation;
  trusted explicit remap (no `SolidAt`, no clamp/snap;
  same-cell generation unchanged; cross-cell via the
  EXISTING `beginHandoff`/`commitHandoff` machinery with
  generation exactly +1); replay/dedupe identity
  preservation; position-history discontinuity reset
  (empty immediately after install, capacity preserved);
  accepted-vitals install with NO `PlayerVitalsObserver`
  event; runtime rebuild at the current tick with health/
  mana created from current inputs and rest NEVER
  auto-armed; single-owner atomicity. Checkbox state
  unchanged: T5a/T5b1a/T5b1b/T5b2a/T5b2b/T5c1/T5c2a/T5c2b/
  T5c3a `[x]`, T5c3b/T5c3c/T5c3d/T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.43: freeze M5 async death runtime ownership split (docs
  only; no schema/query/code change). Split the former single
  T5c3 into T5c3a (player runtime identity + typed owner
  ingress, `internal/sim` only) + T5c3b (death-safe relocation +
  runtime quiesce/reinitialization, `internal/sim` only) + T5c3c
  (immediate-death async persistence/reconciliation state
  machine, `internal/sim` + `internal/persist`) + T5c3d
  (pending-death / Portal / Underworld-exit async lifecycle,
  `internal/sim` + `internal/persist`); dependencies T5c3a <-
  T4b2 value domains, T5c3b <- T5c3a + T5a + T4b2, T5c3c <-
  T5c3a + T5c3b + T5a + T5c2a + T5c2b, T5c3d <- T5c3c + T5b2a +
  T5b2b + T5c2a + T5c2b, T5c4 <- T5c3a + T5c3b + T5c3c + T5c3d +
  M4 gateway/presence/fanout; M5-T5-complete is now
  T5a+T5b1a+T5b1b+T5b2a+T5b2b+T5c1+T5c2a+T5c2b+T5c3a+T5c3b+T5c3c+
  T5c3d+T5c4 (new §9.5.1d, revised §9.5.1/§9.5.1a/§9.5.1b/
  §9.5.1c/§9.5.15/§9.5.16, §5.2.10 carries four typed command
  kinds). §9.5.1d freezes the T5c3a API (`CharacterID` int64
  domain with `InvalidCharacterID == 0`, `ErrInvalidCharacterID`/
  `ErrCharacterAlreadyActive`, same-object binding, `CharacterID`
  in `EntitySnapshot`, `CharacterID -> EntityID` live index incl.
  `MIGRATING`, typed `AddPlayerEntity`/`AttachPlayerVitals` with
  no-`EntityID`-consumption rejection rules, `RemoveEntity`
  identity cleanup, handoff preservation, typed
  `EnqueueAddPlayerEntity` over the same bounded mailbox) and
  the typed bootstrap boundary (already-resolved inputs only; no
  PG/character-Service lookup, no pending recovery, no stat
  resolution; no `DeathCharacterRecoverySnapshot` widening, no
  `character.Descriptor` change; no new package). §3 freezes the
  dependency direction (`store` is the only production pgx/sqlc
  owner; `persist` may import `sim` + `store`; `sim` MUST NOT
  import `store`/`persist`/pgx/sqlc; `gateway` MUST NOT implement
  death gameplay or substitute Store transactions for the sim
  owner; no blocking PG on the sim-owner goroutine; no entity
  mutation from persistence goroutines). Future T5c3c/T5c3d MUST
  use bounded typed request/completion paths (no closure
  ingress, no goroutine-per-death, no PG in `Engine.Step`, no
  sim-side retries, no blind replay); §9.5.16 freezes that C→S
  120 `respawn_ack` is NOT the synonym for Underworld
  `LeaveHold`/`ApplyDeathPenalties`. `meridian59.md` untouched.
  Checkbox state unchanged: T5a/T5b1a/T5b1b/T5b2a/T5b2b/T5c1/
  T5c2a/T5c2b `[x]`, T5c3a/T5c3b/T5c3c/T5c3d/T5c4/T6/T7 and M5
  exit `[ ]`.

- v0.3.42: freeze M5 newbie-home no-pending death path (docs
  only; no schema/query/code change). New §9.5.8b freezes the
  source-faithful correction: a real death with
  `NewbieHomeRespawn == true` creates the normal corpse but
  teleports directly to the newbie home (no Underworld entry,
  no `LeaveHold`, no delayed `ApplyDeathPenalties`), so
  `PlanPendingDeath` returns `DeathPhaseNone` for it while all
  other real deaths (incl. cost-zero Underworld cheap deaths)
  stay `DeathPhasePending`; `DeathEntryRequest` gains one
  caller-resolved `NewbieHomeRespawn bool` (`true` requires
  cost 0, else `ErrInvalidDeathEntry` before Begin);
  newbie-home transactions CAS the character root first, then
  precheck the pending row via the existing generated query
  (existing row → `ErrDeathAlreadyPending`, never stale),
  then items/corpse/optional kill with NO pending insert;
  commit-ambiguity recovery stays materialized-state-only
  (no blind replay, no dummy pending row); T5c2a already
  supports `Pending == nil`; T5c2b scalar capture is
  unchanged; T5c3 remains blocked. `meridian59.md` §9.5 pins
  the `UserGotoDeadRoom` direct-`RID_NEWB1` route. Checkbox
  state unchanged: T5a/T5b1a/T5b1b/T5b2a/T5b2b/T5c1/T5c2a/
  T5c2b `[x]`, T5c3/T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.41: freeze M5 critical death persistence adapters (docs
  only; no schema/query/code change). New §9.5.1c freezes the
  T5c2b contract: `persist` composition between
  `Saver.WriteCriticalSet` and the frozen Store transactions
  (dependency `persist` -> `sim` + `store` only; Store
  unchanged; no migration/query/generated/`sim` change);
  DeathEntry participants are exactly character + one item root
  per `Items` element (zero items valid; duplicates fail before
  Store), Portal/Penalties are one-key critical sets;
  execution-time Saver revisions overwrite hostile
  `ExpectedRevision` inside the callback only; immutable
  request capture reusing the existing clone rules;
  `store.ErrStaleRevision` via `mapStale` (all three sentinels
  discoverable) vs semantic Store causes preserved (plus
  `ErrSaverReconcileRequired`, never `ErrSnapshotStale`);
  pre-callback Saver rejection calls no Store; callback maps
  only root revisions by key identity for Saver `expected+1`
  verification; ZERO public result until Saver success
  (`CorpseID`/`EffectiveCost` never escape early); no
  automatic reconciliation/retry (T5c3 reconciles via T5c2a);
  commit-ambiguity recovery is materialized state, never blind
  replay. Checkbox state unchanged: T5a/T5b1a/T5b1b/T5b2a/
  T5b2b/T5c1/T5c2a `[x]`, T5c2b/T5c3/T5c4/T6/T7 and M5 exit
  `[ ]`.

- v0.3.40: freeze M5 materialized death recovery (docs only; no
  schema/query/code change). Split T5c2 into T5c2a (materialized
  death recovery reads + reload adapters; depends on T5b1b + T5b2a
  + T5b2b) + T5c2b (critical death persistence adapters through
  `Saver.WriteCriticalSet`, incl. one-key sets for Portal/
  DeathPenalties; depends on T5c1 + T5c2a + the T5b Store
  transactions); T5c3 now depends on T5a + T4b2 + T5c2a + T5c2b;
  M5-T5-complete is now
  T5a+T5b1a+T5b1b+T5b2a+T5b2b+T5c1+T5c2a+T5c2b+T5c3+T5c4 (new
  §9.5.1b, revised §9.5.1/§9.5.1a). §9.5.1b freezes the T5c2a
  contract: `pending_deaths` is character-aggregate child state
  and `item_pk_protections` is item-aggregate child state, so
  death reconciliation MUST reload the composite shapes (complete
  root + full children + optional child, `created_at` excluded,
  corpse row never embedded); each read runs in ONE `REPEATABLE
  READ, READ ONLY` transaction (no `FOR UPDATE`, no lock, no
  mutation, no stale metric); soft-deleted characters fail with
  the `pgx.ErrNoRows` convention; missing root/location fails the
  whole load while optional-child absence yields nil; existing
  generated queries are reused (`ExpectedRevision` equals the
  persisted revision); `persist` staged `ReloadFunc` adapters own
  immutable copies and reuse `ReconcileSaver` unchanged; recovery
  never pins the corpse. Checkbox state unchanged:
  T5a/T5b1a/T5b1b/T5b2a/T5b2b/T5c1 `[x]`,
  T5c2a/T5c2b/T5c3/T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.39: freeze M5 death runtime integration layers (docs only;
  no schema/query/code change). Split the former single T5c into
  T5c1 (multi-root critical Saver coordination, `internal/sim`,
  Store-agnostic, no PG I/O) + T5c2 (death persistence adapters +
  materialized recovery) + T5c3 (sim-owner death lifecycle +
  resolved placement) + T5c4 (gateway death wire/state integration
  + reconnect E2E); dependencies T5c1 <- Saver foundation,
  T5c2 <- T5b1b + T5b2a + T5b2b + T5c1, T5c3 <- T5a + T4b2 + T5c2,
  T5c4 <- T5c3 + M4 gateway/presence/fanout; M5-T5-complete is now
  T5a+T5b1a+T5b1b+T5b2a+T5b2b+T5c1+T5c2+T5c3+T5c4 (new §9.5.1a,
  revised §9.5.1, new §8.3.17, §9.5.15 ownership -> T5c3, §9.5.16
  ownership -> T5c4). §9.5.1a freezes the T5c1 Saver contract:
  simultaneous multi-root gate ownership under one caller callback
  (ordinary per-root WriteThrough insufficient), canonical
  `AggregateKey.Less` gate order with caller-slice immutability,
  execution-time revision capture, per-participant critical dirty
  generations with `pending.gen <= critical` supersession,
  conservative post-invocation error rule (ANY callback error ->
  no revision advance, no pending clear, blanket reconcile-block
  with cause + `ErrSaverReconcileRequired`), no blanket block
  before invocation, `MaxInt64` fail-closed, exact
  `expected+1` result validation, atomic multi-participant
  bookkeeping, canonical result order, no new metric. Checkbox
  state unchanged: T5a/T5b1a/T5b1b/T5b2a/T5b2b `[x]`,
  T5c1/T5c2/T5c3/T5c4/T6/T7 and M5 exit `[ ]`.

- v0.3.38: freeze M5 death-penalty consumption ordering (docs only;
  no schema/query change). §9.5.11a now states the binding T5b2b Store
  order (validate, Begin, `saveCharacterSnapshotTx` exactly ONCE with
  its internal root-CAS-first, `GetPendingDeathByCharacter`, verify
  `pending.effective_cost == ExpectedPendingCost`,
  `DeletePendingDeathByCharacter`, commit once; no manual pre-CAS, no
  helper split; pre-verification state is tentative and rolls back
  atomically); freezes the raw-cost identity (`ExpectedPendingCost` =
  `DeathPenaltyInput.PendingCost`, NOT `DeathPenaltyPlan.ScaledCost`;
  90-vs-30 newcomer example); clarifies Underworld exit does not gate
  on `corpse_id` (set or NULL) or `portal_used` (false or true);
  confirms Store knows no `DeathPenaltyPlan` (T5a owns mechanics,
  T5c/runtime resolves, Store persists + consumes, no `internal/sim`
  import); confirms success always consumes pending (no `ClearPending`
  flag). Checkbox state unchanged: T5a/T5b1a/T5b1b `[x]`,
  T5b2a/T5b2b/T5c/T6/T7 and M5 exit `[ ]`.

- v0.3.37: split M5 durable death phase-two into T5b2a (durable
  Portal-of-Life state transition) + T5b2b (exactly-once
  Underworld-exit penalty consumption), docs only; no schema/query
  change. T5b2a <- T5a + T5b1b; T5b2b <- T5a + T5b1b + T5b2a;
  T5c <- T5b1b + T5b2a + T5b2b + T4b2;
  M5-T5-complete = T5a+T5b1a+T5b1b+T5b2a+T5b2b+T5c. Ledger contract
  frozen: Portal-of-Life writes ZERO ledger rows, Underworld-exit
  penalties write ZERO ledger rows (§8 ledger is the append-only
  money/item audit; §8.1 shares the txn only WHEN rows are
  produced); no death-penalty ledger kind invented; recovery stays
  materialized state. Ability wording corrected: characters.revision
  is the sole character aggregate CAS root; spells/skills are child
  rows replaced transactionally in the complete CharacterSnapshot
  (T5b2b reuses saveCharacterSnapshotTx). Portal frozen as its own
  durable transaction (character-root CAS + lowers-only
  effective_cost + portal_used TRUE; no corpse/item/kill/ledger/
  deletion/penalties) with once + lowers-only semantics
  (`min(C, P)`; flag TRUE even when proposed >= current, incl.
  cheap cost 0 vs proposed 5) and target-corpse identity
  (`corpse_id` match + `portal_used = false`; NULL/expired or
  different corpse invalid). T5b2b future contract frozen
  (complete snapshot, character-root CAS first, pending
  verification, saveCharacterSnapshotTx, same-txn delete, zero
  ledger). Checkbox state unchanged: T5a/T5b1a/T5b1b `[x]`,
  T5b2a/T5b2b/T5c/T6/T7 and M5 exit `[ ]`.

- v0.3.36: freeze M5 death-entry item relocation (docs only; T5a stays
  `[x]`, no schema/query change): normal player-death drops are GROUND
  placements at the death position (`item_locations.kind = 1`, death
  pos, all non-ground references NULL) — NOT `kind = 2` corpse-contained
  placements; the generated corpse ID serves `pending_deaths.corpse_id`
  (plus genuinely corpse-owned future behavior), never ordinary drop
  locations; the generic cheap `DeathDropPlan` stays empty while a Token
  death additionally carries a separate caller-resolved token
  unuse/ground-relocation side effect (unuse, rest-threshold restore,
  move to death room at death position; no PK protection via the
  player-killer path); ownership split frozen as T5a pure `TokenDeath`
  signal / T5c resolution / T5b1b atomic persistence with zero or more
  caller-resolved ground relocations. No Token proto/catalog ID is
  hard-coded; no token-class lookup belongs in Store.

- v0.3.35: documentation consistency correction only (no schema or
  implemented-behavior change): §9.5.1 T5b1b ownership now states the
  §9.5.8a decision verbatim — the atomic death-entry transaction covers
  the existing kills audit row only when the resolved killer fits the
  existing character/mob identity domain, and writes NO death/drop
  ledger row (no invented ledger kind). The older "kill/ledger audit"
  phrasing contradicted §9.5.8a and is removed.

- v0.3.33: freeze M5 soldier-shield death outcome (normative §9.5.14):
  source `Player.Killed` invokes the currently-used `SoldierShield`
  `OwnerDied(what=killer)` in the NORMAL-death branch with the source
  default `logoff = FALSE`; `soldierShieldDied` alone is insufficient so
  T5a exposes the complete immutable `soldierShieldDeathEffect` (no
  effect / delete shield / survive with exact post-death faction rank);
  rank 1..3 deleted, rank 4..10 survive via `ModifyFactionRank(-4)`
  bounded 1..10 with exact vectors 4->1, 5->1, 6->2, 7->3, 8->4, 9->5,
  10->6, gated on Normal + shield present + `IsEnemyAttack(killer)`; the
  `logoff = TRUE` branch belongs to the separate logoff-ghost system and
  is NOT merged into the T5a immediate `Killed` planner; unconditional
  `DeathNormal + FrenzyActive -> ErrInvalidDeathInput` guard frozen
  (cheap + frenzy stays accepted, avoided keeps early-return precedence).
  Reconciled `meridian59.md` §9.5 accordingly. No implementation change.

- v0.3.32: freeze M5 death semantics and split M5-T5 into T5a/T5b1/T5b2/T5c
  (normative §9.5): source-audited two-phase lifecycle (immediate
  `Killed`-equivalent death entry as ONE atomic critical transaction;
  delayed Underworld-exit `ApplyDeathPenalties`-equivalent as a SEPARATE
  one; no open transaction between); avoided-vs-cheap-vs-normal
  disposition with resolved world/game-mode inputs and no volume-flag or
  source-room-ID leakage into pure mechanics; 2-second double-death guard;
  corpse constants (600000 ms decompose, 25000 ms no-steal, whole-second
  death time, once-per-corpse Portal flag); ordered drop plan from
  resolved per-item policy with PK-protection policy (10 min) separated
  from its future storage; immediate advancement plan (points 0, gain
  chance truncated-half, gain/atrophy resets); immediate post-death
  vitals (frenzy half/max vs 1/1/vigor÷4-cap-50 with 0→1 floor and
  still-newbie angel-mana override); durable pending-death DECISION —
  current schema insufficient, T5b1 will add ONE narrow migration;
  settings-sourced DeathCost 1..100; exact Portal-of-Life formula
  (60-second strict boundary, /10 truncation, bound 5..80,
  lowers-only); delayed penalty branch order with exact d100 boundaries
  (HP roll `<=` cost vs ability rolls stamina `>` / cost `<`), eligibility
  > 5, clamp 1..99, murderer −2, still-newbie /3 with the inverted
  source PFLAG_TUTORIAL reading; RNG consumption order; justice/guild
  hook-flag classification; resolved Underworld placement seam;
  unchanged 120/214/215 wire ownership; T5a pure surface + non-scope +
  test minimums; `internal/sim` must not import store/pgx/sqlc and no PG
  on the sim owner goroutine; T5b1 `CommitDeathEntry` / T5b2
  `CommitDeathPenalties` conceptual boundaries under §8.1/§8.3 rules.
  Reconciled `meridian59.md` §9.5 against source (avoided-vs-cheap
  distinction, PFLAG_TUTORIAL inversion, exact roll boundaries, angel
  mail/mana, newbie-range respawn target, PK pointer/cheap-death
  sequencing, corpse metadata) + verified corrections recorded.

- v0.3.31: narrow M5-T4b2 composition freeze closing the three
  implementation-architecture gaps exposed by the completed T4b1
  integration (mechanics unchanged; no new source research): (a)
  runtime-input OWNERSHIP — §9.4b.14a freezes one plain-value
  `PlayerVitalsRuntimeInputs` snapshot (effective Stamina/Mysticism
  1..70, Restorate/Rejuvenate/ManaFocus/Invigorate powers 0-or-1..99,
  rest multiplier exactly 1..3, faction still phase-2 zero) stored on
  the player entity as the authoritative current resolved value with
  one validating owner-local update API, the source timing rule that
  input changes never restart a running deadline and affect only the
  next create/re-arm plus the fire-time rest multiplier, and no stale
  secondary cache; (b) STEP PHASE ORDERING — §9.4b.17 pins the final
  per-entity order (ownership verify -> movement consume -> integrate/
  handoff -> movement output -> health/mana/rest in fixed slot order ->
  history sample) inside the ONE tick-start worklist with no second
  global pass, including acted-marks-on-consume-before-timers and the
  documented Vigor-9 same-tick walk; (c) POST-COMMIT LIVE-STATE
  VALIDITY — §9.4b.22 freezes the one narrow commit guard (live commit
  requires after.Validate(); failure leaves bit-identical state, no
  event, caller error) while §9.4 T4a pures stay unbounded/
  source-faithful, pinning MaxMana 20-19 -> 1 allowed and 20-20
  rejected. Also §9.4b.3a freezes atomic T4b2-complete player
  initialization (vitals + runtime inputs validate before an EntityID
  is consumed; §9.4b.9 initial state installed atomically; no invented
  default stats) and §9.4b.10 pins the explicit armed/present bit with
  due==0 as a valid wrapped deadline.

- v0.3.30: freeze M5-T4b runtime semantics and split the broad row into
  T4b1 entity integration + T4b2 deterministic scheduling (normative
  §9.4b: single-writer deadline-slot model with one canonical
  CastTicks-equivalent ceil ms->tick conversion and serial32 due
  comparison bounded < 2^31, currentSimTick-based create/re-arm,
  at-most-one event per slot per Step with clear-first ordering,
  NewHealth/NewMana create/cancel/KEEP-existing-deadline semantics with
  HP>0 create guard and idle-player re-arm-without-healing, ungated mana,
  rest lifecycle with always-re-arm and below-threshold-only recovery,
  resolved-inputs-only regen supply with no live lookups and resolved
  1/2/3 room multiplier, tick-based stomach anchor with fractional-second
  preservation and documented no-offline-digestion MVP, actedSinceEntry
  first-action concept with movement/turn routing, cell-handoff
  preservation, resolved room-entry reset policy boundary with no ROOM_*
  bit assignment, deterministic canonical-order + fixed-slot-order tie
  break with documented quantization divergence, player Vigor>=10 run
  gate distinct from strict HasVigor, immutable dirty/event seam firing
  only on real change, owner-local mutation surface composing the T4a
  helpers, player/generic classification without EntityID overloading,
  and T4b1/T4b2 test minimums) + audit corrections recorded in
  `meridian59.md` (timer runtime facts, run gate, regen action gating).

- v0.3.29: freeze M5-T4a authoritative vitals state/mutation core
  (normative §9.4: canonical PlayerVitals value with 1/10000 exertion
  units, hp/base_max/max/mana/max_mana/vigor/threshold/stomach JSON
  names plus exertion with missing-means-zero, explicit validation
  domain with false invariants rejected, two-step base-max formula
  with actual delta, unclamping MaxHP modifier, loss/normal/over-max
  heal trio with the already-above-2xMax corner, pure timer one-steps,
  health/mana/rest interval formulas with Restorate/Rejuvenate/
  ManaFocus/Invigorate resolved seams, initial/node/double-node/compute
  mana arithmetic, strict HasVigor, strict >20000 exertion conversion
  with residual preservation vs rest clearing, 10..100 threshold with
  explicit errors, seconds-based lazy stomach decay with 1..100 post
  bound and <=100 eat-capacity seam, creation compatibility, T1/T2/T3
  composition boundary, stable errors, golden/property/fuzz minimums;
  T4b deferred: entity attachment, scheduling, moved-gating, handoff,
  tick integration, saver) + verified `meridian59.md` corrections
  (Fey-only double — AvarNode inherits standard, no Vale multiplier;
  stomach 1..100 post-update bound with seconds-based decay and
  +nutrition vigor points; HP over-max decay reuses the normal health
  interval, BOOST_DECAY is mana-only).

- v0.3.28: freeze M5-T3b special spell semantics (normative §9.3b:
  touch proficiency max(Punch,(Myst*3)/2) with dead viHit_Factor
  excluded, real-T1 hit composition, touch damage half+(half*power)/99+1
  with truncation order, mixed weapon+spell signature, duration
  Random(power/3,power/2) bound 10..75 ×6×1000 ms, no per-hit costs,
  Holy Touch undead-2x and karma/200 modifier; Illusionary Wounds
  player/monster /100 bases over buffed MaxHP with MaxHP/3 then HP-1
  caps, PolicyAbsolute, 20 s..80 s duration, applied-amount refund,
  factor-1-only reachability; Vampiric Drain post-application
  bound(dmg/2,1) and lethal bound(max/2,1) with explicit killed flag;
  Earthquake severity 1+power/25, squared-distance 64/400 falloff with
  100*(400-sq)/336 interpolation, caster/environmental/item-self
  (9*severity) modes, ordinary ALL+QUAKE policy; walls fire power/6
  (1..16) / lightning power/4 (1..25), illusionary direct-power with
  <35 threshold, base lifetimes, ±20 s jittered final lifetime
  30 s..200 s, 1350..1650 ms periodic jitter, Random(0,max) ordinary
  rolls, 5-active/4-passive distinction, once-per-period contract,
  illusionary IW reuse with non-lethal proof; new narrow sentinels;
  golden/property minimums) + verified `meridian59.md` corrections
  (wall maxDamage/duration per family, IW difficulty bound and
  buffed-Max cap precision).

- v0.3.27: split M5-T3 into generic core T3a + special archetypes T3b
  (new §9.3/§9.3a normative: spell-power 1..99 domain, generic
  SuccessChance order Hinder → 5..95 bound → no-LOS adjustment →
  d100<=chance → ReagentRing ForceSuccess rescue with full payment,
  exact strict no-LOS distance rule with equality-unchanged and no
  second clamp, mana-cost arithmetic with strict >40/>80 tiers and
  ceil equipment reduction floored at 1, karma ±10×level with
  equality-passing eligibility, BaseMaxHP-not-current-HP minimum
  gate, strict HasVigor exertion gate with full/half charges,
  reagent preflight substitute-consumed-before-roll contract,
  postcast check+arm ordering invariant, payment-before-trance with
  full/half plans and target-resisted cost rule, trance duration
  (150−power)% with ceil ms→tick conversion and no-refund/no-repay
  contracts, AttackSpell /99 scaling with truncation order and Mana
  Focus +1, player/item/monster origin matrix, absolute policy
  value, T1/T2/T3 pipeline boundary; §9.3b T3b boundary families;
  §9.3c new M5-T7 authoritative 103/104 runtime after T1..T6 with
  M5 exit after T7; T3a/T3b own pure mechanics only, no live
  vitals/gateway) + verified `meridian59.md` correction
  (piMinHitPoints gates BaseMaxHP via Player GetLevel, not
  current HP).

- v0.3.26: freeze M5-T2 defense mitigation semantics (new §9.2:
  T1/T2/T3/T4/T5 ownership, T1→armor→resistance→caps pipeline with no
  T2 minimum, T2-resolved PlayerDefense components without duplicating
  the formula, exact Parry/Block/Dodge capability gates, shared
  Agility-requisite skill-chance formula with unclamped chance and
  d100<=chance success, Parry/Dodge never rolled in combat with only
  Block gating shield reduction, DefensePower sums with shield
  exclusion, generic DefenseModifier value, exact random(r/3,r) +
  damage−1 cap + post-roll 2/3 damage-class rule, sequential
  order-independent multi-modifier application, block rating
  1..120 with piDefense_bonus placement, source-bit resistance
  tags/matching/aggregation/transform, durability/spellmod/catalog
  exclusions, golden vectors, property invariants) + verified
  `meridian59.md` corrections (capability-gate mapping, Parry/Dodge
  never rolled, piBlockBonus dead, disciple robe +5/0, per-side
  resistance clip, unified resistance transform).

- v0.3.24: correct M4-T5b2 fanout closure — targeted outbound state
  cancellation before 206 (§7.1.13, exact 206 ordering in §7.4.5);
  exact post-admission fanout-control completion with a race-free
  Close/admission boundary and non-blocking OnMovement (§7.4.3);
  emergency fanout ready/throttle invalidation with one short
  metadata mutex and exact post-sim-remove fallback (§7.4.6); and
  TransportLiveness.Close ownership of all Ping loops (§7.4.7).

- v0.3.23: freeze M4-T5b2 AOI fanout and transport liveness —
  gateway Presence gains an entity->viewer reverse index; one bounded
  1024-event fanout pump consumes sim MovementUpdate without blocking the
  sim owner; post-world-ready bootstrap emits deterministic 204 creates
  before a session becomes fanout-ready; live cell churn reconciles
  visibility with 204/206 and recipient-local non-reused NetEntityIDs;
  205 is recipient-local state-lane traffic capped at <=10 Hz with the
  processed-input anchor exposed only to the owning session. Raw WS and
  heartbeat teardown now use the same flush-first WorldExit composition;
  failed disconnect cleanup retains the stale session for retry rather
  than orphaning world state. Ping/Pong runs at 15 s and stale Presence
  sweeps at 30 s.

- v0.3.22: freeze real gateway-to-sim ingress and staged world-presence
  lifecycle — one bounded 256-command Engine owner mailbox serializes
  gateway Add/Remove/Move without a broad sim mutex; 102 is decoded,
  rate-limited and routed through the active Presence EntityID with exact
  retry/protocol mappings; enter stages the sim entity before 217 and
  activates Presence only after the physical 219 + CompleteEnterWorld
  barrier; existing WorldExit remains the mandatory flush-first barrier
  for leave/takeover. Split remaining T5b into T5b1 ingress/lifecycle and
  T5b2 AOI fanout/heartbeat.

- v0.3.21: freeze M4 ephemeral presence/AOI core — gateway-owned
  active-presence epochs, exact 3-cell/49-cell base subscriptions,
  reverse subscriber index, session-local monotonic non-reused
  NetEntityIDs, visibility lifecycle/stale-handle protection,
  per-character active-presence token buckets, and monotonic heartbeat
  state; split M4-T5 into core T5a and runtime integration T5b.

- v0.3.20: freeze saver persistence composition — Store-independent
  T4a jobs bind through internal/persist to existing character/item/bank CAS
  operations; Store stale errors become saver stale while retaining the Store
  cause, saver stale forces T3c materialized-PG reload, saver lag is the exact
  low-cardinality snapshot-age histogram, and real PG crash/ambiguous-commit/
  shutdown proofs close T4b.

- v0.3.19: freeze snapshot-saver semantics — tracked persisted revisions,
  latest-wins immutable full snapshots, per-aggregate serialized CAS writes,
  periodic 60 s scheduling, critical write-through ordering, stale-CAS
  reconciliation blocking, and context-bounded shutdown flush; split M4-T4
  into saver core T4a and PG/observability/crash proof T4b.

- v0.3.18: freeze post-commit reconciliation — successful durable
  transactions fence every affected in-memory aggregate before notification
  delivery; sequential commit notices advance persisted revisions, while
  dropped/failed/gapped notices require a staged full materialized-PG reload
  before the next mutation. Ledger replay remains forbidden.

- v0.3.17: freeze cross-cell operation infrastructure — opaque
  Snowflake-style OpIDs, explicit owner routing, same-ID retry semantics,
  receiver apply-once ordering, bounded recent-op cache, handoff-preserved
  dedupe state, and synthetic aggregate proof; no real gameplay or PG.

- v0.3.16: freeze M4 cell handoff semantics — {cell,generation}
  ownership epochs, generation-1 initial ownership, canonical tick-start
  worklists guaranteeing at-most-once entity processing per tick, real
  collision-aware cross-cell movement transfer, explicit resident/migrating
  route states, preserved entity/history/control state, bounded migration
  MoveIntent routing, and queue-full-only retry semantics.

- v0.3.15: freeze M4 authoritative movement semantics — held-direction bit
  assignments and Godot-friendly yaw convention, normalized horizontal
  walk/run integration, persisted/latest coalesced movement controls,
  RFC1982 input sequencing and sample-tick sanity via the neutral serial32
  package, minimal point-query collision with deterministic substeps,
  run-gate/volume seams, 205-compatible sim movement results, and explicit
  M4-T2 vs M4-T5 transport/AOI ownership.

- v0.3.14: freeze deterministic M4 sim skeleton — fixed-step tick semantics
  (default 20 Hz with configured tick rate), no catch-up bursts, canonical
  cell/entity iteration, floor-correct XZ cell mapping, opaque internal
  EntityIDs, single-writer T1 ownership, explicit cross-cell handoff staging,
  and a two-second post-tick position-history ring.
- v0.3.13: clarify final M3 ACK/observability semantics — ACK epoch is
  atomically coupled to IN_WORLD lifecycle, normal write sequence allocation
  enforces max-unacked before assigning a seq, direct terminal frames remain
  outside the window, and frozen outbound metric names are typed as counters
  plus event-sampled histograms with bounded label sets.
- v0.3.12: freeze M3 outbound backpressure semantics — exact per-session
  queue budgets, critical/state lane behavior, physical-write-preserving
  SendFunc, non-blocking future-sim producers, terminal-control bypasses,
  post-world_ready cumulative ACK window, metric names, and split T5 into
  queue core T5a plus ACK/observability T5b.
- v0.3.11: freeze enter-world baseline semantics — atomic selected/in-world
  registry transitions, provisional-baseline rollback, exact world_ready
  barrier, full account-guard serialization, deterministic account-world
  discovery, and split M3-T4 into baseline T4a plus takeover/transport T4b.
- v0.3.10: freeze character CRUD semantics — character_op numeric values,
  NFC/name-policy handling, creation-content staging, transactional starter
  state, character-list level source, safe delete semantics, and split the
  oversized M3-T3 into persistence/domain T3a plus WS T3b; opcode 124 is
  owned wholly by T4.
- v0.3.9: freeze M3-T2 auth staging — jwx v4 baseline, immutable
  startup JWKS for M3 with rotation/cache hardening deferred to M11,
  race-safe account auto-provisioning, and exact token-expiry + 90 s
  reauth deadline semantics.
- v0.3.8: freeze M3 gateway wire semantics — runtime msg_version starts
  at 1, stable 202 error-code registry, coder/websocket v1.8.15 pin, and
  bounded WebSocket oversize handling via transport status 1009.
- v0.3.7: freeze M2-T3c wire layouts — complete inventory_delta
  entry v1, explicit inventory removal via 206 handle invalidation, and
  length-prefix chunk_fragment bytes so msg_version trailing extensions
  remain possible.
- v0.3.6: leftover consistency — INT proto FKs in §8 summary (incl.
  numeric `kills` mob FKs, `vendor_id → mob_protos`), display-name
  pointer fixed, plan header sync.
- v0.3.5: catalog coherence — migration-safe order note (catalogs before
  dependents), INTEGER 1..65535 stable IDs (never SMALLINT), numeric
  mob/vendor IDs + `entityEntry.proto`, exact seed version semantics,
  in-memory catalog registry rule.
- v0.3.4: planning blocker fix — §8.2 prototype catalog tables (seed
  upsert target; SMALLINT proto FKs), display-name rules decided (§9,
  §13.3 closed).
- v0.3.3: spec-cleanup freeze — real SQL CHECK syntax (`IS [NOT] NULL`,
  `num_nonnulls()`), account lifecycle guard + takeover ordering (§6.1),
  cell-owner non-blocking rule (§7.1), ledger-commit wording + revision-
  as-persisted-generation (§8.1). Architecture phase closed after this.
- v0.3.2: correctness pass — chunks to reliable lane + `world_ready`
  barrier (§7.1, §6.1), CAS-only aggregate revisions (§8.1, D7), XYZ +
  self-containment CHECKs (§8), post-commit reload rule + bounded opID
  dedupe (§5.1), `inputSeq` arithmetic + `205` zero rule + fixed-`u32`
  `105 use` (§6.3), serialized `enter_world` arbitration (§6.1).
- v0.3.1: correctness pass — reconciliation via `inputSeq`/`yaw`/
  `lastProcessedInputSeq` (§6.3, §13.2), aggregate revisions (§8.1, D7),
  cross-cell `DamageIntent`/`opID`/idempotency (§5.1), item-location
  per-kind CHECKs + container/vault fields, entry-length framing + 8 KiB
  JWT bound + chunk opcodes (§6), per-opcode lifecycle permissions +
  `leave_world` + `world_ready` boundary (§6.1), NetID no-reuse +
  namespaces, OIDC state/nonce staging + refresh storage (§11),
  Ping/Pong heartbeat + queue lanes (§7), one-`IN_WORLD`-per-account lock
  (§6.1, §13.3), partial-index DDL wording.
- v0.3: review hardening — session lifecycle + char CRUD (§6.1), exact wire
  layouts/ACK/resync/NetEntityID (§6), persistence ordering + revision guard
  (D7, §8.1), cell handoff invariants (§5.1), backpressure (§7.1), schema
  tightening (positions, item locations, slots, names, owners), auth
  hardening (§11), ops split + PG-outage + shutdown (§10).
- v0.2: drop Redis; sessions/presence/rate-limits in memory; PG-only stack.
- v0.1: initial spec (seamless + embedded interiors, WebSocket, single
  process, snapshot + write-through, PG 18 + Redis 8).
