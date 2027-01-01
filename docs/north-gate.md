# North Gate reference walk

## Working copies

Start [World Builder](world-editor.md#start-on-linux) with
`bash tools/world_editor.sh`. Select the level and the draft separately.

1. In **File → Open Level…**, open [NorthGate](../unreal/Content/Maps/NorthGate.umap)
   under **Content → Maps**. Check the level tab says **NorthGate**.
2. In World Builder's draft menu, choose [north_gate.json](../worldbuilding/north_gate.json).
   Check **north_gate** appears above the plan. Opening a level alone
   leaves the active draft unchanged.
3. Use **Draft items → Forest waystation** to find the shelter.
   Click **Check routes** before editing.

Save lighting, bookmarks and placed objects in the level. Save brushes and
pins in World Builder. The [starter level](../unreal/Content/Maps/Saltwind.umap)
and [starter draft](../worldbuilding/saltwind.json) remain the defaults.

### U1-T1 verification

Created the draft with **New or save a copy… → Copy** and the level with
**File → Save Current Level As…**. On 29 December 2026 a fresh UE 5.9.0
session on Linux loaded `/Game/Maps/NorthGate` with zero Map Check errors
or warnings. Both **Check routes** and the command below passed on classic
terrain and three procedural seeds. The initial copy contained 12 brushes
and six pins. The draft matched Saltwind byte for byte and both starter
files retained their original SHA-256 checksums.

```sh
bash tools/world_editor.sh check worldbuilding/north_gate.json
git diff --exit-code 8680b18 -- worldbuilding/saltwind.json unreal/Content/Maps/Saltwind.umap
```

## Site plan

[![The 100 by 100 metre art area and the approach from the north gate to the bench](media/north-gate-plan.svg)](media/north-gate-plan.svg)

North decreases Z. The four **Art area** pins mark the outermost squares
of `X = [-50, 50)`, `Z = [-96, 4)`. The overview shows the boundary
coordinates. The detail shows square indices at one metre per square.
Only the route and nearby geometry are shown.

Open **Big plan** and enable **Collision** to see under the roof.
Under **Draft items**, select **Shelter · bench**, **Shelter · left post**
or **Shelter · right post** to outline each footprint. The first four
pins are A–D in walking order. All new pins leave the relief unchanged.

| What to preserve | Squares at Y = 0, endpoints included |
|---|---|
| Forest track to the fork | Keep X −5 through −1 clear from Z −84 through −25. A–B follows the east edge at X 0. |
| Timber posts | Occupied at (4, −35) and (4, −28). The six squares between them stay open. |
| Approach | (3, −31), (4, −31) and (5, −31) are open before, at and after the threshold. |
| Bench | Planks block X 10 from Z −33 through −30. The attempted step from D lands against (10, −31). |

## Godot round trip

```sh
bash tools/world_editor.sh play worldbuilding/north_gate.json
```

Press **Page Down** once to start at **North gate**. Walk five metres
north to **Forecourt**, turn east, then walk seven metres across the
threshold to **Forest waystation**. Continue to **Bench approach** and
hold forward. X stops at 9. Turn west to the forecourt, then south to
the gate. For inspection, **Page Down** cycles through the pins.

On 29 December 2026 both the windowed Godot 4.8 client and the
[headless walk](../tools/north_gate_walk.gd) reached A–B–C–D and
returned via C and B to A. The check uses the classic draft snapshot
and the offline player's movement input. It exercises the blocked step
without teleporting between stops. The published v1 world has no bench.

```sh
bash tools/world_editor.sh test-walk
```

This command requires Go and Godot. It runs in the Godot CI job and in
`bash tools/world_editor.sh test`. A successful run prints `North Gate OK`.

## Editor bookmarks

Open [both working copies](#working-copies). In World Builder enable
**Atlas** and **Floor**, then turn off **Surfaces**. Use **Lit** in a
perspective viewport. Leave Game View off so the draft remains visible.

1. In the **Perspective** menu, set **Field of View** to 90° and
   **Near View Plane** to 10 cm. Under **Exposure**, uncheck **Game
   Settings** and set **EV100** to 0. These settings belong to the
   viewport. Record your previous settings before changing them.
2. Focus the viewport. Press **1**, **2**, **3** or **4** on the number
   row. Holding **Ctrl** while pressing these keys overwrites the bookmark.
3. For comparable frames use Epic quality, enter `ShowFlag.Grid 0` and
   `r.ScreenPercentage 100` separately in the editor console, then run
   `HighResShot 1920x1080`. Wait for the saved screenshot notification
   before switching views. Restore the viewport settings after the session.

The bookmarks use Unreal centimetres, measured at the centre of each
square with the eye 165 cm above the floor. Rotations are in degrees.

| Key | Stop | UE X, Y, Z | Pitch, yaw, roll | Sightline |
|---|---|---|---|---|
| 1 | A | 2550, 50, 165 | 0, 0, 0 | North along the track, shelter on the right |
| 2 | B | 3050, 50, 165 | 0, 90, 0 | East between the posts |
| 3 | C | 3050, 750, 165 | −6, 90, 0 | East over the bench, through the window |
| 4 | D | 3050, 950, 165 | −6, −90, 0 | West back across the threshold |

### Blockout captures

| A · North gate | B · Forecourt |
|---|---|
| [![North-facing track and shelter eaves](media/north-gate-a.webp)](media/north-gate-a.webp) | [![Two posts framing the level entrance](media/north-gate-b.webp)](media/north-gate-b.webp) |
| **C · Forest waystation** | **D · Reverse view from the bench** |
| [![Bench below the opening in the east wall](media/north-gate-c.webp)](media/north-gate-c.webp) | [![West-facing opening framing the way out](media/north-gate-d.webp)](media/north-gate-d.webp) |

Captured in the UE 5.9.0 Development Editor on 29 December 2026.
The [classic draft](../worldbuilding/north_gate.json) at `4b5ed5a` uses
world v1 with no procedural seed. The level uses the original afternoon
sun at pitch −38°, yaw 62°, intensity 7.5 and skylight intensity 1.6.
Linux x86-64, Vulkan SM6, i9-14900K, RTX 5080, driver 620.85.
The images are 1920 × 1080 WebP copies of the editor screenshots.

A second session loaded the saved level and draft from a clean project
copy on the same PC, with no saved layout or optional materials. The
four transforms matched. Comparing the original PNGs with ImageMagick
`compare -metric RMSE` gave normalized errors of 0.0036, 0.0054,
0.0043 and 0.0041 for A–D. The Godot round trip also passed.
Run `bash tools/world_editor.sh test` for the
[bookmark test](../unreal/Source/VoxilianEditor/Private/AtlasTests.cpp).
It checks eye positions against the draft pins and verifies each direction.

### Art direction for these views

Keep the [concept's](media/saltwind-waystation-concept.png)
weathered oak braces, irregular slate edge, copper ridge and patches of
moss on damp limestone. At A, keep the roof edge readable against the
trees. At B, let wet cobbles give way to dry oak planks under the slate roof.
Keep the threshold flush at Y = 0. At C, preserve the draft's broad
window and bench. At D, leave the six-metre entrance clear of props,
post bases and foliage.

The [waystation kit](waystation-kit.md#compare-the-outline) now faces
the gable toward the entrance. The older blockout and packaged baseline
here show the original transverse ridge. The ground plan and camera
marks are unchanged.

See the [placed level with and without atlas outlines](north-gate-placement.md#check-the-fit)
for the current entrance, floor and bench.

## Play in Unreal

On Linux x86-64 with Go and UE 5.9, run this from the repository root.

```sh
bash tools/world_editor.sh game
```

The launcher checks the [snapshot](#runtime-snapshot), builds the editor
target and launches the default game map in a separate window with
`-game`. This still requires the installed engine. For Play in Editor,
start [World Builder](world-editor.md#start-on-linux), open **Content →
Maps → NorthGate** and press **Play** in the level toolbar. The starter
level **Saltwind** stays the default for editing. The draft selector
changes the preview only. Both play modes read the saved, checked North
Gate snapshot. To walk unsaved edits, use **Walk in Godot**.

| Action | Control |
|---|---|
| Walk or strafe | W A S D |
| Run | Hold either Shift key while moving |
| Look | Move the mouse |
| Advance the [time of day](north-gate-time.md) from afternoon to night, dawn and midday | T |
| Change the [sky](north-gate-light.md) between After Rain and Overcast | L |
| Start or stop [rain](north-gate-weather.md) | P |
| Return to A facing north | R |
| Free the pointer and stop walking | Tab |
| Resume | Click inside the view |
| Leave play | Esc in the editor, close the game window in standalone mode. Esc there frees the pointer. |

[![Unreal game view at the forecourt looking east through the posts](media/north-gate-play.webp)](media/north-gate-play.webp)

**U2 game capture.** The 1920 × 1080 view above shows the first-person
walk near B on the [reference PC](unreal-budgets.md#test-machines).
The [game mode](../unreal/Source/Voxilian/Private/NorthGateGame.cpp)
originally drew all 2,734 boxes. The current draft includes tree trunks
and rock banks. The [saved waystation](north-gate-placement.md#play-the-saved-level)
and [forest](north-gate-forest.md) now extend to the
[street through the gate](north-gate-review.md) in the saved level.
Continue north from B for another 22 m to reach the
[covered seat](roadside-kit.md) on the east shoulder of the track.
The editor preview and its optional
materials stay out of play. The game checks for a floor and two clear
metres at A before handing over control.

On 29 December 2026 both the separate window and Play in Editor started
at (0, −26) in UE 5.9.0. Walking, running under the roof, mouse look,
pointer release, recapture and reset worked in both. The separate window
stopped at (9, −31) against the bench. Restarting Play in Editor worked
with the textured preview open. Removing the generated snapshot showed
the recovery command in place of a playable level. Restoring the file
allowed the next start. Run `bash tools/world_editor.sh test` to repeat
the [startup checks](../unreal/Source/Voxilian/Private/NorthGateGameTests.cpp)
without a display.

## Movement checks

The [Unreal walker](../unreal/Source/Voxilian/Private/MovementV1.cpp)
samples held directions and 12-bit yaw at 20 Hz. A walk step covers
0.175 m. A run checks two 0.175 m steps and keeps the first if the second
is blocked. Only the view interpolates between ticks. At a wall, a
2.5 cm margin protects the camera's 1 cm near plane. A stall catches up
at most five ticks of held input. The offline walker permits running.
The [server](backend-spec.md#533-walkrun-speeds-and-the-run-gate)
decides run eligibility for online players.

Run `bash tools/world_editor.sh test` to check the same
[20 input cases](../testdata/world/north_gate_movement.json) in the
[Go simulation](../backend/voxilian/tools/worldbuild/movement_test.go),
[Godot](../tools/north_gate_walk.gd) and
[Unreal](../unreal/Source/Voxilian/Private/MovementV1Tests.cpp).
The cases give start and end positions as X, Z in metres at Y = 0.
They use the [held bits and yaw convention](backend-spec.md#532-held-directions-and-yaw).
All three check the final position and 32 m cell. Go and Unreal also
check heading, speed and the blocked flag. Godot's movement function
returns the position alone.

| Input | Expected result |
|---|---|
| Walk north from A for 29 ticks, east for 40, then east for 18 more | Stop at (9.95, −30.575) against the bench |
| Run east from (9.75, −30.5) for one tick | Retain (9.925, −30.5) with speed zero |
| Run northeast from (9.8, −31.94) for one tick | Cross into cell (0, −2) on the first half, stop against the bench on the second |
| Repeat from (9.95, −31.94) | Stay in cell (0, −1) with no partial movement |

These last two cases follow the [current handoff rule](backend-spec.md#544-collision-aware-handoff-flow).
Collision determines the final position before the server assigns a
cell. The draft stays fully loaded in Unreal.

On 29 December 2026 all 20 cases passed on Linux with 1 nm position
tolerance for Go and Unreal and 0.1 mm for Godot's single-precision
vectors. Changing the expected X by 1 cm in an isolated copy of the
third example failed all three checks. Unreal also covered 3.5 m in
one simulated second at 30, 60, 100 and 144 frames per second. These
are fixed-input tests. See [performance budgets](unreal-budgets.md)
for the separate rendering measurements.

## Standalone Linux walkthrough

Close the editor. On the [Linux build machine](world-editor.md#start-on-linux),
run the following from the repository root.

```sh
bash tools/world_editor.sh package
```

The [packager](../unreal/Tools/package_linux.sh) runs Unreal AutomationTool
and prints a new `build/world-editor/package.XXXXXXXX/Linux/Voxilian.sh`
path. It checks for the executable, the map and the pinned snapshot.
If the engine's build directories are read-only, the launcher uses
Bubblewrap with overlay support to keep temporary files off the shared
installation. A writable `UE_ROOT` works without Bubblewrap.

Copy the **entire Linux directory** to a separate location, including
`Engine`, `Voxilian` and the notices. Keep the executable bits. Start
`./Voxilian.sh` from that directory on Linux x86-64 with a Vulkan SM6
driver and a graphical session. Use the [same controls](#play-in-unreal)
as in the editor. This is a local Development build. It reads its own
world data with no login, server, engine installation or build tools.

Use `./Play-Low.sh` or `./Play-Epic.sh` to select a 1080p preset
without changing saved preferences. For a rainy night at the gate, run

```sh
./Play-Low.sh -NorthGateTime=Night -NorthGateSky=Overcast -NorthGateWeather=Rain -ExecCmds="t.MaxFPS 30"
```

This example caps the visit at 30 FPS. Omit the last argument to use
the game's usual frame rate. The [test kit](north-gate-quality.md#run-the-kit-on-a-second-pc) in
the same package includes `./Test-Low.sh` and `./Test-Epic.sh` for
a hands-off comparison of both routes.

### Capture the route

From the copied `Linux` directory, use a display with enough room for a
1920 × 1080 game window and its borders. Leave the controls alone until
the game returns to A and closes. At each stop the camera holds for at
least one second and 60 frames. A shader stall can use up the first
second before the sky or the track has settled. The HUD stays hidden.
Look for four numbered PNGs in
`Saved/Screenshots/Linux` under the printed output directory.

```sh
out=$(mktemp -d "$PWD/../views.XXXXXXXX")
echo "$out"
./Voxilian.sh -UserDir="$out" -NorthGateRun=Capture -windowed -ForceRes \
  -ResX=1920 -ResY=1080 -ExecCmds="r.ScreenPercentage 100,t.MaxFPS 60"
```

For a real-time screen recording, use `-NorthGateRun=Tour` in the same
command. This keeps the stops without requesting screenshots. Reading
back each PNG can interrupt presentation. Add `-NorthGateSky=Overcast`
to repeat either pass under the second sky. Use `-NorthGateTime=Night` for
the [moonlit walk](north-gate-time.md#repeat-the-walk) or `-NorthGateCycle`
to see the light change during the walk. Add `-NorthGateWeather=Rain`
for a steady shower or `-NorthGateWeather=Cycle` for the
[wetting and drying sequence](north-gate-weather.md#repeat-a-shower).

Add `-NorthGateForest` to **Tour** or **Capture** to visit the second
bench and continue to the fork. The [forest walk](roadside-geometry.md#compare-the-same-walk)
returns to A after 16 views. Omit the flag for the original four stops.

Add `-NorthGateGreybox` to see the current draft with every box drawn.
This Development switch works in the standalone game and with `-game`.
Both presentations share daylight, exposure, data and collision. The
greybox hides the inn and shelter lanterns along with their supports.
The log identifies `forced greybox` separately from the automatic
`full greybox` fallback.
Use [the paired comparison](north-gate-review.md) for current images.

The [route driver](../unreal/Source/Voxilian/Private/NorthGateRun.cpp)
feeds walk and turn inputs to the same fixed-step simulation. It checks
the stops, the failed step into the bench and the return to A. These
frames use the actual walk stops. For example, the bench blocks the
walker at X = 9.95 m, while bookmark D is centred at X = 9.5 m.
Both sets use a 90° field of view, eye height 1.65 m and fixed EV100 0.
Follow the [separate measurement procedure](unreal-budgets.md#standalone-acceptance)
to profile the scene without taking screenshots. The
[weather comparison](north-gate-profile.md) and [tuned presets](north-gate-quality.md)
cover the same two routes in dry weather, rain and at night.

### Packaged captures

These are the original U2 greybox views. See the [U4 pairs](north-gate-review.md)
for the same camera stops with the forest and updated gable in both passes.

| A · Looking north from the gate | B · Turning east toward the shelter |
|---|---|
| [![Road and right-hand roof edge](media/north-gate-game-a.webp)](media/north-gate-game-a.webp) | [![Posts framing the entrance and window](media/north-gate-game-b.webp)](media/north-gate-game-b.webp) |
| **C · Under the roof** | **D · Looking back from the bench** |
| [![Bench and view out through the east wall](media/north-gate-game-c.webp)](media/north-gate-game-c.webp) | [![Clear return path through the west entrance](media/north-gate-game-d.webp)](media/north-gate-game-d.webp) |

These are 1920 × 1080 game captures from the packaged greybox at
`8d71890` on 29 December 2026. The same [reference PC](unreal-budgets.md#test-machines)
ran Epic with the frame rate capped at 60 for the screenshots. The light
and sky match the [editor blockout](#blockout-captures). The positions
in metres (X, Z) are A (0.5, −25.5), B (0.5, −30.575), C (7.5, −30.575)
and D (9.95, −30.575). The [uncapped benchmark](unreal-budgets.md#linux-greybox-baseline)
used separate launches.

## Runtime snapshot

The [runtime loader](../unreal/Source/Voxilian/Private/NorthGateWorld.cpp)
uses a checked classic world. Rebuild it from the repository root with Go.

```sh
bash tools/world_editor.sh runtime
```

The [exporter](../backend/voxilian/tools/worldbuild/runtime.go) checks the
same routes as **Check routes** before writing data. It merges adjacent
solid voxels into boxes. Godot retains its chunk encoding. The two
representations use the same material IDs and the same X, Y, Z axes.
Editor notes, transient actors and spawn catalog entries stay out of the
runtime file.

The generated file lives at `unreal/Content/WorldData/NorthGate.vxw`.
The [game build](../unreal/Source/Voxilian/Voxilian.Build.cs) stages it
as a UFS file. Git tracks its expected content hash in
[DefaultGame.ini](../unreal/Config/DefaultGame.ini). The runtime compares
the whole file with that revision before decoding it. Editor builds also
check the draft, world manifest and atlas sources on disk. A packaged
game only needs the snapshot and its packaged configuration.

### Changing the test world

**Open** tries to rebuild the snapshot and still lets you edit an
unfinished draft. **Walk in Godot** can preview unsaved changes.
The Unreal runtime uses the last checked revision. After deliberately
changing the test draft or its world inputs, save and review the diff,
then run the following with the editor closed.

```sh
bash tools/world_editor.sh runtime --update
bash tools/world_editor.sh test
git diff -- unreal/Config/DefaultGame.ini
```

Commit the revised hash with the source change. A normal build or test
will fail if the regenerated bytes do not match the pin. A failed
route check leaves the last successful output intact. To recover from a
missing or damaged file for an unchanged draft, use `runtime` alone.

### File contract

Format 1 is UTF-8 JSON with a maximum size of 4 MiB. The hashes are
lowercase SHA-1 content identifiers over the original file bytes.

| Field | Meaning |
|---|---|
| `format`, `world_version`, `mode` | 1, 1, `classic` |
| `draft`, `draft_hash`, `world_files` | Draft filename and hash, plus hashes keyed by relative world source path |
| `min`, `max` | Inclusive (−576, −1, −256), exclusive (576, 15, 256) in metres |
| `materials` | Array indexed by the 32 IDs in [world.toml](../backend/voxilian/world.toml). Air is 0. |
| `boxes` | Rows of seven integers `[id, minX, minY, minZ, maxX, maxY, maxZ]`. Upper bounds are exclusive. Cells outside the atlas return an unknown material. |

The [Go parity test](../backend/voxilian/tools/worldbuild/runtime_test.go)
compares all 9,437,184 voxels with the Godot walk. The
[Unreal tests](../unreal/Source/Voxilian/Private/NorthGateWorldTests.cpp)
cover the entrance, bench, window, roof, world edges and invalid data.
