# North Gate in the standalone game

[Run the Linux build](north-gate.md#standalone-linux-walkthrough) · [Check movement](north-gate.md#movement-checks) · [Repeat the measurements](unreal-budgets.md#repeat-the-measurement)

## U4 review

- [x] The North Gate waystation's appearance was approved on 30 December 2026.
- [x] On the same day a player unfamiliar with the route spotted the
  entrance from the gate, found the wooden bench and returned to the
  gate without markers, help or a reset in Linux build `7476690`.

The player found the bench easy to locate near the starting point. In a
German briefing, call it a *Sitzbank*. The word *Bank* can also mean
the bank in town.

The same player tried to climb the hills. This offline build follows
the flat v1 movement rules. Rock edges block the approach and the ground
never rises underfoot. Walkable slopes are part of
[U9](unreal-implementation-plan.md#u9-walk-the-same-hill).

### Market follow-up

The player reported unsupported roof corners and interiors too dark to
explore comfortably. Check both fixes in the local North Gate build.

- [x] Support [all four corners](#corner-posts) of each market roof. Check
  the posts from below and walk through the aisles and entrances.
- [x] Add [warm lights](north-gate-light.md#inn-lanterns) inside the inns.
  Check that the floor, back wall and way out are visible from inside each room.

### Corner posts

| First visit | Four posts, braces and a supported ridge |
|---|---|
| [![A beam ends in midair at the armorer's stall](media/north-gate/market-before.webp)](media/north-gate/market-before.webp) | [![A stone footing and an oak post now carry the end of the beam](media/north-gate/market-corners.webp)](media/north-gate/market-corners.webp) |

These are Linux game captures from the same camera at X 9.40, Z −13.55,
facing south and slightly west. Step into the [east aisle](media/north-gate/market-aisle.webp)
to see the rear post behind the new one. The armorer stands at (8, −6),
exactly where the old roof needed a post. The local [draft](../worldbuilding/north_gate.json)
extends the canvas one metre east and moves the inset post from (7, −6)
to (9, −6). The merchant stays under cover with two metres of clear
paving between the stall and the inn.

All seven awnings have four oak posts. The bank gained its two missing
slate corners. The temple already had four limestone columns. The
[street mesh](../unreal/Tools/woodland/street.py) now reaches the south
gate at Z = 24 so the apothecary's stall and temple render in full.
The [reference square](north-gate.md#site-plan) and walk are unchanged.

Only 59 voxels changed since the first visit. The [corner test](../unreal/Tools/test_woodland.py)
checks each support from the ground to the roof. All 1,258 open plaza
squares in X and Z = [−19, 19) were reachable from the north entrance.
Repeating the [movement check](#beyond-the-path) across the full
100 × 120 m site gave identical materials at all 9,437,184 positions
and identical results on all 36,488 attempts, including 1,444 blocks.
These counts apply to draft snapshot `b127b5dc9b47f8c450702379fe93930736b75892`.

## First visit

Give someone new to this scene the Linux build with the editor closed.
Start `./Voxilian.sh` without any route options. Ask them to find the
shelter, walk up to the wooden bench and come back to the gate. Explain
**WASD** and mouse look. Leave the map, pictures and route directions out of sight.
Note where the player pauses, loses sight of the entrance or needs help.
Then look at the pairs and the recording together before reusing the kit.

## Same walk, same draft

The first post and the roof edge are visible on the right at A.
Turn east at the cobbles, walk between the posts and stop at the bench.
Turn around, step back onto the road and head towards town. The gable, window,
bench and six-metre opening between posts follow the [approved layout](waystation-kit.md).
The [concept](media/saltwind-waystation-concept.png) is the art reference.

| Stop | Blockout | Waystation |
| --- | --- | --- |
| A · From the gate | [![Plank roof outline to the right of the track](media/north-gate/blockout-a.webp)](media/north-gate/blockout-a.webp) | [![Wet wheel marks and entrance post](media/north-gate/waystation-a.webp)](media/north-gate/waystation-a.webp) |
| B · Turn east | [![Six clear squares across the entrance](media/north-gate/blockout-b.webp)](media/north-gate/blockout-b.webp) | [![Braces frame a clear path to the window](media/north-gate/waystation-b.webp)](media/north-gate/waystation-b.webp) |
| C · Under the roof | [![Solid bench below the opening](media/north-gate/blockout-c.webp)](media/north-gate/blockout-c.webp) | [![Timber bench and stone sill](media/north-gate/waystation-c.webp)](media/north-gate/waystation-c.webp) |
| D · Face the road | [![Posts on either side of the way out](media/north-gate/blockout-d.webp)](media/north-gate/blockout-d.webp) | [![Oak floor leads to wet cobbles, town gate on the left](media/north-gate/waystation-d.webp)](media/north-gate/waystation-d.webp) |

These are game frames from Linux Development at `7476690`, 30 December
2026. Both passes used Epic, [After Rain](north-gate-light.md), 1920 × 1080,
100% render scale, EV100 0, a 90° horizontal field of view and 1.65 m eyes.
The captures used a 60 FPS cap. Use [Capture](north-gate.md#capture-the-route)
twice in separate output directories and add `-NorthGateGreybox` to
the first pass. Repeat using `-NorthGateRun=Tour` for motion. Both
passes use the same level with the same assets loaded. Switching
presentations compares the cost of rendering each version. The [historical U2 game](north-gate.md#packaged-captures)
used a smaller package, different sky, earlier roof and fewer obstacles.

- At `7476690`, the classic draft (`worldbuilding/north_gate.json`) had SHA-256
  `23ca38488fee18f1282021f4f5df16772adee7ab39880e832ce3754baf3da045`.
  Both starts reported `f26abed5c70e8e6c3f4dedcc852f04bc7f041ece`,
  3,192 boxes and the same sky. The forest seed is 45171.
- The [site](../unreal/Source/Voxilian/Private/NorthGateSite.cpp)
  replaced the drawing of the 100 × 100 m square. It had 113 attached
  pieces and 25 groups with 22,019 instances. Outside it the renderer
  drew 2,620 remaining box pieces. The gameplay simulation always
  sees the full snapshot, including the 172 tree trunks and rock banks.
- The [movement checks](north-gate.md#movement-checks) passed for all
  20 cases in Go, Godot 4.8 and UE 5.9.0. The game test checked both
  presentations, including hidden actors, voxel volume, the gap between
  posts and the blocked step. Both captured walks returned to A after
  400 ticks. The bench stopped the player at X 9.95, Z −30.575.
- A separate launch used the regular input bindings. Simulated mouse
  and keyboard events in a 1920 × 1080 X11 window reached the four HUD
  squares and returned to (0, −26). R restored the north view. Tab
  stopped movement and disabled L. After a click, L switched to Overcast
  and back to After Rain.

### Beyond the path

After the clean tests, a separate instrumented copy compared the actual
client queries against an independent expansion of the Go snapshot.
Godot's [block_at](../world/terrain.gd) and Unreal's
[MaterialAt](../unreal/Source/Voxilian/Private/NorthGateWorld.cpp) returned
the same material at all 9,437,184 positions, including air. To repeat the
movement check, start in the centre of each open square in the 100 × 100 m
area. Take five walking ticks north, east, south and west, resetting to
the centre each time. Count a block when the player stays in the square.

Both clients gave identical results for 29,524 attempts from 7,381
squares. Of 1,089 blocked directions, 422 led into new trunks and 255
into new stone banks compared with the pre-forest draft. For example,
walk west from (−6, −27) into timber or from (−12, −37) into stone.
These counts refer to approaches. Several can lead into the same tree.
The [starter world](../worldbuilding/saltwind.json) has no such edits.

## What changed during the walk

| Observation | Correction and retest |
| --- | --- |
| The [old sill](media/north-gate/after-rain-c.webp) looked like one smooth dark slab. | The mortar covered the stone by 3.1 mm. Recessed it by 2 cm at the opening and brought the cap stones up to 1 m. C now shows their joints. |
| The two faces under the lintel shared a plane. | Recessed the core behind the continuous beams. The [geometry test](../unreal/Tools/test_waystation.py) checks both clearances. |
| Uniform paving at the gate ended abruptly at the town. Bright boxes drew the eye away from the return path. | Continued the same courses through the gate and matched UVs at all seven points along the join. The first street pass used 87 clipped boxes from the southern 23 m for the market, arcade and road. The [market follow-up](#corner-posts) extended this treatment to the south gate. |
| The return view needed to stay open. | A slice at 20 cm through the new triangles matches all 176 blocked cell centres. The [test](../unreal/Tools/test_woodland.py) also checks coverage of 2,300 floor squares and 3 m clearance under the awnings. No new gameplay obstacles were added. |
| A window recording briefly showed an old frame during motion. | Kept PNG readback out of Tour and repeated the recording with a warm cache and other tests closed. Inspected both turns, the approach and the return. The selected 24-second takes each contain 1,440 frames. A clean recording alone cannot establish the cause of the earlier flash. |

The gate still opens onto a study of the first part of town. Beyond
the market, stepped roofs and plain walls mark the edge of the art pass.
There is no visible break between tiles along the wheel tracks or across
the gate on the reference route. The individual roof slates and cobble
courses still form regular rows. The forest relief is visual. Walking
stays flat as required by world v1.

## Measurements

On the [reference PC](unreal-budgets.md#test-machines) with Arch Linux
x86-64, a Core i9-14900K, 125 GiB RAM and an RTX 5080 with driver
620.85.02, each of the [four launches](unreal-budgets.md#repeat-the-measurement)
used the measurement script at `93026da` with its own user directory
and empty shader cache. The operating system could reuse file pages.
The editor was closed. The game ran in an isolated KWin session with
the checkout and engine installation hidden. It shared the GPU with
the desktop.

- Development, Vulkan SM6, After Rain, 1920 × 1080 at 100%, no dynamic
  resolution, VSync, frame generation, hardware ray tracing or frame cap.
  The anti-aliasing method was 4. Epic allowed Lumen diffuse and
  reflections. [Low](../unreal/Config/DefaultScalability.ini) disabled
  both, used shadow quality 2 and a sky multiplier of 0.125.
- `-NorthGateRun=Profile` and `-csvCaptureFrames=-1` recorded the initial
  load and one 20 s lap separately from three 60 s runs of three laps
  each. All times in the two detailed tables are milliseconds. Percentiles
  use the nearest rank, including hitches. Thread and GPU times overlap.
  Positions are X and Z in metres. No filming or screenshots during timing.
- First A measures process launch to the game's first view log. The view
  can still stutter afterwards. Game memory is the process high-water
  mark in `/proc`, device memory is total use from `nvidia-smi`, including
  the desktop. Both sampled every 100 ms. The raw CSV, logs, GPU samples
  and summaries stay outside Git under
  `build/north-gate/u4/compare/7476690/{art,grey}-{epic,low}`.

| View | First A | Start + lap worst | Peak RAM | Idle VRAM | Peak VRAM |
| --- | ---: | ---: | ---: | ---: | ---: |
| Blockout · Epic | 4.69 s | 2527.17 ms | 3.43 GiB | 1.54 GiB | 5.51 GiB |
| Waystation · Epic | 5.23 s | 3015.12 ms | 3.52 GiB | 1.54 GiB | 5.89 GiB |
| Blockout · Low | 4.70 s | 2480.30 ms | 3.37 GiB | 1.54 GiB | 3.67 GiB |
| Waystation · Low | 4.53 s | 2331.50 ms | 3.34 GiB | 1.54 GiB | 3.76 GiB |

### Epic at native 1080p

| View / run | Frames | p50 / p95 / p99 | Game / render / GPU p95 | Worst frame and location |
| --- | ---: | --- | --- | --- |
| Blockout start + lap | 2,889 | 6.61 / 9.63 / 11.84 | 2.62 / 8.92 / 7.06 | 2527.17 · startup |
| Blockout 1 | 10,080 | 5.81 / 8.49 / 10.08 | 0.95 / 7.13 / 7.01 | 13.37 · turn to town at (0.50, -30.57) |
| Blockout 2 | 10,080 | 5.81 / 8.45 / 10.14 | 0.95 / 7.14 / 7.00 | 12.47 · turn at gate at (0.50, -25.50) |
| Blockout 3 | 10,081 | 5.81 / 8.25 / 10.21 | 0.95 / 7.12 / 7.00 | 11.84 · turn at bench at (9.95, -30.57) |
| Waystation start + lap | 1,975 | 9.53 / 14.30 / 26.98 | 2.68 / 12.96 / 11.76 | 3015.12 · startup |
| Waystation 1 | 6,434 | 9.31 / 13.47 / 16.39 | 1.12 / 11.67 / 11.55 | 18.79 · walk to B at (0.50, -26.38) |
| Waystation 2 | 6,431 | 9.33 / 13.21 / 16.25 | 1.06 / 11.64 / 11.57 | 19.31 · walk to B at (0.50, -26.02) |
| Waystation 3 | 6,432 | 9.34 / 13.30 / 16.37 | 1.05 / 11.59 / 11.51 | 18.91 · walk to B at (0.50, -27.43) |

The highest p95 rose from 8.49 to 13.47 ms, a change of 4.98 ms.

### Low at native 1080p

| View / run | Frames | p50 / p95 / p99 | Game / render / GPU p95 | Worst frame and location |
| --- | ---: | --- | --- | --- |
| Blockout start + lap | 5,365 | 3.98 / 6.10 / 7.51 | 2.26 / 5.89 / 2.05 | 2480.30 · startup |
| Blockout 1 | 28,031 | 2.07 / 2.57 / 3.02 | 0.78 / 2.31 / 2.07 | 5.00 · turn to entrance at (0.50, -30.57) |
| Blockout 2 | 28,022 | 2.07 / 2.56 / 3.03 | 0.78 / 2.31 / 2.07 | 5.12 · turn at bench at (9.95, -30.57) |
| Blockout 3 | 28,002 | 2.07 / 2.57 / 3.03 | 0.78 / 2.30 / 2.07 | 5.60 · turn at gate at (0.50, -25.50) |
| Waystation start + lap | 4,559 | 4.38 / 6.52 / 7.73 | 2.29 / 5.83 / 3.37 | 2331.50 · startup |
| Waystation 1 | 19,348 | 3.11 / 4.13 / 6.63 | 0.82 / 3.54 / 3.35 | 8.55 · walk to B at (0.50, -25.50) |
| Waystation 2 | 19,315 | 3.11 / 4.13 / 6.61 | 0.82 / 3.56 / 3.38 | 9.05 · walk to B at (0.50, -29.00) |
| Waystation 3 | 19,341 | 3.11 / 4.15 / 6.61 | 0.81 / 3.55 / 3.36 | 8.53 · walk back to road at (8.03, -30.57) |

The highest p95 rose from 2.57 to 4.15 ms, a change of 1.58 ms.

## Reading the results

**Reference PC.** All three Epic runs with the site pass the 16.7 ms
p95 and 33.3 ms p99 targets and stay within the memory budgets. Of
19,297 measured frames, 125 took over 16.7 ms. None took over 33.3 ms.
All three worst frames came while leaving A for B. At p95 the renderer
and GPU each spent about 11.6 ms and the game thread about 1.1 ms.
Check the view down the track first when profiling rendering at U6.

The [U2 blockout](unreal-budgets.md#linux-greybox-baseline) had a highest
Epic p95 of 6.87 ms and a 5.31 GiB device peak. Use the paired rows above
to estimate what the art costs today. Loading the same map keeps hidden
assets in memory even in the forced blockout.

**Low on the same PC.** All three warm walks through the finished scene
stayed under 10 ms per frame. The device peak fell from 5,253 to 3,851 MiB
when Low was active at startup, 89 MiB above the equivalent blockout.
This meets the 5 GiB target here. A physical 16 GB RAM, 6 GB VRAM machine
is still needed to test 1080p at 30 FPS on Low.

## Startup and memory

The first set of runs applied the presets with `-ExecCmds`. Both Low
logs showed Epic's 4,096 shadow pages and 1,000 MB texture pool during
initialization. Low's 512 pages and 400 MB pool took effect **after**
Vulkan started. Device peaks were 5,186 MiB for the blockout and 5,253
MiB with art, both over 5,120 MiB. The highest warm p95s were 2.58 and
4.19 ms respectively. On Epic they were 8.40 and 13.48 ms.

The [script](../unreal/Tools/measure_linux.py) now seeds only the test
user's settings before launch and verifies the groups before Vulkan
starts. It also checks the actual render scale, frame cap, VSync and
dynamic resolution. It rejected both original Low logs and accepted
both Epic controls. The original measurements remain in `initial/`.
The tables above repeat **all four** launches with the same game binary
and the revised script. This change only affects measurement. A fresh
player without saved settings still starts with the game's defaults.

Even with the corrected presets, cold starts still hitch. After the first
position sample at A, the worst frame with the site took **519.54 ms on
Epic** and **351.09 ms on Low**. The logs reported at least 350 and 150
pipeline state creation hitches respectively. They do not give a complete
breakdown of the stall. Vulkan also logged six outstanding buffer warnings
on exit with Epic and five with Low in both presentations. Retest startup
and shutdown separately when optimizing streaming and shader work.

A separate 900-frame diagnostic copied each site's driver cache to a
fresh test directory and repeated the start with `-csvCaptureFrames=900`
and `-ExitAfterCsvProfiling`. First view took 2.82 s on Epic and 2.85 s on
Low. The longest frame with a walking position fell to 97.20 ms on Epic
and 17.15 ms on Low. Neither log reported pipeline creation hitches.
These short captures are excluded from the three-run comparisons.
