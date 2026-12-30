# Rendering the road to Far ridge

Walk north from [B](north-gate.md#site-plan). The gable on the right
marks the [second shelter](roadside-kit.md). Enter from the south,
look west across the track from the seat, then take the north exit to
the fork. On the way back, watch the posts against the paving and the
leaves against the sky.

[![The open rest on the left of the track with the gate visible beyond it](media/north-gate/rest-return-forest.webp)](media/north-gate/rest-return-forest.webp)

## Which meshes to use

| Assets | Use on the road | Why |
|---|---|---|
| 172 trees and 391 hazels | Six instanced Nanite meshes with Preserve Area | More continuous crowns. The reduced meshes missed the 16.7 ms p95 target on all three runs. |
| 4,751 ferns and 13,204 tufts | Ten instanced Nanite meshes with Preserve Area | Faster on Epic in repeat comparisons. Leaf cutouts and the shadow beside the seat held up. |
| 314 boulders | Four instanced Nanite meshes | The silhouettes held up either way. No clear win for individual actors or separate LODs. Seed changes can update each group in place. |
| 211 kit parts | Individually editable Nanite meshes | Keep the copper edge, separate joints and socket access. Grouping by model gave no consistent frame-time advantage. |

The change from [U5-T3](roadside-forest.md) is in the ten ground-cover
meshes and the [build recipe](../unreal/Tools/woodland/craft.py). They
retain full fallback geometry. Ground, grit and litter keep their
conventional meshes. The [measurements](#frame-cost-in-motion) cover
the eight variants. See the [final checks](#same-game-on-both-routes)
for both quality presets and the [first-visit stalls](#cold-turns).

## What changed on screen

The close pass by the west bank exposed black patches on the rocks.
They followed the scan's packed occlusion channel across sunlit faces.
The [rock material](../unreal/Tools/woodland/surfaces.py) now maps
that channel to 0.82–1.00. The same geometry, sun and camera produced
both frames. All eight geometry trials use the corrected material.

| Original rock material | Reduced baked occlusion |
|---|---|
| [![Deep black patches on the large rocks](media/north-gate/rock-bank-original.webp)](media/north-gate/rock-bank-original.webp) | [![Stone grain in the light with contact shadows underneath](media/north-gate/rock-bank-base.webp)](media/north-gate/rock-bank-base.webp) |

The most visible geometry change was on the approach. In **Forest-02**,
look left of the south gable. The reduced crowns leave larger holes
between the trunks. At the fork, watch the masked leaf edges cross the
bright sky during the turn. The nearest trunks keep their outline.

| Nanite with Preserve Area | Three mesh LODs |
|---|---|
| [![Shadowed branches between the trunks](media/north-gate/canopy-base.webp)](media/north-gate/canopy-base.webp) | [![Larger gaps in the canopy on the same approach](media/north-gate/canopy-tree-lods.webp)](media/north-gate/canopy-tree-lods.webp) |

In **Forest-03**, the copper strip shifts against the end of the beam.
The pinholes in the wood are still visible. Up close, the boards of the
seat look similar. At the coarsest level, 16 of 39 kit meshes lose a
material section or more. The bench drops from four to two and both
posts from four to three. Hazel loses one of its two sections as well.

| Nanite | Three mesh LODs |
|---|---|
| [![Copper over the end beam](media/north-gate/ridge-base.webp)](media/north-gate/ridge-base.webp) | [![Copper in a different position against the same beam](media/north-gate/ridge-kit-lods.webp)](media/north-gate/ridge-kit-lods.webp) |

Beside the seat (**05**) and on the verge (**13**), individual fern
tips changed slightly. The sunlit frond and its broken shadow stayed
recognizable on both passes. Triangle targets alone are misleading.
`Tuft11` stayed at 40 triangles at all three LODs. At the west bank
(**12**), the sloping rock edge held against the grass across the turn.
I compared the transformed vertices of all 314 rocks and 172 trunks
with the ground triangles. Each intersected the surface.

For a visibility check I temporarily put five enlarged grass tufts and
five ferns on the road in a test copy. At each of ten distances I checked
the normal setting against two controls, one without the ten plants and
one without their distance limits. These are [instanced static mesh
components](https://dev.epicgames.com/documentation/en-us/unreal-engine/instanced-static-mesh-component-in-unreal-engine)
on the site actor. The [group settings](../unreal/Tools/woodland/place.py)
still worked on UE 5.9.0 with Nanite.

| Model | Preset | Last visible sample | First hidden sample |
|---|---|---:|---:|
| Grass · Tuft8 | Epic | 25 m | 30 m |
| Fern0 | Epic | 43 m | 49 m |
| Grass · Tuft8 | Low | 9 m | 14 m |
| Fern0 | Low | 17 m | 22 m |

I could not distinguish the building or rock instance groups from their
individual counterparts in motion. At the seat, the plank joints and
the shadow of the front beam lined up. I checked the left and right
ends separately and compared them with a second control capture.

At the end of the lap, a patch of sun beside the gate differed for part
of the turn. It also varied between two control passes. I excluded it
from the visual choice between meshes and kept every frame in the timings.

## Compare the same walk

The [forest route](../unreal/Source/Voxilian/Private/NorthGateForestRun.cpp)
uses the normal collision checks at 20 steps per second. It walks from
A through B, tests the covered seat with two blocked steps, visits the
west fork, looks up the ridge and returns to A after 1,200 steps.
Use the [Linux Development package](north-gate.md#standalone-linux-walkthrough)
with the editor closed.

```sh
./Voxilian.sh -NorthGateForest -NorthGateRun=Tour -NorthGateSky=AfterRain
out=$(mktemp -d "$PWD/../forest.XXXXXXXX")
./Voxilian.sh -UserDir="$out" -NorthGateForest -NorthGateRun=Capture \
  -NorthGateSky=AfterRain -benchmark -fps=30 -windowed -ForceRes \
  -ResX=1920 -ResY=1080 \
  -ExecCmds="r.ScreenPercentage 100,t.MaxFPS 60"
```

**Tour** and **Capture** pause for 16 views. The latter saves PNGs in
`$out/Saved/Screenshots/Linux`. To inspect transitions, I ran Tour
at 1920 × 1080 on Epic with `-benchmark -fps=30 -DumpMovie` and a fresh
`-UserDir` for each game. The control wrote 8.8 GiB of PNGs. Use
**Capture** at the same fixed rate to reproduce the stills above.
At this rate each stop lasts 60 frames. For the two instance comparisons, I
also saved the walk as raw frames via the screenshot callback in test
copies. All stills above came from **Capture** in the regular packages.
Timed runs have no frame cap, pauses, screenshots or video encoding.
Omit `-NorthGateForest` to repeat the [original A–D test](north-gate-review.md#measurements).

### Rebuild one comparison

Start with the checked-out project and a configured [World Builder](world-editor.md).
Run the [study script](../unreal/Tools/study_forest.sh) for each
variant you want to reproduce. It uses a fresh directory under
`${XDG_CACHE_HOME:-$HOME/.cache}`, copies the current contents of tracked
files, builds the editor and packages one game. Keep track of the printed
**Study copy** and **Standalone Linux game** paths. Delete only your
temporary copies when finished.

```sh
bash unreal/Tools/study_forest.sh control
bash unreal/Tools/study_forest.sh tree-lods
bash unreal/Tools/study_forest.sh cover-nanite
```

The control uses [seed 45171](roadside-forest.md) and local North Gate
snapshot `26d9736366cabfb0749430c53bbe0482abe66cc4`.
In the control, ferns and tufts use one conventional LOD per model.
`cover-nanite` matches the saved game. For all other trials the script
restores conventional cover in the copy before applying that trial.
Each variant changes one asset class from the control.
All 19,545 woodland placements and 215 building parts stay in place.
Check `snapshot`, `seed` and `source_level_sha256` in both inventories
before comparing frames. Moving a tree by hand can change the view
while the first two values stay the same.

- **Mesh detail.** The [comparison script](../unreal/Tools/study_forest.py)
  uses [Unreal's automatic LOD reduction](https://dev.epicgames.com/documentation/en-us/unreal-engine/static-mesh-automatic-lod-generation-in-unreal-engine).
  Targets are 100%, 52% and 21% of source triangles. Actual counts
  differ. Check `study.json` in the copy for the saved triangle counts,
  sections, screen sizes and [Nanite](https://dev.epicgames.com/documentation/unreal-engine/nanite-technical-details?lang=en-US)
  state. The script reopens edited meshes before reading the results.
  The screen-size thresholds are 0.72 / 0.35 for mature trees,
  0.30 / 0.13 for saplings, hazel and rocks, 0.18 / 0.075 for the kit,
  0.11 / 0.052 for ferns and 0.045 / 0.019 for grass. The Nanite
  alternatives for leaves and ground cover preserve area.
- **Instances.** For `rock-actors`, 314 actors replace four rendered groups.
  For `kit-instances`, 39 instanced static mesh components replace 211
  rendered parts. The four paving pieces with material overrides and the
  decal stay as authored. I checked the saved transforms, materials and
  hidden flags. Hidden originals still use memory. These two trials
  isolate rendering and cannot predict savings from deleting actors.
- **Package check.** I used `-ExecCmds="ListStaticMeshes -game -usedcomponents -csv"`
  on a visual pass. The 25 woodland and 39 kit meshes in each cooked
  build matched the editor inventory for Nanite and LOD count. I rebuilt
  all eight variants after selecting the new ground cover. All eight
  [inventories](../unreal/Tools/study_forest.py) reproduced the original
  counts, LODs, screen thresholds, sections and Nanite choices.

## Frame cost in motion

Follow the [Linux measurement procedure](unreal-budgets.md#repeat-the-measurement).
For example, from a checkout with the editor closed, replace the path
with the directory that contains the game's `Voxilian.sh`.

```sh
game=/path/to/Linux
python3 -B unreal/Tools/measure_linux.py "$game" --forest
python3 -B unreal/Tools/measure_linux.py "$game" --forest --low
```

On the [reference PC](unreal-budgets.md#test-machines) I ran the
UE 5.9.0 Linux Development games one at a time in an isolated KWin
session with Xwayland, direct rendering and Vulkan SM6. The checkout,
engine and network were inaccessible to the game.
Each launch used its own user directory. The shader cache started empty
except on launches marked **cached**. The OS could reuse file
pages. The desktop shared the RTX 5080.

- **Settings.** After Rain, 1920 × 1080 at 100%, anti-aliasing method 4.
  Dynamic resolution, VSync, frame generation, hardware ray tracing and
  the frame cap were off. Epic allowed Lumen diffuse and reflections.
  Low disabled both and used shadow quality 2 and a sky multiplier of 0.125.
- **Timing.** Run 0 includes startup and one lap. Runs 1–3 each cover
  one 60 s forest lap. The [per-run CSV](media/north-gate/forest-runs.csv)
  includes frames, elapsed time, nearest-rank percentiles, CPU and GPU
  timings, the worst frame, location, launch to A and memory. The last
  columns of run 0 separate the slowest frame before walking from the
  slowest frame on the first lap. The GPU and CPU work can overlap.
  RSS and device memory including the desktop were sampled every 100 ms.
- **Reading the table.** Times are milliseconds. p99 and GPU p95 are
  medians across the three warm runs. The last two columns give the
  longest warm frame and peak memory over the entire process. Compare
  differences with the spread across runs and the repeated control.
  The tables follow CSV order. Each row represents one launch.
  `base`, `repeat` and `closing` are the three cold Epic controls.
  `restart` marks a cached launch in the first table, `cache` in the last.

| Build | p95, runs 1 / 2 / 3 | p99 | GPU p95 | Longest warm frame | Peak RAM / VRAM (GiB) |
|---|---:|---:|---:|---:|---:|
| Control | 14.48 / 14.74 / 14.33 | 17.02 | 11.99 | 24.66 | 3.59 / 6.44 |
| `tree-lods` | 17.54 / 17.51 / 18.73 | 20.24 | 16.22 | 26.08 | 3.55 / 7.06 |
| `kit-lods` | 15.35 / 16.23 / 14.92 | 17.30 | 14.69 | 22.89 | 3.59 / 7.05 |
| `kit-instances` | 16.09 / 17.66 / 18.28 | 20.33 | 14.94 | 29.35 | 3.63 / 7.08 |
| `cover-lods` | 14.47 / 14.35 / 14.02 | 16.67 | 11.63 | 27.82 | 3.59 / 6.94 |
| `cover-nanite` | 12.62 / 12.89 / 12.73 | 14.66 | 9.75 | 17.96 | 3.53 / 6.80 |
| `rock-lods` | 16.57 / 16.64 / 16.49 | 19.57 | 14.20 | 23.91 | 3.65 / 7.21 |
| `rock-actors` | 16.15 / 16.20 / 16.32 | 19.49 | 14.28 | 25.18 | 3.55 / 6.79 |
| Control again | 16.60 / 16.37 / 16.38 | 19.75 | 14.33 | 27.21 | 3.65 / 7.18 |
| Control on Low | 6.61 / 6.38 / 6.02 | 8.17 | 5.24 | 12.10 | 3.37 / 5.11 |
| Nanite cover · Low | 7.05 / 7.08 / 7.08 | 8.91 | 5.80 | 11.95 | 3.36 / 4.57 |
| Control · cached | 15.76 / 15.90 / 16.09 | 18.81 | 13.73 | 25.12 | 2.70 / 6.78 |
| Nanite cover · cached | 14.49 / 14.53 / 14.12 | 17.02 | 12.02 | 20.32 | 2.73 / 6.81 |
| Nanite cover · retest | 14.58 / 14.52 / 14.96 | 17.57 | 12.87 | 30.05 | 3.66 / 6.82 |
| Control · retest | 21.61 / 18.91 / 18.53 | 23.55 | 15.02 | 46.81 | 3.50 / 6.75 |

**Why change the ground cover?** In the first series, the median p95
rose from 14.48 to 16.38 ms between control launches. That spread makes
the rock and kit timing differences inconclusive. The ground cover kept
its advantage on Epic in two paired checks. Using the driver caches from
the first launches, the median p95 was 15.90 ms on the control and
14.49 ms on Nanite. Reversing the order with empty caches gave 14.58 ms
on Nanite and 18.91 ms on the control. The last control also had higher
game and render thread times. The size of the gain varied. The nine
warm runs with Nanite cover in this series met both Epic limits. Their
p95 ranged from 12.62 to 14.96 ms.

**Low on the reference PC.** Nanite cover was slower here, with a median
p95 of 7.08 ms against 6.38 ms. The control used 5,234 MiB of VRAM,
114 MiB over the Low limit. The Nanite run used 4,678 MiB, but idle VRAM
had already dropped by 519 MiB. Both figures include the desktop.
The **16 GB RAM / 6 GB VRAM machine is untested**.

**First visit.** With Nanite cover, launch to A took 5.18 s. The turn
at the fork stalled for 754 ms at step 722. The CSV reported 753 ms
of compute pipeline creation on that frame. For the cached check I
copied just the matching launch's driver `cache` into a fresh output
directory before starting the timer. Launch took 3.26 s and the slowest
frame of that turn (steps 711–735) took 18 ms. The cold stall and
[existing Vulkan shutdown warnings](north-gate-review.md#startup-and-memory)
remain open. The cached checks are separate from cold launches.

### Same game on both routes

I repeated the [acceptance runs](unreal-budgets.md#standalone-acceptance)
in a fresh Linux build of the selected scene. For each route and preset,
I launched the same game a second time with `--greybox` and an empty
driver cache. This draws all the boxes from the same world export.
It replaces the finished shelters and woodland with their blockouts.
The A–D test uses a 20 s warm-up lap followed by three 60 s runs of
three laps each. Each forest run covers one round trip. Both tests
run offline.

| Build | p95, runs 1 / 2 / 3 | p99 | GPU p95 | Longest warm frame | Peak RAM / VRAM (GiB) |
|---|---:|---:|---:|---:|---:|
| A–D · Epic | 11.63 / 11.00 / 10.87 | 14.31 | 10.28 | 19.13 | 3.59 / 6.46 |
| A–D greybox · Epic | 9.59 / 9.64 / 9.79 | 11.61 | 8.14 | 15.08 | 3.46 / 6.27 |
| A–D · Low | 5.40 / 5.63 / 5.56 | 7.29 | 4.54 | 11.47 | 3.38 / 4.45 |
| A–D greybox · Low | 3.98 / 3.61 / 3.52 | 5.03 | 2.94 | 9.06 | 3.36 / 4.24 |
| Forest · Epic | 13.52 / 13.68 / 13.79 | 15.69 | 10.60 | 18.98 | 3.61 / 6.35 |
| Forest greybox · Epic | 10.86 / 10.83 / 10.77 | 12.24 | 8.27 | 14.34 | 3.46 / 6.04 |
| Forest · Low | 6.38 / 6.24 / 6.20 | 8.10 | 4.73 | 10.47 | 3.33 / 4.22 |
| Forest greybox · Low | 3.73 / 3.23 / 3.74 | 5.10 | 2.77 | 8.73 | 3.33 / 4.32 |

All 12 warm runs of the finished scene passed their timing limits on the
reference PC. Both presets also met the memory budgets on this PC. On
the forest walk, the median Epic p95 rose from 10.83 ms with boxes to
13.68 ms with art. On Low it rose from 3.73 ms to 6.24 ms. The longest
warm frame on the finished forest walk took 18.98 ms on Epic at step
82, just past the forecourt. The Low peak of 10.47 ms came at step
813 on the return. The [CSV](media/north-gate/forest-runs.csv) gives
the individual runs, with `forecourt` for A–D and `forest` for the
long route. Compare the rows within a route. The layout and lighting
have changed since [U4](north-gate-review.md#measurements).

### Cold turns

The worst frames on the finished routes came at the first turn toward
the waystation on A–D (1,480 ms on Epic and 1,521 ms on Low, step 59)
and the turn back at the fork in the forest (763 ms on Epic and 695 ms
on Low, steps 722 and 721). On all four frames Unreal counted compute
pipeline creation. It adds creation times together, so the counter can
exceed the frame duration. The greybox peaks were all at step 0.

I checked the A–D turn again with conventional cover and an empty cache,
then with the selected cover and the driver cache from the matching A–D
launch. The conventional build also stalled at step 59 (1,408 ms on
Epic and 1,299 ms on Low). With the cache, the slowest frame in the
same turn (steps 29–65) took 15.78 ms on Epic and 11.59 ms on Low.
The first playable view appeared after 3.00 s and 2.90 s respectively.
This suggests that pipeline creation contributed to both stalls. Keep
the cold turns in the [next profile](unreal-implementation-plan.md#u6-change-weather-within-budget).

| Build | p95, runs 1 / 2 / 3 | p99 | GPU p95 | Longest warm frame | Peak RAM / VRAM (GiB) |
|---|---:|---:|---:|---:|---:|
| A–D control · Epic | 13.60 / 13.56 / 12.99 | 16.26 | 12.85 | 45.23 | 3.62 / 6.58 |
| A–D cached · Epic | 10.87 / 10.29 / 10.44 | 13.60 | 9.69 | 18.33 | 2.64 / 6.54 |
| A–D control · Low | 4.23 / 5.25 / 5.57 | 7.04 | 4.27 | 11.09 | 3.38 / 4.27 |
| A–D cached · Low | 5.04 / 4.38 / 4.11 | 6.86 | 3.69 | 11.29 | 2.42 / 4.31 |

**Display check.** I first tried the control in Xvfb. The median of its
three p95 frame times was 40.63 ms, with 40.04 ms on the render thread
and 13.51 ms on the GPU. In KWin the same build gave 14.48 ms, 11.63 ms and
11.99 ms respectively. All rows above use KWin.

## Rebuild check

I used a disposable copy of North Gate. I added a native Landscape,
painted a rise and a hollow into its unlocked **Sculpt** layer and placed
a separate trestle at X 8.5, Z −64.5 with a 27° yaw. These checks used
the actual editor assets and save files.

1. [Replant](roadside-forest.md#preview-a-seed) with seed 992, update
   **Voxilian Relief**, save and reopen. Repeat with seed 45171.
   Both passes kept all 215 placed pieces, the trestle's ID and transform
   and the two layer IDs. All 358,408 samples on each layer matched the
   expected heights, including the 131 hand-edited samples. Applying the
   same seed again left the saved level byte-for-byte unchanged.
2. On the ground mesh used by the game, raise 217 vertices in a three-metre
   radius off the road. Repeat both seed changes and reload the source
   mesh. Its file stayed byte-identical to the edited version. I checked
   all 77,188 vertex positions.
3. Move the frame with the [import tool](roadside-import.md) to north
   edges Z −58, −56 and back to −57. The [route test](../unreal/Source/Voxilian/Private/NorthGateWorldTests.cpp)
   passed each time. Each move affected 102 parts and left the other 113
   in place. The restored draft and export matched the originals byte
   for byte.
4. Compare the [Godot and Unreal walks](roadside-forest.md#check-the-planting).
   Both clients agreed on 9,437,184 material samples and 36,456 directed
   steps, including 1,470 blocked steps. Each packaged variant returned
   to A after all 16 views. The seat stopped two forward steps.
5. Start from the level before placement. Recreate the kit and forest
   from the source assets. The 64 meshes matched the selected trial for
   Nanite state, material section counts and triangle counts at every
   LOD. All ten ground-cover meshes retained Preserve Area, 1 MiB minimum
   residency and the full fallback geometry. Reopening the level preserved
   19,545 instances in 25 groups and the 215 placed parts.

The test sculpts and trestle stayed in the disposable copy. The published
world is unchanged. The ridge is scenery. Shared movement still uses the
flat floor until [U9](unreal-implementation-plan.md#u9-walk-the-same-hill).
