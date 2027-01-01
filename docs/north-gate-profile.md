# Frame times on the forest road

**U6-T3 · Before tuning.** In the first series on the RTX 5080,
the short walk to the waystation bench met both Epic frame-time
limits in all nine timed minutes. On the [forest walk](roadside-geometry.md#compare-the-same-walk)
**all nine Epic minutes missed the 16.7 ms p95 target**. The slowest
p95 was 19.63 ms in daylight rain, followed by 19.55 ms at night. Even
the dry forest took at least 18.46 ms. The follow-up in daytime rain reached 20.57 ms.
Keep both wet runs for tuning.

Low on this PC met both timing limits in all 18 minutes. The slowest
p95 was 8.41 ms in the forest at night. **The physical 6 GB VRAM,
16 GB RAM test is open.** See the [budgets](unreal-budgets.md#test-machines)
and [results for each minute](media/north-gate/weather-runs.csv). Compare
these measurements with [the tuned build](north-gate-quality.md).

## Two walks in three kinds of weather

The first 12 launches gave 306,057 timed frames. Times are in ms.
Each p95 belongs to a separate minute. The GPU column gives the median
of the three GPU p95 values. The last column includes startup, and
device memory includes the desktop.

| Walk · preset | p95 × 3 | Highest p99 | GPU p95 | Longest warm frame · step | Peak RAM / VRAM (GiB) |
|---|---|---:|---:|---|---|
| A–D · day · Epic | 14.33 / 14.39 / 14.40 | 17.38 | 13.75 | 43.20 · 52 | 3.66 / 4.93 |
| A–D · day rain · Epic | 15.74 / 15.02 / 15.81 | 19.54 | 14.42 | 27.28 · 15 | 3.72 / 5.58 |
| A–D · night rain · Epic | 16.58 / 16.38 / 16.35 | 19.44 | 15.65 | 27.88 · 14 | 3.77 / 5.16 |
| Forest · day · Epic | 18.46 / 18.56 / 18.50 | 21.57 | 17.29 | 27.26 · 671 | 3.67 / 4.87 |
| Forest · day rain · Epic | 19.63 / 19.58 / 19.60 | 23.09 | 17.73 | 28.24 · 669 | 3.58 / 5.05 |
| Forest · night rain · Epic | 19.12 / 19.55 / 19.47 | 23.15 | 17.52 | 26.89 · 41 | 3.70 / 5.01 |
| A–D · day · Low | 6.18 / 6.34 / 6.28 | 8.68 | 5.37 | 11.98 · 399 | 3.60 / 2.85 |
| A–D · day rain · Low | 6.27 / 6.30 / 6.27 | 8.84 | 5.40 | 12.40 · 21 | 3.53 / 2.88 |
| A–D · night rain · Low | 6.92 / 6.96 / 6.94 | 9.66 | 5.96 | 12.84 · 21 | 3.56 / 2.92 |
| Forest · day · Low | 8.15 / 8.20 / 8.21 | 10.29 | 6.49 | 13.12 · 671 | 3.55 / 2.87 |
| Forest · day rain · Low | 8.15 / 8.30 / 8.12 | 10.18 | 6.41 | 14.56 · 666 | 3.53 / 2.87 |
| Forest · night rain · Low | 8.40 / 8.41 / 8.31 | 10.35 | 6.35 | 13.26 · 80 | 3.50 / 2.84 |

On Epic in the forest by day in rain, median game thread p95 was 1.14 ms,
render thread 18.36 ms and GPU 17.73 ms. The GPU alone exceeded the
time available. On the night return the expensive views included the
turn back from the fork and the trees beyond the forecourt. The
43.20 ms frame on the dry A–D walk was a single warm spike turning
toward the door. It stays in the sample. No warm run in the table
reported a pipeline creation hitch over 20 ms or a pending texture
stream-in request at a sampled update.

## What costs time

For the night forest I repeated the complete scene three more times
per preset, interleaved with controls. Each launch has three warm
minutes. Take the median p95 within a launch first. The four complete
launches give a range for normal variation. Each single change below
has one launch. The GPU column uses the same calculation on GPU times.

| Night rain · forest | Epic p95 | Epic GPU p95 | Low p95 | Low GPU p95 |
|---|---:|---:|---:|---:|
| Complete scene, four launches | 18.02–19.47 | 16.20–17.52 | 7.97–8.60 | 5.69–6.35 |
| Remove direct shadows | 12.09 | 9.71 | 4.84 | 3.24 |
| Hide vegetation | 12.46 | 9.25 | 5.27 | 3.58 |
| Disable Lumen diffuse light | 17.54 | 15.85 | Already off | Already off |
| Load textures without streaming | 20.09 | 18.27 | 8.46 | 6.73 |
| Hide only falling drops | 18.66 | 16.81 | 8.48 | 6.47 |
| Dry weather under the same sky | 18.40 | 16.56 | 8.27 | 5.94 |

**Shadows and vegetation.** Both changes take Epic below the limit.
Removing diffuse GI alone leaves Epic above it. The rain controls fall
inside the variation between complete launches. Keep the lamp colour,
wet road and falling drops while tuning.

**Why the differences overlap.** I also hid vegetation and disabled
shadows together. In rain at night that gave 10.89 ms on Epic and
3.77 ms on Low. For a second check I used the most expensive primary
pass, the Epic forest in daytime rain.

| Daytime rain · Epic | Shadows on | Shadows off | Difference |
|---|---:|---:|---:|
| Full planting | 20.01 | 12.18 | 7.83 |
| Plants hidden | 12.52 | 10.85 | 1.67 |

The table shows median frame p95 in a new series of four launches.
With the plants hidden, switching off shadows saved much less. The
first place to look is the work to redraw plant shadows, especially
when wind moves the crowns. The exact difference also includes
changes in visibility, light and GPU load between runs.

**Texture streaming.** In the four complete night passes per tier,
Unreal requested up to 50.53 MiB of mips on Epic and 35.81 MiB on Low.
The pools were 1,000 and 400 MiB. The CSV's render asset streaming
update averaged 0.0030–0.0033 ms per frame on Epic and
0.0027–0.0029 ms on Low across the warm minutes. That counter covers
the update, excluding any cost elsewhere in rendering or loading.
The controls with streaming disabled had no such updates and showed no
reliable gain. The desktop changed during the tests. For example, Epic
started with 1,434 MiB in use and peaked at 6,575 MiB with streaming
off. In the next complete launch it started at 1,674 MiB and peaked at
6,219 MiB. Keep total VRAM and the idle reading together.

## Check the changes in the image

These are packaged Epic captures in rain at night. Each right-hand image
changes only the indicated setting. The camera, light rig and 30 Hz
capture clock match. The route and bench checks pass in every view.

| A · Full scene | A · Without foliage |
|---|---|
| ![Road between trees at A](media/north-gate/profile-fullA.webp) | ![Road and distant rest with the same rocks but no trees](media/north-gate/profile-foliageA.webp) |

| B · Full scene | B · Without Lumen diffuse light |
|---|---|
| ![Lantern and warm oak frame around the bench](media/north-gate/profile-fullB.webp) | ![Paler bench and roof with more light from the unoccluded sky](media/north-gate/profile-giB.webp) |

The plant control opens a view to the far rest, so its time difference
includes changes to occlusion and shadows. Disabling diffuse GI leaves
the lamp on, but the cooler sky washes across the back wall. An extra
millisecond saved this way would have a visible cost at the entrance.

## First-use stalls

I replayed each dry and night route with its own driver cache. The turn
column compares the same steps on the first lap. The final column shows
the longest frame anywhere in the first lap, starting at the first
tagged view. All times except launch are in ms.

| Walk · light · preset | Launch to A, fresh → cached (s) | Turn, fresh → cached | Whole first lap, worst fresh → cached |
|---|---|---|---|
| A–D · day · Epic | 5.17 → 2.97 | 1,461 → 21 | 1,461 → 85 |
| A–D · day · Low | 4.43 → 2.79 | 1,377 → 12 | 1,377 → 38 |
| Forest · day · Epic | 4.72 → 3.00 | 606 → 24 | 606 → 82 |
| Forest · day · Low | 4.66 → 3.09 | 475 → 12 | 496 → 30 |
| A–D · night rain · Epic | 4.63 → 3.24 | 171 → 24 | 479 → 93 |
| A–D · night rain · Low | 4.84 → 2.74 | 169 → 11 | 467 → 33 |
| Forest · night rain · Epic | 4.90 → 3.13 | 23 → 24 | 575 → 95 |
| Forest · night rain · Low | 4.58 → 2.87 | 11 → 11 | 427 → 29 |

Look at steps 29–65 for the turn from B toward the entrance and 711–735
for the turn back at the fork. The worst spikes were at steps 59–60 and
721–722 in daylight. At night the first view at A took longer than
either turn. **The startup issue remains open.** A repeat visit helps
the stalls, but the cached night walk to the waystation still missed the
Epic p95 limit twice (16.88 and 16.73 ms). Recheck that route after
tuning as well as the forest.

### Which pass stalled

I made six additional instrumented launches. To inspect one, add
`--diagnostics` to a fresh launch. This enables Unreal GPU pass counters
(`r.GPUCsvStatsEnabled 1`) and verbose `LogPSOHitching` messages.
Use the CSV frame number in the log to find the corresponding turn
and the nearby frame times. Keep these traces separate from budget runs.
A pipeline state object (PSO) tells the driver how to run a particular
combination of shaders and render state. Several creations can run in
parallel. Their summed durations can exceed the elapsed frame time.

- At the **daytime entrance**, the Low trace reported a missed compute
  PSO in `VirtualShadowMapProjectionMaskBits` taking 1,481 ms. The
  nearby frame at step 59 took 1,478 ms. The same pass had a 1,433 ms
  miss on Epic and another at the **forest turn** (704 ms).
  In daytime rain the first visit to the fork still stalled for
  641 ms with the plants hidden. With shadows off, the worst first-lap
  frame was back at A.
- On the **night walk** the Epic entrance turn had a shorter 169 ms
  light-grid stall. Both night forest traces recorded their longest
  first-lap frame at A.
- The night forest's median p95 GPU time for `ShadowDepths` alone was
  8.17 ms on Epic and 3.11 ms on Low. For comparison, the same traces
  gave 1.36 and 1.42 ms for the Nanite visibility buffer. These counters
  help choose what to tune. They overlap other passes.

The diagnostic launches covered both forest profiles at night, the
Epic forest by day, both daytime entrance profiles and the Epic entrance
at night. Inspect `Saved/Profiling/CSV` and `game.log` together. The
engine reports if a pipeline was missed or requested too late. In the
recorded game the runtime threshold was 20 ms, with PSO precaching and
the shader pipeline cache both enabled.

## Reproduce a pass

Use [the Linux package and measurement setup](unreal-budgets.md#repeat-the-measurement)
from the same revision. Copy `measure_linux.py` next to `Linux/` outside
the checkout. Each command needs a new output directory. For example,
to separate first-use pipeline work from the cost of walking in rain,
run the same scene twice.

```sh
python3 measure_linux.py Linux --scene night-rain --forest --out first
python3 measure_linux.py Linux --scene night-rain --forest --out second --cache-from first
```

The second launch copies just `first/cache/` before starting the timer.
Both launches have their own user settings and CSV. The first uses
empty driver cache directories. The OS may already have the game files
in memory. Omit `--forest` for the short walk. Add `--low` on **both**
sides of a Low comparison. See [the per-run data](media/north-gate/weather-runs.csv)
for the scene, route, preset, cache state and any omitted feature.

| `--scene` | Time | Sky | Weather |
|---|---|---|---|
| `day` | Afternoon | AfterRain | Dry |
| `day-rain` | Afternoon | Overcast | Rain |
| `night-rain` | Night | Overcast | Rain |
| `after-rain` (default) | Afternoon | AfterRain | AfterRain |

The three independent settings matter. For example, comparing `day`
to `night-rain` changes the light as well as the water. Use a single
`--without` option on a rainy pass to measure one change at a time.
Compare against a fresh run of the same preset and scene.

| Option | Difference from the complete scene |
|---|---|
| `--without shadows` | Set `r.ShadowQuality 0` for the walk. The lights stay on. |
| `--without gi` | Disable Lumen diffuse indirect light with `r.Lumen.DiffuseIndirect.Allow 0`. Keep the reflection setting. Low already disables both. |
| `--without foliage` | Hide the 18,518 tree, shrub, fern and grass instances. Leave the 1,027 other instances, kit, active wind parameters and movement grid in place. |
| `--without foliage+shadows` | Apply the two controls together to check how much of the shadow work goes away when the trees and ground cover are hidden. |
| `--without streaming` | Start with `-NoTextureStreaming`. This changes mip residency and memory pressure as well as streaming work. Nanite geometry still streams. |
| `--without streaks` | Hide the shower mesh. Keep its updates, gusts, darkening, roof mask and pools. |
| `--without rain` | Switch the weather to Dry under the same overcast sky. Keep the time, lamps and material graphs. |

The custom forest uses instanced static meshes. Changing Unreal's
foliage density setting would miss those groups. The two visibility
switches in [NorthGateWeather](../unreal/Source/Voxilian/Private/NorthGateWeather.cpp)
are for Development builds. Use `-NorthGateNoFoliage` or
`-NorthGateNoStreaks` on a separate [capture](north-gate-weather.md)
to see their effect. The profiler checks the sky, time, fog, exposure,
weather, renderer settings and visibility logs before accepting the CSV.

## Test conditions

I packaged UE 5.9.0 Development for Linux x86-64 at `35358d2` on
31 December 2026. The external Python tool at `e497fe9` adds the
two-switch check and optional diagnostics to the original script.
All runs use the same binary and [same draft](../worldbuilding/north_gate.json),
classic terrain, forest seed **45171**, 215 pieces and world v1 snapshot
`26d9736366cabfb0749430c53bbe0482abe66cc4` (SHA-1). The reference PC
ran Arch Linux 7.3.11, i9-14900K, 125 GiB RAM and an RTX 5080 with
16,303 MiB VRAM, driver 620.85.02. The package ran alone in a separate
KWin session with XWayland and DRI3. Network, engine installation and
source trees were unavailable to the game.

I used Vulkan SM6 with immediate presentation, 1920 × 1080 at 100%,
TSR and no dynamic scaling, frame cap, VSync, frame generation,
hardware ray tracing or sound. The camera stayed at 1.65 m and 90°
with the [preset exposure](north-gate-time.md), fog scale 1 and EV
offset 0. Epic used shadow quality 5, software Lumen diffuse light
and reflections. Low used direct shadows at 2, the unoccluded sky at
0.125 and no Lumen. Both enabled virtual shadow maps. Images and timed
walks came from separate launches.

- Group 0 covers launch and a full untimed lap. Each of groups 1–3
  covers 60 seconds. The short route uses three 20-second laps per
  minute. The forest route uses one minute-long lap, including the
  turn at the fork. Both routes return to A.
- Every timed frame counts. Each p95 or p99 is the nearest rank from
  that run. Game, render and GPU times overlap. Adding them would
  overstate the frame time. See the [limits](unreal-budgets.md#test-machines).
- Peak process RAM comes from Linux `VmHWM`. Peak device VRAM includes
  the desktop. I sampled every 100 ms using `nvidia-smi` and recorded
  idle usage before each launch. These peaks cover startup too.
- Frame positions are the profiler's `GateStep` within the lap and
  X, Z in metres. Loading frames have no walk coordinates. In the CSV,
  `lap1_*` refers to the first tagged lap. The pipeline times alongside
  it belong to that lap's worst frame. The counts come from Unreal's
  graphics and compute PSO hitch counters. Blank optional fields mean
  the profiler did not publish the counter.

## Coverage and open checks

The [results CSV](media/north-gate/weather-runs.csv) contains **43 launches**,
each with a startup group and three timed minutes. This includes the
12 initial comparisons, 8 cache checks and 23 launches to isolate
costs and repeat the complete scene. There were 1,149,795 timed frames.
The six verbose GPU traces and seven four-stop capture passes are
separate. The first three parts of a case name are the route (`g` gate
or `f` forest), tier (`e` Epic or `l` Low) and scene (`d` dry afternoon,
`w` afternoon rain or `n` night rain). The suffix names the repeat,
cache copy or omitted feature. Local traces live under
`build/north-gate/u6/t3/measure-<case>/`.

All 43 runs returned to A after 4,000 or 4,800 ticks. The packaged
game also passed 11 automation tests and an offline extraction and
capture check. The site check reported 215 unchanged pieces, with no
manual planting changes. The world export and the published atlas
are unchanged.

Idle device memory ranged from 627 to 1,869 MiB. The highest totals
in use were 6,599 MiB on Epic and 4,442 MiB on Low. The
[Vulkan buffer warnings](north-gate-weather.md) at shutdown persist
in all 43 logs, five per Low launch and six or seven per Epic launch.
Keep investigating their lifetime before release. Leave the minimum
machine check open until a physical run meets both time and memory limits.
