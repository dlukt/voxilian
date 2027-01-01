# Voxilian Unreal roadmap

**The first playable scene starts at Saltwind's north gate.** Walk out
of town, recognize the shelter through the trees, step under its slate
roof and turn back toward the wet road. The long-term goal is to play
the full world in first person on Unreal Engine 5.9.0 or later. Aim for
photorealistic medieval environments where weather changes how the
materials look and magic stands out against the landscape. Keep Godot
as the test client and let Go decide gameplay outcomes.

The waystation passed its [visual review and first visit](north-gate-review.md#u4-review).
A new player found the wooden bench and returned to the gate without
markers. See [U4](unreal-implementation-plan.md#u4-finish-the-waystation)
for the [game captures and measurements](north-gate-review.md#measurements).

Follow the track north to the [open forest rest](roadside-kit.md).
The same kit now supports a second covered bench with entrances at both
ends. [Walk to the fork](roadside-geometry.md#compare-the-same-walk)
or [replant the forest](roadside-forest.md) around the road.

[Compare the Linux presets](north-gate-quality.md) under the canopy
and in the rain. U6 still needs the [Low test on a physical PC](north-gate-quality.md#run-the-kit-on-a-second-pc)
with 6 GB VRAM and 16 GB RAM.

Both clients now [replay the same arrival](../testdata/replay/README.md#compare-the-two-clients)
offline. [Sign in to Unreal](unreal-online.md),
[meet a Godot player at the fletcher](unreal-market.md) and take
[the west road](unreal-west-gate.md) together in either world mode.
Work is paused before [U9](unreal-implementation-plan.md#u9-walk-the-same-hill).

The [World Builder](world-editor.md) already edits drafts. Use the
[North Gate views](north-gate.md#editor-bookmarks) and [performance
targets](unreal-budgets.md) for the first playable level.
The [Godot roadmap](client-roadmap.md)
and [server plan](implementation-plan.md) keep their own release checks.

## Phases and milestones

Each milestone links to its tasks and repeatable demo in the
[implementation plan](unreal-implementation-plan.md). Check a milestone
after its tasks and demo pass. Check a phase when every milestone in it
has evidence. Pick the first open task whose dependencies are complete.

- [x] **Phase 0 · Edit and test a draft**
  - [x] **[U0 · World Builder](unreal-implementation-plan.md#u0-world-builder)**
    Edit Saltwind in UE, check routes and walk the draft in Godot.

- [x] **Phase 1 · Make one place convincing**
  - [x] **[U1 · Frame the reference walk](unreal-implementation-plan.md#u1-frame-the-reference-walk)**
    Reproduce the same views, scale and collision checks before and after the art pass.
  - [x] **[U2 · Walk the draft in Unreal](unreal-implementation-plan.md#u2-walk-the-draft-in-unreal)**
    Reach the bench in a standalone greybox build with the editor closed.
  - [x] **[U3 · Build the Saltwind materials](unreal-implementation-plan.md#u3-build-the-saltwind-materials)**
    Inspect stone, oak, slate, copper and ground up close in changing light.
  - [x] **[U4 · Finish the waystation](unreal-implementation-plan.md#u4-finish-the-waystation)**
    Check whether a new player can find the bench and get back without markers.

- [ ] **Phase 2 · Repeat the look at game speed**
  - [x] **[U5 · Reuse the kit along the road](unreal-implementation-plan.md#u5-reuse-the-kit-along-the-road)**
    Build a second stretch from reusable architecture, terrain and vegetation.
  - [ ] **[U6 · Change weather within budget](unreal-implementation-plan.md#u6-change-weather-within-budget)**
    Check visibility and frame times on both walks. The minimum PC test is open.

- [ ] **Phase 3 · Play the same world in both clients**
  - [x] **[U7 · Replay a Saltwind arrival](unreal-implementation-plan.md#u7-replay-a-saltwind-arrival)**
    Replay the shared packets in UE, including interrupted entry and restart.
  - [x] **[U8 · Meet across clients](unreal-implementation-plan.md#u8-meet-across-clients)**
    Meet a Godot player, trade with the fletcher and cross the western gate together.
  - [ ] **[U9 · Walk the same hill](unreal-implementation-plan.md#u9-walk-the-same-hill)**
    Verify slopes, blocked steps and portal landings against a versioned server world.
  - [ ] **[U10 · Play a complete character](unreal-implementation-plan.md#u10-play-a-complete-character)**
    Hunt, cast, die, recover, trade, train and return to the same character.

- [ ] **Phase 4 · Extend the art and deliver the game**
  - [ ] **[U11 · Build the mainland](unreal-implementation-plan.md#u11-build-the-mainland)**
    Travel between distinct settlements with readable landmarks in both world modes.
  - [ ] **[U12 · Connect the districts](unreal-implementation-plan.md#u12-connect-the-districts)**
    Explore the Western Vaults and return from the Underworld without a session break.
  - [ ] **[U13 · Hand over a packaged client](unreal-implementation-plan.md#u13-hand-over-a-packaged-client)**
    A new player on a clean machine completes the route without the editor or coaching.

## What the first scene should look like

![Generated design reference for the waystation just beyond Saltwind's north gate](media/saltwind-waystation-concept.png)

*AI-generated concept for discussion.* Compare the [four editor views](north-gate.md#blockout-captures).
The [draft](../worldbuilding/north_gate.json) fixes the opening, bench and
approach. Use the picture for surface wear, scale cues and atmosphere.
Keep the western approach open even if that changes the composition.

| What the player should notice | How to get there |
|---|---|
| An unmistakable silhouette from the gate | Model the broken slate edge, copper ridge and braced oak frame. |
| Different materials at arm's length | Use scanned surfaces for the base. Test generated motifs, chisel marks and stains on the actual mesh. |
| A believable place to get out of the rain | Pick out wet wheel tracks, dry boards under the roof, splash marks at the feet of the posts and moss in sheltered joints. |
| A clear route in either direction | Leave the track, sightlines and way back legible through foliage and changing light. |

## Work that can overlap

Once U1 fixes scale and viewpoints, U2 and U3 can proceed together.
U7 can start from U2 while the art is being built. U4 is the first
visual review and U6 tests whether the result scales. Keep new hills
visual until U9 validates shared movement. Expand region by region only
after the reference walk and its performance checks are repeatable.
