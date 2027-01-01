# Voxilian Unreal implementation plan

Use the [roadmap](unreal-roadmap.md) for phase and milestone checkboxes.
Start each task from current `main`. Open a separate pull request for
each task ID and include the ID in the title. Check CI and wait for
the automatic Codex review.
If Codex reports a problem, fix it, test and push the change, then comment
`@codex review` on the PR. Repeat until the latest revision has a clean
review and passes CI. Merge that revision into `main` before starting
the next task. Record the evidence beside the task, then repeat the
milestone demo before checking it on the roadmap.
Reopen a check if it regresses.

## The reference walk

Use the [North Gate draft](../worldbuilding/north_gate.json) over classic
terrain. It began as a copy of [Saltwind](../worldbuilding/saltwind.json).
Coordinates below are **X, Z in metres**. Start in the centre
of each square. North decreases Z. Use the [editor coordinate convention](world-editor.md#read-and-edit-the-plan)
in every capture, movement fixture and import.

| Stop | Square | What to do and observe |
|---|---|---|
| A · North gate | `(0, -26)` | Face north. The forest track continues ahead and the shelter is on the right. |
| B · Forecourt | `(0, -31)` | Turn east. Cross the cobbles and limestone threshold between the two timber posts. |
| C · Forest waystation | `(7, -31)` | Stand on planks under the roof. Look past the bench through the opening in the back wall. |
| D · Bench | `(9, -31)` | Try to walk east into `(10, -31)`. The bench blocks the step. Turn west and retrace the route to A. |

At commit `8680b18` the local draft has a bench where the published
classic world has open ground. The stop at D tests **draft** collision.
Use the published atlas for live v1 play. A successful export only creates
a file for review. World changes follow [the shared contract](backend-spec.md#41-shared-world-contract-m10-t1).

### Proposed review conditions

Use the [100 × 100 m art area](north-gate.md#site-plan) around the route,
`X = [-50, 50)`, `Z = [-96, 4)`. Keep the walk flat at Y = 0 for v1.
Use the same eye height, field of view, direction, time of day and
exposure for each before/after pair. Include a slow turn and a walk
in addition to stills. Label concept art, editor captures and game captures.

Target Linux x86-64 only for the first build. Use 1920 × 1080 at 100%
render scale with VSync and frame generation off. Aim for 60 FPS on
Epic on the reference PC and 30 FPS on Low with 6 GB VRAM and 16 GB RAM.
Record a cold start separately, then time three warm 60-second runs of
the route in a standalone build. Check the [frame-time and memory limits
for each profile](unreal-budgets.md#test-machines). Record CPU and GPU
times, peak RAM and VRAM and the worst hitch using the
[measurement procedure](unreal-budgets.md#standalone-acceptance).
The [Godot measurements](client-playtest.md#performance-budget) cover a
different renderer.

For each review, record the client and world revisions, UE patch, build
type, machine, driver, quality settings, seed, route, capture or test log,
observed result and any unresolved failures. Leave raw traces outside Git.

## Phase 0 · Edit and test a draft

### U0 World Builder

**Existing baseline.** The [project](../unreal/Voxilian.uproject) has an
editor module and a [runtime entry point](../unreal/Source/Voxilian/Voxilian.cpp).
U2 replaces the original engine entry map with [North Gate](../unreal/Config/DefaultEngine.ini).

- [x] **U0-T1** Edit, undo, recover and save a draft in UE 5.9.0. Refuse
  conflicting saves and keep the voxel preview out of saved levels.
  ([Draft and Scene tests](../unreal/Source/VoxilianEditor/Private/AtlasTests.cpp))
- [x] **U0-T2** Compile the draft against the Go world loader. Compare
  the base preview to the server chunks and reject a blocked spawn,
  sealed town or invalid portal. ([Go checks](../backend/voxilian/tools/worldbuild/main_test.go))
- [x] **U0-T3** Load a classic snapshot in the Godot test client and
  check movement and portal destinations offline.
  ([Walkthrough verification](../tools/world_preview.gd))
- [x] **U0-T4** Preview the optional 1K materials and try generated
  relief below the manual Sculpt layer. ([Material setup](world-editor.md#optional-pbr-preview)
  and [Landscape capture](media/world-landscape.webp))

**Demo.** On 29 December 2026 the following checks passed on Linux at
`8680b18`. The walkthrough loaded 576 cells, six pins and three portals.
All five Unreal automation tests and 128 Godot client tests passed.

```sh
bash tools/world_editor.sh test
bash .github/scripts/client_test.sh
python3 tools/client_catalog.py --check
```

For a visual check, open [World Builder](world-editor.md#start-on-linux),
choose **Forest waystation** and use **Walk in Godot**. The editor
preview has no gameplay collision. The offline walker uses server voxels.

## Phase 1 · Make one place convincing

### U1 Frame the reference walk

**Needs U0.** Establish the comparison before changing the scene.

- [x] **U1-T1** Use **New or save a copy…** to create `north_gate.json`
  from Saltwind. Save the level as `/Game/Maps/NorthGate`. Reopen both,
  run `bash tools/world_editor.sh check worldbuilding/north_gate.json`
  and confirm the starter map and original draft are unchanged.
  ([Working copies and verification](north-gate.md#working-copies))
- [x] **U1-T2** Mark the art area, approach, bench, post footprints and
  clear track on the plan. Walk A–D and back in Godot. Record the
  blocked square and one open square on either side of the entrance.
  ([Site plan](north-gate.md#site-plan) and [round trip](north-gate.md#godot-round-trip))
- [x] **U1-T3** Save Unreal camera bookmarks at A, B and C plus a
  reverse view from D. Record the transforms, field of view and exposure.
  Capture the blockout and agree which details of the [concept](unreal-roadmap.md#what-the-first-scene-should-look-like)
  to keep. Preserve the draft opening and walkable floor.
  ([Camera settings and blockout captures](north-gate.md#editor-bookmarks))
- [x] **U1-T4** Confirm the reference PC, intended minimum hardware,
  target platforms, frame-time and memory budgets. Decide which source
  assets to version and which to regenerate before adding large binaries.
  ([Test targets and asset decisions](unreal-budgets.md))

**Demo.** A collaborator opens the copy, matches the four views and
finds the same blocked step without relying on the author's editor layout.
On 29 December 2026 a [clean project copy](north-gate.md#blockout-captures)
on the reference PC reproduced all four transforms and the blocked step
at (10, −31). This check used a fresh editor layout on the same machine.

### U2 Walk the draft in Unreal

**Needs U1.** Build a playable greybox before committing to detailed art.

- [x] **U2-T1** Turn a checked [classic snapshot](../backend/voxilian/tools/worldbuild/playtest.go)
  into versioned runtime data for the test map. Include the draft identity,
  bounds and material IDs. Reject missing, stale or incompatible data.
  ([Runtime file contract and tests](north-gate.md#runtime-snapshot))
- [x] **U2-T2** Load a playable map, a first-person pawn and a safe start
  in the runtime module. Support walking, running, looking, releasing
  the pointer and resetting to A. Verify Play in Editor and standalone startup.
  ([Controls, game capture and startup checks](north-gate.md#play-in-unreal))
- [x] **U2-T3** Implement v1 movement from [§5.3](backend-spec.md#53-authoritative-movement-semantics-frozen-v0315).
  Compare fixed inputs against [Godot movement](../world/movement.gd)
  and Go for diagonals, negative coordinates, a blocked step and a cell edge.
  Keep the artistic mesh and camera clear of the player's path.
  ([Cross-client movement checks](north-gate.md#movement-checks))
- [x] **U2-T4** Package a development build with the test map, runtime
  geometry and data. Launch outside the checkout with UE Editor, Go
  tools, Godot and the backend closed. Capture the route and base timings.
  ([Packaged captures](north-gate.md#packaged-captures) and
  [Linux results](unreal-budgets.md#linux-greybox-baseline))

**Demo.** Walk A–D and back in the packaged greybox. The bench stops
the player, the roof permits passage and no editor preview actor is required.

On 29 December 2026 the copied Linux build completed the round trip
using keyboard and mouse with the checkout and engine hidden. The same
build passed its startup test and ten scripted laps per preset on the
reference PC. The minimum hardware test remains open.

### U3 Build the Saltwind materials

**Needs U1. Can run alongside U2.**

- [x] **U3-T1** Build a reference board for shell limestone, weathered
  oak, slate, oxidized copper, cobbles, soil and moss. Record real tile
  dimensions, source, author, permitted use, source files and import settings.
  Keep prompts and references for generated work.
  ([Material board](saltwind-materials.md) and [pinned sources](../unreal/Tools/saltwind_sources.json))
- [x] **U3-T2** Compare a scan with a ChatGPT Images sample on the same
  wall. Check a 3 × 3 repeat, grazing light and a close pan for seams,
  repeated landmarks, baked shadows and inconsistent scale. Keep useful
  motifs as decals or masks if the full tile fails.
  ([UE wall captures, edge measurements and shell mask](saltwind-wall.md))
- [x] **U3-T3** Author aligned base colour, DirectX normal and packed
  occlusion, roughness and metallic maps. Verify colour space, channel
  order, dry versus wet response and normal direction on the same mesh.
  Model details that must change the silhouette.
  ([Moving light test, seven finishes and measurements](saltwind-surface-test.md))
- [x] **U3-T4** Compare 1K, 2K and 4K sources at the nearest gameplay
  distance. Record the visible gain and texture memory cost. Keep approved
  assets in project-owned content outside the ignored [preview cache](../unreal/.gitignore).
  ([Distance crops, memory and rebuild](saltwind-resolution.md))

**Demo.** Rotate the light over the wall, beam and roof. The surface
detail responds to the light and the joints stay continuous across tiles.
Rebuild the material set on a clean checkout and compare the same shots.

On 30 December 2026 the [moving light test](saltwind-surface-test.md)
covered wall, beam, roof and wet paving. The selected set uses 66.71 MiB
with all mips resident. The checked-in packages and a clean source rebuild
matched in ten distance shots and eight assembly views on the reference PC.

### U4 Finish the waystation

**Needs U2 and U3.** This is the first visual sign-off.

- [x] **U4-T1** Model reusable posts, braces, footings, the wall opening,
  bench, slate roof edge and copper ridge in Blender or Unreal. Check
  metre scale, pivots, bevels, UVs and silhouettes against the blockout.
  ([Kit dimensions, captures and checks](waystation-kit.md))
- [x] **U4-T2** Place the meshes over the draft. Inspect the route with
  the atlas visible, then hide it. Remove apparent obstacles on open
  squares, invisible blockers and gaps under posts or at the threshold.
  ([Atlas pairs and placement checks](north-gate-placement.md))
- [x] **U4-T3** Build the surrounding knoll, hollow, road edge and forest.
  Blend wheel tracks, grit, leaf litter and ferns into the ground. Keep
  elevated scenery off the v1 walk and protect the sightline from A.
  ([Forest views, route checks and sources](north-gate-forest.md))
- [x] **U4-T4** Light the shelter after rain. Check Lumen bounce under
  the roof, contact shadows, dry boards and broken reflections on the road.
  Compare against an overcast preset and inspect the scene while turning.
  ([Two skies, captures and controls](north-gate-light.md))
- [x] **U4-T5** Capture A–D in the standalone build, repeat U2's movement
  tests and profile the same walk. Review the before/after pairs together.
  Log and fix visible clipping, flicker, obvious tiling and lost landmarks.
  ([Game captures, corrections and frame times](north-gate-review.md))

**Demo.** An unfamiliar player can see the entrance from the gate, find
the bench and walk back without markers. Review the real-time recording
and the frame-time change from the greybox before expanding the kit.

**Result.** The [visual review and first visit](north-gate-review.md#u4-review)
passed on 30 December 2026. A player new to the route saw the entrance,
found the wooden bench and walked back without help. The
[market follow-up](north-gate-review.md#market-follow-up) covers missing
corner supports and dark interiors in town.

## Phase 2 · Repeat the look at game speed

### U5 Reuse the kit along the road

**Needs U4.** Test the cost of making a second place.

- [x] **U5-T1** Turn the approved meshes, material instances and decals
  into a kit with snapping points, dimensions and example assemblies.
  Build a different roadside feature from the same parts and record
  which new pieces it needed. [Forest rest and kit joints](roadside-kit.md).
- [x] **U5-T2** Give placed art stable IDs that survive a rename or
  reorder. Record the last draft revision applied. Move a footprint,
  regenerate and report conflicts with hand-placed props. Repeating
  an unchanged import must create no duplicate actors.
  [Move the forest rest](roadside-import.md).
- [x] **U5-T3** Scatter trees, shrubs, grass and rocks with seeded placement
  and exclusion areas for roads, spawns, interaction points and portals.
  Preserve hand edits and reproduce the same layout after a reload.
  [Replant the forest](roadside-forest.md).
- [x] **U5-T4** Compare Nanite, conventional mesh LODs and instancing
  on representative assets. Inspect silhouettes, masked foliage, shadows
  and frame cost in motion. Choose per asset class from the captures.
  [Compare the forest walk](roadside-geometry.md).

**Demo.** Walk north from B toward **Far ridge**. Rebuild the area twice.
The road stays open, the second assembly is recognizable and manual
sculpting and prop placement survive both rebuilds.

**Result.** Both [rebuilds](roadside-geometry.md#rebuild-check) kept the
sculpted ground and the hand-placed trestle. The route reaches the bench
from the south, exits to the north and returns from the fork to A.
The [timed walk](roadside-geometry.md#frame-cost-in-motion) covers the
full round trip on the reference PC.

### U6 Change weather within budget

**Needs U5.** Establish the cost of the repeatable outdoor scene.

- [x] **U6-T1** Add controllable time, sky, fog and exposure presets.
  Replay the same dawn, midday and night passes. Check the doorway,
  path and silhouettes during transitions and from inside the shelter.
  [Compare the light at both shelters and at the fork](north-gate-time.md).
- [x] **U6-T2** Drive rain, wind, puddles, wetness and drying from one
  weather state. Mask the roof correctly. Record a dry to wet to dry cycle
  with no rain inside, abrupt material changes or synchronized tree motion.
  [Watch the ruts fill and drain and check both roof lines](north-gate-weather.md).
- [x] **U6-T3** Profile a packaged build using the [review conditions](#proposed-review-conditions).
  Isolate the costs of shadows, global illumination, foliage, texture
  streaming and rain. Record cold shader or loading hitches separately.
  [Compare 43 launches and the two first-use stalls](north-gate-profile.md).
- [x] **U6-T4** Build quality presets for the agreed hardware. Repeat the
  worst pass under each preset after tuning. Keep navigation, interactions
  and collision unchanged and publish the measurements with the captures.
  [Compare the two presets and run the test kit](north-gate-quality.md).

**Demo.** Repeat A–D and the forest extension in daylight and night rain.
Pass the agreed budgets on each target machine without obscuring the road.

**Demo pending.** Both presets were tested on the RTX 5080. Repeat
[the six Low trips and the visibility check](north-gate-quality.md#run-the-kit-on-a-second-pc)
on a physical Linux PC with 6 GB VRAM and 16 GB RAM before closing U6.

## Phase 3 · Play the same world in both clients

### U7 Replay a Saltwind arrival

**Needs U2. Can start during the art pass.** Use the shipped v1 fixtures.

- [x] **U7-T1** Decode the [protocol fixtures](../testdata/protocol/README.md)
  in an Unreal automation test. Separate fixture headers from live versions.
  Reject malformed lengths and unsupported worlds before spawning actors.
  ([Reader checks](../testdata/protocol/README.md#check-the-readers) cover
  50 examples, 1,173 truncations and all 303 runtime frames on Linux.)
- [x] **U7-T2** Compare the [chunk, portal and procedural vectors](../testdata/world/)
  across Go, Godot and Unreal, including signed coordinates and all seed
  bits. Test classic chunk decoding and procedural generation separately.
  ([World checks](../testdata/world/README.md) include all 88 examples,
  both test gates and the solid outer edge of the published atlas.)
- [x] **U7-T3** Feed the [recorded arrival](../testdata/replay/README.md)
  into the runtime session. Stage cells and actors until world ready,
  then display the player, fletcher, visitor and private inventory.
  ([Play in Unreal](../testdata/replay/README.md#play-in-unreal) from
  source or the independent Linux build, with optional single steps.)
- [x] **U7-T4** Interrupt before readiness and restart. Compare the order
  of introductions, movement, removals and final inventory with Godot.
  Detect any stale actor, duplicate item or leftover cell.
  ([Recovery checks](../testdata/replay/README.md#compare-the-two-clients)
  cover all 49 loading ticks and compare 452 observations.)

**Demo.** With no network, play the same trace in both clients. Interrupt
once, finish once and compare the final state. The local waystation draft
must stay out of this replay.

**Result.** With networking disabled, the Linux clients interrupted and
restarted the recorded arrival. Both ended with Mira, the fletcher, one
mace and 500 coins. The visitor left at tick 4344. The launchers still
open their own copies of the public recording.

### U8 Meet across clients

**Needs U7.** Use a disposable development world and different test accounts.

- [x] **U8-T1** Integrate browser sign-in, character creation, selection,
  re-authentication and sign-out. Reuse the [desktop helper](../auth/helper/)
  where practical. Check cancellation, expired sessions and sanitized errors.
  ([Online play](unreal-online.md) includes the Linux launcher, two
  starting profiles and session checks.)
- [x] **U8-T2** Send movement intent to Go. Predict and reconcile motion
  in UE. Test turns, a blocked run, lost connectivity and reconnect,
  recording corrections separately from intentional portal transfers.
  ([Movement checks](unreal-movement.md) include a blocked sprint, a new
  connection and the counters on a westbound crossing.)
- [x] **U8-T3** Run the [two-player fletcher route](client-roadmap.md#the-first-online-playtest)
  with one client of each type. Verify identities, chat, purchase,
  unchanged bystander inventory and the buyer's state after signing back in.
  ([Market visit](unreal-market.md) covers both buyers on the classic
  test world, including the other player's view during reconnection.)
- [x] **U8-T4** Stream classic and procedural terrain through the
  [west gate journey](world-streaming.md#websocket-journey). Keep one session
  through the return, retire distant actors and preserve control under delay.
  ([West gate](unreal-west-gate.md) covers the two-player crossings,
  delayed terrain and both buyers on each server.)

**Demo.** Swap which client buys and repeat both world modes. Each player
sees the other exactly once and only the server-confirmed purchase persists.

**Result.** Each client bought one lot on each world in separate runs.
Only the buyer returned with 20 arrows and 300 coins. Both players
crossed into the Western Vaults and back without reconnecting. Neither
client showed duplicate travelers.

### U9 Walk the same hill

**Needs U6 and U8 for sign-off.** Start the contract review after U2.
This is the boundary between visual terrain and gameplay elevation.

- [ ] **U9-T1** Specify a new world version in the [backend specification](backend-spec.md)
  before changing shipped mappings. Decide the ground representation,
  quantization, slopes, step limits, headroom, bridges, caves, water,
  line of sight and safe landings. Document compatibility and rollback.
- [ ] **U9-T2** Define one deterministic source for walkable heights.
  Prototype the **West knoll** and **Rain hollow** from draft pins.
  Resolve how manual sculpt edits enter a reviewed export or remain
  decorative. Reject a visual mesh that obstructs the approved path.
- [ ] **U9-T3** Implement authoritative Go ground sampling and movement
  on an isolated test world. Exercise positive and negative heights,
  cell seams, a legal climb, a rejected step and a portal exit.
  Validate saved positions, spawns, encounters and travel routes.
- [ ] **U9-T4** Implement the same movement in Godot and UE. Feed identical
  inputs and terrain fixtures through all three implementations. Compare
  positions and rejection reasons at each tick within the specified precision.
- [ ] **U9-T5** Version the manifest, generator, fixtures and client
  digests together. Test mismatched versions, staged migration of a
  disposable save and a return to the last compatible build and data.
  Retain v1 regression fixtures.
- [ ] **U9-T6** Review the [exported waystation layer](world-editor.md#walk-check-and-export)
  and include it in the new test atlas. Verify A–D and the protected
  routes in classic and procedural play with both clients. Repeat the
  v1 control run to confirm the bench is still absent there.

**Demo.** Both clients follow the same player up the knoll and down into
the hollow in the test world. The server rejects the same steep step,
and reconnect and portal travel land on valid ground. Review the world
release separately before publishing anything.

### U10 Play a complete character

**Needs U8 to start and U9 for sign-off.** Repeat the final pass on the
reviewed world with the waystation.

- [ ] **U10-T1** Bring over the first-person view, remote players and
  creatures, animation, equipment, targeting, interaction range and
  readable feedback for movement, hits, recovery and spell effects.
- [ ] **U10-T2** Implement inventory, equipment, resting, abilities,
  map, guide, chat and nearby interactions. Check UI scaling, remapping,
  audio levels, reduced motion and keyboard alternatives against the
  [player guide](client-guide.md).
- [ ] **U10-T3** Repeat [the hunt](client-implementation-plan.md#c6-survive-a-hunt)
  with melee, casting, a drop, death, recovery and a return home.
  Check authoritative results and make rejected actions visible.
- [ ] **U10-T4** Repeat [trade and training](client-implementation-plan.md#c7-trade-and-train)
  with a Godot partner. Change a trade offer, verify both accept the
  revised terms and verify stored items and learned abilities after login.
- [ ] **U10-T5** Compare the remaining player-guide actions against the
  UE build. Resolve each gap or record an explicit scope decision before
  claiming parity. Keep the existing Godot playtests runnable.

**Demo.** Start with a new UE character and finish a hunt and a trade.
Leave, then sign in as that character in Godot. Compare inventory,
progression and location to the server-confirmed state.

## Phase 4 · Extend the art and deliver the game

### U11 Build the mainland

**Needs U6 and U9.** Review each region before applying its kit elsewhere.

- [ ] **U11-T1** Finish Saltwind from the plaza to the north and west
  gates. Test the fletcher, shrine, bank, road signs and entrances from
  eye level and with several players in view.
- [ ] **U11-T2** Give Pinewatch and High Haven distinct architecture,
  vegetation and skyline silhouettes. Record the approach and departure
  for each. Check navigation without map markers.
- [ ] **U11-T3** Finish Bellmarsh, Reedcross and Outer Isle. Test water
  edges, approaches, all travel sites and mana nodes against the
  [authored atlas](../backend/voxilian/seed/world/atlas.toml).
- [ ] **U11-T4** Stream the visual regions independently of server cell
  ownership. Test long sightlines, rapid turns, re-entry and procedural
  seeds. Check for holes, duplicate props, misleading paths and memory
  growth. Repeat the U6 measurements on the busiest route.

**Demo.** Travel between all six sites in both modes. Log one set of
captures, navigation results and performance measurements per region.

### U12 Connect the districts

**Needs U10 and U11.**

- [ ] **U12-T1** Build the Western Vaults from an interior kit. Check
  roof occlusion, door openings, combat readability, enemy silhouettes
  and light leaks while traversing the actual encounter rooms.
- [ ] **U12-T2** Give the Underworld its own landmarks and lighting.
  Verify the death spawn, recovery path and return trigger with a player
  who has never seen the district.
- [ ] **U12-T3** Test both crossings and death with mixed clients and
  delayed streaming. Verify that old geometry, lights, sound and actors
  disappear. Record time to control and worst frame on each transfer.

**Demo.** Start in Saltwind, return from the Vaults, die outside town
and come home from the Underworld. Verify both world modes, one live
session per run and the expected character state after reconnect.

### U13 Hand over a packaged client

**Needs U12.** Verify the exact engine patch, platform and world version
for each candidate. Repeat the checks when upgrading beyond UE 5.9.0.

- [ ] **U13-T1** Build from a clean checkout for each agreed desktop
  target. Include production art, the correct map, sign-in support and
  the matching world data. Check asset provenance and package contents.
  Exclude credentials, editor tools, development drafts and preview caches.
- [ ] **U13-T2** Automate the editor, Go, Godot, UE runtime, replay,
  movement and package smoke checks. Verify that an incompatible world
  fails clearly and a missing production material blocks the build.
- [ ] **U13-T3** Start outside the checkout on the target hardware.
  Repeat the route, multiplayer, worst-case weather and transfer tests.
  Compare measurements with U6 and document supported graphics presets.
- [ ] **U13-T4** Give a clean install to an independent tester. Observe
  first login, the waystation walk in the reviewed world, interaction,
  travel and reconnect without coaching. Reproduce and resolve blockers.
- [ ] **U13-T5** Record the candidate revision, package checksums,
  known limitations and rollback drill. Review the [server release checks](implementation-plan.md)
  independently. Keep the [Godot release check](client-playtest.md#independent-release-check)
  separate from UE sign-off.

**Demo.** A second machine can install, play and recover the last
compatible version using the recorded instructions. A distribution
decision follows review of the evidence.
