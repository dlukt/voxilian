# Voxilian client implementation plan

The [roadmap](client-roadmap.md) is implemented through the Linux and Windows exports.
[Playtest evidence](client-playtest.md) covers the automated routes. The
remaining checkbox is independent first-time testing on another machine.
The [backend plan](implementation-plan.md) tracks server work separately.

## Starting point

The root [project.godot](../project.godot) targets Godot 4.8 with GL
Compatibility, Jolt and canvas stretching. The root is `res://`.
Start [app/main.tscn](../app/main.tscn) with F5. See the
[player guide](client-guide.md) for offline and online controls.
Run these checks from the repository root.

```sh
godot --version
godot --headless --path . --script res://testdata/world/contract.gd
godot --headless --path . --fixed-fps 60 --script res://tests/run.gd
```

Expect the manifest, portal, chunk and 88 generated terrain vectors to
pass, followed by a client summary with zero failures. Fixed FPS lets
the replay tests advance without waiting for wall time. The
[CI script](../.github/scripts/client_test.sh) also imports resources
and boots the main scene. Check rendering and mouse capture in a window.

## How the pieces fit

A scene is a tree of Godot nodes saved together. The main scene stays alive
when the player switches between scenes and menus. To follow one frame, start in
[replay.gd](../net/replay.gd). It feeds the [session](../net/session.gd),
which decodes the frame and updates the [world](../world/state.gd).
[main.gd](../app/main.gd) presents that world only after message 219.

| Folder | One responsibility |
|---|---|
| `app/` | Own the session and switch between login, character selection, loading and play. |
| `net/` | Convert bytes to messages and back. Feed the same messages from a script or a socket. |
| `auth/` | Handle browser login, token renewal and sign-out. |
| `world/` | Hold character, entity, terrain and inventory data independently of scenes. |
| `view/` and `ui/` | Draw that state and turn player actions into requests. |
| `tests/` | Run repeatable client checks using the existing root `testdata/` fixtures. |

For example, pressing **Buy** sends a request. Only an inventory update
changes the coin count. Closing the shop removes its controls without
destroying the socket or the inventory. Test that flow without rendering.

Section numbers below refer to the [backend specification](backend-spec.md).
Use the [Go codecs](../backend/voxilian/internal/proto/) and shared
fixtures to check actual bytes. If a required field is missing, capture
the smallest failing exchange and flag the gap before changing the contract.

## C1 Walk on one chunk

