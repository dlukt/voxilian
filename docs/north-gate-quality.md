# North Gate on Epic and Low

**Epic met the 1080p, 60 FPS budget on the RTX 5080.** The hardest
walk was the forest in night rain. Its highest frame p95 fell from
19.55 to 15.25 ms. The stall when turning into the waystation in
daylight fell from 1.46 seconds to 17.3 ms on the first visit.

**Minimum hardware remains open.** Low met its limits on the same
reference PC. Run [the kit](#run-the-kit-on-a-second-pc) on a physical
Linux PC with 6 GB VRAM and 16 GB RAM to check the 30 FPS target.
These numbers apply to the [North Gate draft](north-gate.md).
Repeat the check on the busiest route when the world grows.

- [Look at the road and benches](#visibility-on-both-walks)
- [Compare the first three minutes and the wet repeats](#frame-times-on-the-reference-pc)
- [Check the first turn and the longest frames](#first-visit-and-return)
- [Download measurements by minute](media/north-gate/quality-runs.csv)

## Run the kit on a second PC

Build with `bash tools/world_editor.sh package` on Linux. Copy the
[whole Linux directory](north-gate.md#standalone-linux-walkthrough)
to a writable location on a Linux x86-64 desktop with a Vulkan SM6
driver. Keep the executable bits. Bring Python 3.9 or newer and allow
2 GiB free for measurements. The kit includes the game, two launchers
per preset, a [short guide](../unreal/Tools/north_gate_linux.txt) and
the Python tools. It runs offline. The test needs immediate Vulkan
presentation. It stops if the compositor enforces a different mode.

From the copied directory, use the following commands on the **6 GB
VRAM, 16 GB RAM** machine. The first caps the manual visit at 30 FPS. Close the
game before the second command, which measures without a frame cap.

```sh
./Play-Low.sh -NorthGateTime=Night -NorthGateSky=Overcast -NorthGateWeather=Rain -ExecCmds="t.MaxFPS 30"
./Test-Low.sh
```

- During the visit check the gate, threshold, seat and return. Walk
  both approaches to the second bench and follow the wheel tracks past
  it to the fork. Repeat in daylight. Look for an unreadable route,
  sharp changes in detail, leaks under either roof and changes in where
  the player can walk. Use [the usual controls](north-gate.md#play-in-unreal).
- For a 1920 × 1080 desktop, pass `--fullscreen` as the first option
  to avoid the window borders. The profiler rejects a different viewport
  at startup or later in the walk. Close other demanding programs, keep
  the game visible and let it drive all six trips. Allow about 24 minutes.
  Use `Play-Epic.sh` and `Test-Epic.sh` for the reference PC.
- [The test](../unreal/Tools/review_linux.py) updates `results.txt` and
  `results.json` in a new directory under `Results/` after each trip.
  Keep logs, traces and driver caches local. Return `results.json`,
  the PC's installed RAM and VRAM, OS and the visual notes.
  `complete` means all six trips finished. Read each trip's `issues`
  and verify the actual device separately. Missing memory data leaves
  the corresponding check open.
- Check every minute against [the budgets](unreal-budgets.md#test-machines).
  To investigate a slow pass, repeat it separately with the
  [same measurement script](north-gate-profile.md#reproduce-a-pass)
  in `NorthGate/measure_linux.py`. Keep camera captures separate.

## What changed

Both [quality presets](../unreal/Config/DefaultScalability.ini)
keep the same world data, obstacle boxes, meshes, plant placements,
camera, lights and rain. [Play](../unreal/Tools/north_gate_linux.sh)
sets the eleven quality groups before Vulkan starts and leaves saved
preferences alone. Measurement uses a clean settings file for every
launch and checks the groups again at run time.

| Setting | Epic | Low |
|---|---|---|
| Directional virtual shadow bias, still and moving | −1.5 → +0.5 | 0 → +0.5 |
| Virtual shadow pages | 4,096 | 512 |
| Local light bias, still / moving | 0 / 1 | 1 / 2 |
| Indirect light and reflections | Lumen, software tracing | Skylight with distance field ambient occlusion, no Lumen |
| Sky multiplier | 1 | 0.125 → 0.45 |
| Texture pool | 1,000 MiB | 400 MiB |
| Texture streaming boost, anisotropy | 1, 8× | 0.3 → 1, 1× → 4× |

The [baseline](north-gate-profile.md) showed that rendering the
moving canopy into shadow maps cost more than the rain itself.
Coarser directional shadows reduce work across the forest. The lamps
keep their existing detail. On Low the old sky multiplier left wet
ground hard to read. Occlusion lets us lift the open road while keeping
the timberwork and forest floor in shade. Low can now stream four
textures per frame, up from one, so the ruts resolve sooner. The
per-texture fallback stays available if the pool fills.

## Visibility on both walks

At night on Low, the road used to be darker than the trees to its left.
The wheel tracks now lead the eye from the gate to the lit rest. Both
entrances and the front edge of each seat remain visible. At the fork
the forest to the side is deliberately dark. Low has less reflected
detail in the pools. The dark sections of the ruts stand out more
strongly as the camera turns. On Epic, the shafts of afternoon light still fall
across the second seat. The edges of leaf shadows are softer.

I compared the same patch of road and the trees beside it in the
original game PNGs. The numbers below are median screen luma on
**Low in night rain**, on a 0–255 scale. I used the encoded RGB values
with weights 0.2126, 0.7152 and 0.0722. Bounds start at the upper left
and exclude the right and bottom edges.

| View | Pixel bounds | Before | After |
|---|---|---:|---:|
| A · Road | (450, 729) to (849, 918) | 30.7 | 58.6 |
| A · Forest | (55, 280) to (385, 525) | 36.3 | 15.2 |
| Forest-08 · Fork | (615, 690) to (1310, 965) | 25.4 | 46.6 |

These are **packaged game captures**. I repeated 12 passes per build,
with four gate stops and 16 forest stops per pair of routes. The two
walks share A. I checked the 120 matching camera positions, including
the repeat at A. Each still follows 60 frames at the stop. I used a
fixed 30 Hz simulation for the images and capped the new captures at
30 FPS. The recorded walks include slow turns and pauses. Use the
separate timings below for performance. Select a frame to inspect the
1080p image.

To check only the waystation, run this from the unpacked Linux
directory. Add `-NorthGateForest` to check the second bench and fork.
Use a new output directory for each run.

```bash
shots=$(mktemp -d)
./Play-Low.sh -UserDir="$shots" -NorthGateRun=Capture -NoVSync \
  -NorthGateTime=Night -NorthGateSky=Overcast -NorthGateWeather=Rain \
  '-ini:Engine:[/Script/Engine.Engine]:bUseFixedFrameRate=True,[/Script/Engine.Engine]:FixedFrameRate=30.0' \
  -ExecCmds="t.MaxFPS 30"
echo "$shots/Saved/Screenshots/Linux"
```

| Stop | Before | After |
| --- | --- | --- |
| A · Low, night rain | [![Wheel tracks between two pools of light before tuning](media/north-gate/quality-tracks-old.webp)](media/north-gate/quality-tracks-old.webp) | [![Wheel tracks between two pools of light after tuning](media/north-gate/quality-tracks.webp)](media/north-gate/quality-tracks.webp) |
| Forest-08 · Low, day rain | [![Both branches in the rain before tuning](media/north-gate/quality-low-fork-old.webp)](media/north-gate/quality-low-fork-old.webp) | [![Both branches in the rain after tuning](media/north-gate/quality-low-fork.webp)](media/north-gate/quality-low-fork.webp) |
| Forest-14 · Epic, dry | [![Dappled shadow across the second bench before tuning](media/north-gate/quality-canopy-old.webp)](media/north-gate/quality-canopy-old.webp) | [![Dappled shadow across the second bench after tuning](media/north-gate/quality-canopy.webp)](media/north-gate/quality-canopy.webp) |

| Stop | Epic | Low |
| --- | --- | --- |
| B · Night rain | [![Lamp above the step and the two posts on Epic](media/north-gate/quality-epic-door.webp)](media/north-gate/quality-epic-door.webp) | [![Lamp above the step and the two posts on Low](media/north-gate/quality-low-door.webp)](media/north-gate/quality-low-door.webp) |
| C · Night rain | [![Edge of the seat against the plank floor on Epic](media/north-gate/quality-epic-seat.webp)](media/north-gate/quality-epic-seat.webp) | [![Edge of the seat against the plank floor on Low](media/north-gate/quality-low-seat.webp)](media/north-gate/quality-low-seat.webp) |
| Forest-11 · Night rain | [![Second shelter on the way home on Epic](media/north-gate/quality-epic-rest.webp)](media/north-gate/quality-epic-rest.webp) | [![Second shelter on the way home on Low](media/north-gate/quality-low-rest.webp)](media/north-gate/quality-low-rest.webp) |
| Forest-05 · Dry day | [![Seat under the open roof on Epic](media/north-gate/quality-epic-bench.webp)](media/north-gate/quality-epic-bench.webp) | [![Seat under the open roof on Low](media/north-gate/quality-low-bench.webp)](media/north-gate/quality-low-bench.webp) |
| Forest-08 · Day rain | [![Wheel tracks at the fork on Epic](media/north-gate/quality-epic-fork.webp)](media/north-gate/quality-epic-fork.webp) | [![Wheel tracks at the fork on Low](media/north-gate/quality-low-fork.webp)](media/north-gate/quality-low-fork.webp) |

## Frame times on the reference PC

Both launchers completed the forecourt and forest routes in each
weather condition. All **36 timed minutes** met the p95, p99 and
memory limits on this PC. Individual frames can still be slower. See the
[worst frames during the return visit](#where-the-time-went).

Frame p95 in milliseconds, with fresh driver caches. The old columns
show the range across the original three minutes. The new columns
give minutes 1, 2 and 3 in order. The Epic limit is 16.7 ms and the
Low limit is 33.3 ms.

| Walk | Epic before | Epic now | Low before | Low now |
|---|---:|---:|---:|---:|
| Gate · dry day | 14.33–14.40 | 10.96 / 10.41 / 10.47 | 6.18–6.34 | 6.23 / 6.24 / 6.23 |
| Gate · day rain | 15.02–15.81 | 11.37 / 11.43 / 11.39 | 6.27–6.30 | 6.31 / 6.31 / 6.32 |
| Gate · night rain | 16.35–16.58 | 12.13 / 12.08 / 12.06 | 6.92–6.96 | 6.93 / 6.93 / 6.95 |
| Forest · dry day | 18.46–18.56 | 13.54 / 13.21 / 13.99 | 8.15–8.21 | 8.20 / 8.13 / 8.23 |
| Forest · day rain | 19.58–19.63 | 14.10 / 14.29 / 13.89 | 8.12–8.30 | 8.41 / 8.26 / 8.18 |
| Forest · night rain | 19.12–19.55 | 15.13 / 14.99 / 14.64 | 8.31–8.41 | 8.42 / 8.70 / 8.46 |

### Repeat the wet forest walks

I started the game twice more for each wet forest walk and preset.
Each row includes the first process above, for nine timed minutes.
Even the slowest new Epic minute in daytime rain (14.56 ms) was
faster than the best of the [earlier measurements](media/north-gate/weather-runs.csv)
with every feature enabled and a fresh cache (19.57 ms). The ranges
also separated at night, 14.30–15.25 ms now against 17.93–19.55 ms
before. On Low the brighter track and higher texture settings cost
a little in the afternoon. At night the new times fell within the
previous variation.

Times are in ms. The two peaks include startup. VRAM includes all
other applications and the desktop.

| Follow-up | Starts | Warm minutes | p95 range | p99 range | Highest RAM / VRAM |
|---|---:|---:|---:|---:|---:|
| Epic · day rain | 3 | 9 | 13.69–14.56 | 16.68–16.89 | 2.70 / 5.73 GiB |
| Epic · night rain | 3 | 9 | 14.30–15.25 | 17.12–17.65 | 2.72 / 5.80 GiB |
| Low · day rain | 3 | 9 | 8.16–8.41 | 10.71–10.91 | 2.63 / 3.76 GiB |
| Low · night rain | 3 | 9 | 8.42–8.70 | 10.83–11.10 | 2.64 / 3.82 GiB |

## First visit and return

The long pause in daylight used to occur as the local lights entered
view. The [pipeline trace](north-gate-profile.md#which-pass-stalled)
identified a missing compute pipeline for projecting virtual shadows.
The new Linux cook resolved 400 unique pipeline states. Unreal filtered
out two `FTSRRejectShadingCS` variants for possible unsupported device
features. The game queued 85 graphics and 313 compute pipelines before
the walk. All 398 had matching shaders.

Here are the longest frames in ms during the first turn toward the
door (steps 29–65) and at the fork (711–735). I used a new settings
directory even when reusing the matching driver's cache.

| Dry day, first turn | Before, fresh | Now, fresh | Now, cached |
| --- | --- | --- | --- |
| Entrance · Epic | 1,461.1 | 17.3 | 16.4 |
| Entrance · Low | 1,376.8 | 10.5 | 10.8 |
| Fork · Epic | 606.2 | 17.8 | 15.2 |
| Fork · Low | 475.4 | 11.2 | 11.2 |

### Where the time went

Across all 32 launches, starting the game and reaching A took
**5.06–5.71 seconds** with empty driver caches and **2.14–2.34 seconds**
with the matching cache. The engine's CSV counters recorded pipeline
creation hitches during startup. None fired on the first tagged lap
or in a timed minute. Five fresh Epic launches still had one frame
over 50 ms at step 1, just as the walker started. The longest took
59.12 ms. Loading time and first movement both matter.

The repeat visit to the waystation in night rain used to exceed the
Epic p95 limit in two minutes. It now measured **12.11 / 12.54 / 12.68
ms**. It also produced the longest individual timed frame, **59.38 ms**
at step 154 of minute 1, turning by the bench. The render thread recorded
53.55 ms and the GPU 8.29 ms. The data does not pinpoint the cause.
Track this separately from pipeline creation. On Low the longest timed
frame was 38.95 ms, approaching the fork at night, step 528 of minute 2.

| All launches on the RTX 5080 | Epic | Low |
|---|---:|---:|
| Timed minutes | 48 | 48 |
| Timed frames | 300,438 | 523,971 |
| Highest frame p95 / p99, ms | 15.25 / 17.81 | 8.70 / 11.10 |
| Highest game / render / GPU p95, ms | 1.16 / 12.66 / 12.59 | 0.93 / 7.06 / 6.31 |
| Timed frames longer than 1/30 s | 9 | 5 |
| Peak game RAM, GiB | 2.72 | 2.64 |
| Peak device VRAM, MiB | 6,752 | 4,100 |

All 96 minutes met both timing limits. All 32 launches stayed
within their memory limits. Device VRAM before launch ranged from
1,404 to 1,749 MiB. The [Vulkan buffer warnings](north-gate-weather.md)
at shutdown remain open. There were five per Low exit, six on dry
Epic walks and seven on wet Epic walks.

## Review conditions

I tested `f393cb97231d95720677aa0d0888c64058638d65` on
31 December 2026 and 1 January 2027.
The [previous build](north-gate-profile.md#test-conditions) was `35358d2`.
Both use UE 5.9.0 Development for Linux x86-64, the [same North Gate
draft](../worldbuilding/north_gate.json) at `9aa94e2` and classic terrain.
The world v1 snapshot is `26d9736366cabfb0749430c53bbe0482abe66cc4`
(SHA-1). The site check found 215 unchanged pieces, forest seed 45171
and no moves. Godot and Unreal still agree on the route and the blocked
step at D. The two benches, the full width of the road and the return
from the fork use the existing collision.

I built from a clean clone and extracted the archive outside the checkout.
The 45 files matched their checksums. For the timed walks I used the
reference i9-14900K, 125 GiB RAM, RTX 5080 with 16,303 MiB VRAM,
driver 620.85.02 and Arch Linux. Vulkan SM6 presented immediately
under XWayland with DRI3 on a separate KWin desktop. The game could
not access the network, engine installation or source trees.

The primary runs used the two `Test` launchers, six processes each.
I repeated the four wet forest cases twice and checked all twelve
primary cases once with a copied cache. The [individual
measurements](unreal-budgets.md#repeat-the-measurement) use the same
Python driver. The game rendered at 1920 × 1080 with TSR at 100% scale.
I disabled dynamic resolution, hardware ray tracing, VSync, frame
generation, the frame cap and audio. The [camera](unreal-implementation-plan.md#the-reference-walk)
stays at 1.65 m with a 90° field of view, fog scale 1 and EV offset 0.
I used the [preset exposure](north-gate-time.md). Dry afternoon uses
the AfterRain sky. Both wet walks use Rain and Overcast with the clock
fixed at Afternoon or Night.

I kept the cold start and first lap separate and retained every
frame of each following minute. Each process had a private settings
directory. Fresh runs started with empty driver cache directories.
Cached runs copied only the matching launch's driver cache. OS file
caches could be warm. Linux `VmHWM` gives the game's peak resident
memory. `nvidia-smi` samples total device VRAM including the desktop
every 100 ms. The two meters cover startup through exit.

The [CSV](media/north-gate/quality-runs.csv) uses the [same columns
and route codes](north-gate-profile.md#coverage-and-open-checks) as the
baseline. Group 0 covers startup and warm-up. Groups 1–3 are the three
timed minutes. The suffix `repeat` marks a new launch with a fresh
cache. The suffix `cached` marks a copy of the previous driver cache.
The location and thread columns
describe the longest frame in each group. Each percentile uses
nearest rank within that minute. CPU and GPU timings overlap. Of the
1,023,212 frames I checked, 824,409 belong to the timed minutes.
Raw traces stay in `build/north-gate/u6/t4/measure-<case>/`.

## Refresh the Vulkan cook input

The [Linux configuration](../unreal/Config/Linux/LinuxEngine.ini)
keeps automatic material preparation. It replaces the engine-wide
startup pass over global shaders with the recorded set for this walk.
The light grid uses compiled variants so the cook can identify the
one needed when the first local light enters view.
[The selected list](../unreal/Build/Linux/PipelineCaches/Voxilian_SF_VULKAN_SM6.spc)
contains stable names, permutations and render state. Each cook
resolves them against its own shader library. Keep recordings, shader
keys, compiled pipelines and driver caches local.

Refresh the list after changing materials, passes or the engine. A new
view can use a pipeline these walks never needed. Repeat the check on
other maps before expanding coverage. Use the editor and shader keys
from the same clean Linux cook. From the repository root, set `game`
to the absolute path of the new Linux directory. Skip the existing list
while recording.

```bash
set -eu
out=$(mktemp -d)
echo "$out"
keys="$PWD/unreal/Saved/Cooked/Linux/Voxilian/Metadata/PipelineCaches"
editor="${UE_ROOT:-/opt/unreal-engine}/Engine/Binaries/Linux/UnrealEditor-Cmd"
for tier in Epic Low; do
  for trip in gate forest; do
    route=()
    if [[ $trip == forest ]]; then route=(-NorthGateForest); fi
    for scene in dry rain night; do
      clock=Afternoon
      sky=Overcast
      rain=Rain
      if [[ $scene == night ]]; then clock=Night; fi
      if [[ $scene == dry ]]; then sky=AfterRain; rain=Dry; fi
      "$game/Play-$tier.sh" -UserDir="$out/$tier-$trip-$scene" -logPSO \
        -RenderOffscreen -unattended -NoAnalytics -nosound -benchmark -fps=30 \
        -NorthGateRun=Capture "${route[@]}" "-NorthGateTime=$clock" \
        "-NorthGateSky=$sky" "-NorthGateWeather=$rain" \
        '-ini:Engine:[ConsoleVariables]:r.ShaderPipelineCache.OnlyOpenUserCache=1'
    done
  done
done
"$editor" "$PWD/unreal/Voxilian.uproject" -run=ShaderPipelineCacheTools Expand \
  "$out"/*/Saved/CollectedPSOs/*.rec.upipelinecache "$keys"/*SF_VULKAN_SM6.shk \
  "$out/Voxilian_SF_VULKAN_SM6.spc" -nullrhi -unattended -NoAnalytics \
  -nosound -nosplash -nop4 -NoLiveCoding -nowrite -stdout -FullStdOutLogOutput
```

Check for twelve completed walks, review the new list, replace the
`.spc` file, then repackage. The packaging script checks for the cooked
file. The [profiler](../unreal/Tools/measure_linux.py) checks for a
nonempty list with no missing shaders at launch. Repeat both turns
with empty driver caches before accepting the change.