**First scene.** T1 records the starter exercise. T3 replaced its two
boxes with the real practice chunk. The current scene uses Ground and
Actors under World and an instanced [HUD](../ui/hud.tscn). Godot's
[nodes and scenes guide](https://docs.godotengine.org/en/4.8/getting_started/step_by_step/nodes_and_scenes.html#setting-the-main-scene)
explains the main scene setting.

- [x] **C1-T1** Open the root project in Godot 4.8. Save `app/main.tscn`
  with a `Node` root and set it as the main scene. Add these children.

  ```text
  Main (Node)
  ├── World (Node3D)
  │   ├── Floor (MeshInstance3D)
  │   ├── Marker (MeshInstance3D)
  │   ├── Sun (DirectionalLight3D)
  │   └── Player (Node3D)
  │       └── Eyes (Camera3D)
  └── HUD (CanvasLayer)
      └── Crosshair (Label)
  ```

  1. Give Floor and Marker separate [BoxMesh resources](https://docs.godotengine.org/en/4.8/getting_started/first_3d_game/01.game_setup.html).
     Size the floor to `(12, 1, 12)` at `(0, -0.5, 0)`. Place a bright
     unit cube at `(0, 0.5, -4)` for the marker.
  2. Leave Player at the origin. Put Eyes at `(0, 1.6, 0)` and set
     its X rotation to −15°. Set Sun's X rotation to −45°.
  3. Give Crosshair the text `+`, full-rect anchors and centered text
     on both axes. Press F5. The crosshair should point at the cube
     and stay centered when you resize the window.

- [x] **C1-T2** Add a headless test runner at `tests/run.gd` that exits
  nonzero on failure. Load [world.toml](../backend/voxilian/world.toml)
  and decode [chunk_v1.hex](../testdata/world/chunk_v1.hex) per §4.1.
  Check exactly 4,096 materials, the negative cell offset in
  [contract.gd](../testdata/world/contract.gd), bad runs and trailing data.
- [x] **C1-T3** Replace the boxes with a mesh of exposed voxel faces,
  batched by chunk. Use one metre per block, Y up, floor at −1 and feet
  at 0. Move Player to the demo start below. Check the grass floor,
  two adjacent planks and lone timber block.
  Give water, portals and solid walls distinct materials as the set grows.
- [x] **C1-T4** Bind named actions for WASD, run, mouse look and Escape.
  Separate yaw from local camera pitch. At 20 fixed steps per second,
  normalize diagonals, cancel opposing keys and sample solids at most
  0.25 m apart (§5.3). Test walk, run, stop and focus loss. Keep this
  preview local and reuse its movement function for C4 prediction.
- [x] **C1-T5** Create a separate Godot 4.8 CI job. Run the existing
  world check and then `godot --headless --path . --script res://tests/run.gd`.
  Verify a broken assertion fails the job. Keep generated caches out of Git.

**Demo.** Press **1**. In cell `(-2, 3)`, chunk 3, start at
`(-44.5, 0, 116.5)` facing −Z. Hold W until the planks at Z = 112 stop
you. Hold A briefly, walk forward, then release the keys. The camera
should stop. Press R to reset. Escape releases the pointer.

## C2 Replay an arrival

**Needs C1.** Numbers such as 203 identify message types on the wire.
A golden fixture is a known packet with expected bytes.
An arrival needs several consistent packets in order. Build those test
sequences separately from the individual golden files.

- [x] **C2-T1** Implement bounded little-endian readers and writers over
  `PackedByteArray` (§6). One binary WebSocket message holds one frame,
  at most 65,536 bytes including the 12-byte header. Test UTF-8 byte
  lengths, signed millimetres, entry lengths, truncation, unknown trailing
  fields and wrapping 32-bit sequences. Keep server tick and wall time separate.
- [x] **C2-T2** Start with hello/welcome and character messages. For each
  new codec, decode and re-encode its [shared vector](../testdata/protocol/README.md)
  byte for byte. Skip underscore files. Use version 1 for live protocol
  and current message layouts. The fixture header uses message version 0.
  Check higher additive versions against the known prefix.
- [x] **C2-T3** Script a successful `124 enter_world` and `217` response.
  Stage cell snapshots (203), vendor listings (220) and four classic
  chunks (218) per cell. Validate the welcome descriptor and coverage.
  Only `219 world_ready` commits this initial view and permits gameplay.
  Test a disconnect and a 202 retry halfway through. Discard all staged data.
- [x] **C2-T4** Draw simple actors keyed by session-local handles. Handle 1
  is the player for this entry. Apply create, move and remove (204–206).
  Retire targets and dependent views on removal. Test the same handle
  number on a fresh entry. Keep catalog IDs separate from handles (§§4.6, 6).
- [x] **C2-T5** After 219, accept live updates interleaved with private
  stats (207/208), inventory (211) and learned abilities (208). Display
  HP, mana and vigor. Test an empty pack, multiple ability batches and
  replacement by an empty list (§§9.6, 9.7.6). Keep rendering independent
  of when the last private message arrives.

**Demo.** Press **2** and hold W during loading. Interrupt with **X**
before 219. No movement, actors or private data should appear. Release W
and press **R**. Watch the visitor cross the plaza and disappear while
the fletcher remains. Press **Tab** to see a mace, 500 coins, Blink and
Mace proficiency. Mana ends at 19 of 20. Repeat with R.

The [trace and regeneration guide](../testdata/replay/README.md) describe
the 303 frames. [Codec tests](../tests/codec_test.gd) cover all 50 numbered
fixtures, including the 24 first used for C2.

## C3 Enter Saltwind

**Needs C2.** Follow the [local setup](../backend/voxilian/README.md#local-development)
from `backend/voxilian/`. Start the dev profile, check `/readyz` and provision
two ordinary test users in the initially empty realm. Use classic mode first.
The [realm settings](../backend/voxilian/deploy/keycloak/README.md#client-settings)
and §§6.1–6.2, 11 define login and renewal.

- [x] **C3-T1** Drive the [WebSocketPeer](https://docs.godotengine.org/en/4.8/classes/class_websocketpeer.html)
  from the persistent app node. Poll through menus, loading and close.
  Use one ordered writer and separate send and receive sequences. Bound
  queues and drain packets independently of mesh work. Test binary frames,
  a slow renderer, timeout and a dropped connection against a local test peer.
- [x] **C3-T2** Open the system browser for `voxilian-game` using
  [authorization code with PKCE S256](https://www.rfc-editor.org/rfc/rfc8252.html).
  Bind a temporary IPv4 loopback port, generate fresh verifier, state and
  nonce, check state before exchange and reuse the exact redirect. Keep
  passwords in the browser and ship no client secret. Test cancellation,
  timeout, wrong state and closing the listener.
- [x] **C3-T3** Use a reviewed verifier for the [signed ID token](https://openid.net/specs/openid-connect-core-1_0.html#IDTokenValidation).
  Test trusted keys, issuer, client audience, expiry and nonce failures.
  Send only the access token in 100 to `ws://127.0.0.1:8080/ws` locally.
  Require HTTPS and WSS outside development. Keep credentials, callback
  URLs and token-bearing frames out of logs, fixtures and exports.
- [x] **C3-T4** On 200 request the two slots (121/216). Offer creation
  in an empty slot (122/217) with a name and a valid starter preset from
  the [service test](../backend/voxilian/internal/service/client_test.go).
  Refresh the list on success. Handle rejection and numeric 202 errors
  without parsing messages or losing the form.
- [x] **C3-T5** Enter via C2's path. Show progress and a recoverable error
  for an unsupported world. After 219 send cumulative 125 acknowledgments
  for the highest contiguous server sequence applied to the model. Flush
  frequently during play, even while meshing. Test stalled reads, sequence
  wrap and a clean new connection after a gap (§7.1.11).
- [x] **C3-T6** Refresh before expiry, rotate refresh credentials in the
  OS credential store and renew with 101/201. If storage is unavailable,
  keep credentials in memory for this run. Test sign-out, rejected renewal,
  expiry plus 90 seconds of grace and successful uninterrupted play past
  that deadline. Never persist plaintext credentials in `user://`.
- [x] **C3-T7** Stop movement, send 126 and then request a fresh list.
  Leave has no success packet. A 202 retry keeps the player in-world
  even if a list arrives, since 121 also works in play.
  Test both results, a timeout and a same-account takeover. On exit clear
  world state. On reconnect start new sequences, hello and full entry.
  Never replay pending actions or automatically compete with a takeover.

**Demo.** Create a character, see Saltwind and starter items, leave,
select the same character and enter again without duplicate actors.

## C4 Meet at the fletcher

**Needs C3.** Use two accounts. Keep server state, the predicted position
and the camera transform separate so smoothing never changes gameplay.

- [x] **C4-T1** Send held directions, run, yaw and a separate input
  sequence in 102 at most 10 times a second. Put the estimated server
  sample tick in the header. Test zero directions on release, focus loss
  and opening a menu. Confirm a turn while stationary. Never send positions.
- [x] **C4-T2** Predict at 20 Hz with C1 movement. Keep bounded input
  history. On own 205 compare the prediction at `lastProcessedInputSeq`
  with the authoritative position. Above 0.5 m error rewind and replay
  newer inputs (§6.3). Test coalesced inputs, denied running, a missing
  history sample and wraparound. Interpolate other actors between updates.
- [x] **C4-T3** Apply new 203 snapshots as the player crosses cells.
  Retain matching handles, retire departures on 206 and discard stale
  terrain. Test crossing X = 0 repeatedly and losing a selected target.
  Cancel pending mesh work when its cell or session is gone.
- [x] **C4-T4** Add proximity speech (117/209), plain text display and
  focus handling. Enforce the 512-byte UTF-8 limit and handle rate limits.
  Confirm typing WASD never moves the player and one line appears once
  per recipient. Use neutral labels where the wire supplies no player name.
- [x] **C4-T5** Pick a visible vendor with the crosshair. Resolve listing
  labels by vendor prototype and listing ID from a small presentation catalog
  checked against [seed data](../backend/voxilian/seed/). Show live 220
  price and lot size. Send 114 with the vendor handle and number of lots.
  Update inventory on 211/206 only. Test denial and disconnect during purchase.
- [x] **C4-T6** Run the [two-player test](client-roadmap.md#the-first-online-playtest).
  Record where players get stuck, time to first control, visible corrections
  and any reproducible server gaps. Decide which issues block a longer trip.

**Demo.** Repeat the purchase on a fresh buyer and verify the saved result.
Review the evidence here before committing to more backend work.

## C5 Cross the western gate

**Needs C4.** Use the [atlas](../backend/voxilian/seed/world/atlas.toml)
and §§4.1–4.6. Test each world mode with its own local database.

- [x] **C5-T1** Derive visible cells from the server position, radius and
  district. At 96 m this is a 7×7 neighborhood of 32 m cells before
  district filtering. Test negative coordinates, empty cells, late 218s,
  edges shared by two meshes and rapid reversals across the same boundary.
- [x] **C5-T2** Queue nearby meshes first, cap work per frame and release
  obsolete data. Confirm repeated trips settle at bounded queue, mesh
  and memory counts. Check for holes and stalls with a slow chunk stream.
- [x] **C5-T3** On a portal remap discard stale interpolation and redraw at
  the confirmed landing without losing held controls. Verify one connection,
  one 219 and the same player handle for the entire return trip.
- [x] **C5-T4** Implement procedural v1 from the shared layout and all
  64 seed bits. Compare the runtime generator against [all 88 vectors](../testdata/world/procedural.toml),
  including high-bit seeds. Feed the same mesher without waiting for 218.
  Fail clearly on unsupported versions and mismatched layout data.

**Demo.** Follow the [streaming journey](world-streaming.md) in both modes.
Check the westbound landing at X = −224 and the return at X = −80, with
no flash of the old district. Record client frame times separately from
the server's transport measurements.

## C6 Survive a hunt

**Needs C5.** Follow §§9.5–9.8. Start with one visible hostile and
one usable spell. Expand the same controls to the full catalog in C7.

- [x] **C6-T1** Show pack, slots and nested items. Equip or use (105),
  eat (116), rest (115) and toggle safety (119). Check the matching
  inventory and status updates, including denied actions.
- [x] **C6-T2** Add target selection, attack (103), cast (104) and skill
  or node use (105). Use 210 effects for hit, miss, interruption and
  casting feedback. Test an invalid target and an attack refused in town.
- [x] **Hold to attack** Keep attacking one creature while holding the
  interact or attack key. Pause outside weapon reach. Stop on release,
  target change, death, menu or focus loss. Verify the [live swing count](client-playtest.md#hold-to-attack).
- [x] **C6-T3** Implement pickup (106), drop (107) and put (108). Show
  corpses and dropped stacks separately. Test a new private handle after
  pickup, a bag with contents and two players reaching for the same drop.
- [x] **C6-T4** Show death (214) to observers. For the victim, reset
  prediction at the confirmed respawn (215), then send 120 on that
  connection. Test disconnect before acknowledgment and a fresh baseline.
  Walking through the Underworld exit is a separate action (§4.3).

**Demo.** Hunt outside the protected town, loot and reconnect. Verify
both recovery paths with disposable characters, including the direct
return home from a newbie-area death.

## C7 Trade and train

**Needs C6.** Complete the player-facing catalog and transactions.

- [x] **C7-T1** Expand character creation to appearance, six attributes
  (1–50 each, 200 total maximum) and offered abilities (45 points).
  Check name errors, duplicates, free grants, both slots and explicit
  confirmation before deletion (123). Refresh the list after changes.
- [x] **C7-T2** Cover every live spell school, skill, creature, item and
  service with a display mapping or documented fallback. Test missing
  IDs, learned percentages, suppression, light and viewer-specific
  appearances (§9.7). Reflect changes from the server, including HP growth.
- [x] **Fighter playtest** Label base HP and ability tiers separately.
  Show the equipped attack skills, private swing count, learned percentage
  gains and the points needed for a trainer lesson. Confirm
  [practice](client-playtest.md#weapon-practice) and
  [skill gains](client-playtest.md#fighter-playtest) survive re-entry.
- [x] **Weapon readiness** Show when each hit can improve a skill.
  Announce readiness once, keep the count full after a failed check
  and show the reset only after a confirmed gain.
- [x] **Combat log** Name the target of each hit or miss. Show remaining
  HP on incoming hits and [check the timing against the health bar](client-playtest.md#combat-log).
- [x] **Loot visibility** Keep the fight readable when several creatures
  fall in one place. Prefer the drop when it shares a hitbox with a carcass.
- [x] **C7-T3** Add vendor and trainer listings, trial prompts, banking
  and regional vaults. Route private service commands only over 117
  channel 0. Check 209 replies, fees, empty vaults and replaced handles.
- [x] **C7-T4** Add yell, emote and group chat (118 for group), gift
  consent and giving (109). Test refusal and group privacy. Keep service
  text and private replies out of public chat.
- [x] **C7-T5** Implement offer, counter, accept and cancel (110–113).
  Show read-only previews. Acknowledge the complete 212 revision via
  125 before countering or accepting. Clear both confirmations on change.
  Test cancellation, 213 completion and a disconnect near commit (§9.8.2).
- [x] **C7-T6** Run all 50 numbered protocol vectors in both directions
  through the codecs (100–127 and 200–221). Include operator packets
  127/221 in compatibility tests only. Detect missing coverage automatically.

**Demo.** Two players change terms, confirm a trade and reconnect with the
correct items. Verify a lesson and a vault withdrawal survive another login.

## C8 Hand someone a build

**Needs C7 for sign-off.** The [build script](../tools/build_client.sh)
stages only the runtime files and creates standalone Linux and Windows archives.
Follow the [build steps](../README.md#develop-and-verify) to recreate it.

- [x] **C8-T1** Turn the placeholder scene into a readable town. Use
  original materials, silhouettes, animation and sound cues. Make NPCs,
  threats, exits, pickups and interaction range clear without debug labels.
  Pair essential sounds and color changes with visible text or shapes.
- [x] **C8-T2** Add remapping, sensitivity, UI scaling, volume and reduced
  motion settings. Check focus, readable errors, a narrow window and a
  high-DPI screen. Save preferences independently of account information.
  Include right-drag, an arrow-key fallback and a Windows launcher
  that also supports locked free look using absolute pointer positions.
  Show the rest key, recovery limit and shrine bonus below vigor.
- [x] **C8-T3** Select a minimum test machine. Record target frame time,
  memory, entry time and network conditions before measuring. Capture
  median and p95 frame time, peak memory, terrain bytes, corrections and
  time to control on the C4 and C5 routes in both world modes. Retest
  any missed target after profiling.
- [x] **C8-T4** Export with matching 4.8 templates. Verify the package
  contains the runtime world manifest, required atlas layers, generator
  data and presentation catalog. Exclude server code, reference assets,
  tests, credentials and debug entry points. Run outside the checkout.
- [x] **C8-T5a** Extract the archive outside the checkout into a fresh user
  profile. Exercise browser login, focus loss, disconnection during entry,
  reconnect during play, renewal past 390 seconds and sign-out. Record the
  [test environment and results](client-playtest.md).
- [ ] **C8-T5b** Have a new tester install the build on a clean machine,
  repeat C4 without coaching and check renewal, focus changes, reconnect
  and sign-out. Record issues with sanitized logs and retest any fixes.

**Demo.** Hand over a reproducible build with controls, the test route
and known issues. Keep backend capacity, recovery and soak results in
the [server tracker](implementation-plan.md).
