# North Gate performance and asset budgets

These are engineering targets for the [reference walk](north-gate.md#site-plan).
The [Linux greybox baseline](#linux-greybox-baseline) covers the first
standalone build on the reference PC. The [U4 comparison](north-gate-review.md)
measures the waystation with and without art. The [U5 comparison](roadside-geometry.md#frame-cost-in-motion)
covers the second shelter and the forest. The [weather tests](north-gate-profile.md)
measure day, rain and night in the same game and isolate the cost of
five rendering features. The [preset comparison](north-gate-quality.md)
repeats those walks after tuning.

The [current profiles](../unreal/Config/DefaultScalability.ini) reduce the
resolution of the moving canopy's shadows. Low uses distance field
occlusion to keep the roof and the open road distinct. Use the same
profile for the lit scene and its greybox control. The historical U2
measurements below used the original engine defaults.

## Test machines

The first build targets **Linux x86-64 only**, using Vulkan SM6. Measure
both profiles at **1920 × 1080 with 100% render scale**. The frame-time
and memory limits below are engineering budgets for those tests.

| Profile | System RAM | VRAM | Preset | Target | p95 / p99 limit | Peak game RAM | Peak device VRAM |
|---|---:|---:|---|---:|---|---:|---:|
| Reference PC | 125 GiB visible | 16 GB | Epic | 60 FPS | 16.7 / 33.3 ms | 8 GiB | 12 GiB |
| Minimum | 16 GB | 6 GB | Low | 30 FPS | 33.3 / 66.7 ms | 6 GiB | 5 GiB |

On 29 December 2026 the reference PC ran Arch Linux on a Core i9-14900K
(32 logical CPUs) and a GeForce RTX 5080. It reported 131,033,312 KiB
of system memory and 16,303 MiB of graphics memory with
NVIDIA driver 620.85.02. The [four editor captures](north-gate.md#blockout-captures)
use this PC. Record the CPU and GPU model of a physical 16 GB / 6 GB test
machine before claiming minimum support. A Low run on the reference PC
can check settings but cannot establish performance on that machine.

## When to profile

Use focused tests while building the world. Check a movement rule
against the shared fixtures and inspect a visual change from the
affected stops with a frame cap. For a new hitch, start with the one
scene and turn that reproduce it.

Reserve the uncapped suite for a performance review. It occupies the
GPU for about 24 minutes per preset. The U6 results describe this
stretch of road on the tested machine. Revisit the limits on the
busiest route as the world fills in and again on release hardware.
The extra cache, feature and diagnostic comparisons in U6 answer
specific questions about this scene. Most changes need only the
short check.

## Standalone acceptance

Disable dynamic resolution, VSync, frame generation and the frame cap
during measurement. Report any upscaler, ray tracing and lighting changes
alongside the preset. Keep screenshots and profiling runs separate.

1. Launch the packaged Development build outside the checkout with the
   editor and build tools closed. Record first launch to controllable A,
   cache state, shader work and the worst hitch separately.
2. Warm up with one round trip. Then record **three 60-second runs**.
   Begin each at A facing north. Walk to B, turn east, pass C, try to
   walk through the bench at D, turn slowly and return via C and B.
   Turn north at A and repeat until the minute ends. Use normal walking
   speed, the same view settings and the same classic draft throughout.
3. Keep every frame in the timed interval, including stalls. Sort the
   frame times and use one-based rank `ceil(p × frame count)` for each
   percentile. Report each run separately. Each must meet both limits
   for its [profile](#test-machines). Record the longest frame, its location and
   what the player was doing.
4. Record game thread, render thread and GPU times separately. Inspect
   the slow frames before choosing an optimization. Retest the same route
   and compare the change with the spread across runs.
5. From process start through the final return, record the game process
   peak resident memory and peak total dedicated
   GPU memory in use. Include the desktop in the VRAM figure and note the
   idle value. Record sampling interval and tools. Missing timing or
   memory data leaves the corresponding check open.

### Repeat the measurement

For all six trips use [the test kit](north-gate-quality.md#run-the-kit-on-a-second-pc).
For individual trials, copy the [Linux package](north-gate.md#standalone-linux-walkthrough)
and [measurement script](../unreal/Tools/measure_linux.py) to an empty directory
outside the checkout. Use Python 3 and a graphical session that can fit a
1920 × 1080 window with borders. Run each command once, with a new output
directory for every launch.

```sh
python3 measure_linux.py Linux --out epic
python3 measure_linux.py Linux --out grey-epic --greybox
python3 measure_linux.py Linux --out low --low
python3 measure_linux.py Linux --out grey-low --greybox --low
```

The two `--greybox` runs force all the boxes to render. Use the same
package for all four runs. Compare the `snapshot` values before
interpreting the differences. The script writes the requested preset
to a fresh GameUserSettings.ini inside each output directory. It checks
the scalability groups before Vulkan starts and the settings at run time.
Setting Low only with `-ExecCmds` would allocate Epic resources first.
The [first comparison](north-gate-review.md#startup-and-memory) shows
the impact. The script also rejects automatic fallback, a changed sky
or a missing revision. For older packages use the matching script from
their revision.

Each launch above drives ten laps and closes automatically. The script checks
the reported resolution, return to A, elapsed times and CPU/GPU samples.
Find the measurements in `summary.json`, the engine log in `game.log`
and the original Unreal CSV in `Saved/Profiling/CSV` under each output
directory. Group 0 includes startup and one lap. Groups 1–3 each cover
three laps. `GateStep` is the step within a 400-tick lap, `GateX` and
`GateZ` are the walking position in metres.

For the [additional forest test](roadside-geometry.md#compare-the-same-walk),
append `--forest` and choose a new output directory. This uses one
1,200-tick lap per group, four laps in total. Check `route` in the
summary before comparing results. Keep the two routes separate.

For the [weather passes](north-gate-profile.md#reproduce-a-pass), append
`--scene day`, `--scene day-rain` or `--scene night-rain`. With no scene
option the game uses damp afternoon light. The measurement script
records the selected time, sky, weather, feature control, cache state
and worst frame of the first tagged lap. Use a matching package and
an empty cache for each side of a feature comparison.

The script polls Linux `VmHWM` and samples total GPU memory with
`nvidia-smi` every 100 ms. Select the rendering device with `--gpu`
if it differs from NVIDIA device 0. Check `gpu-mib.txt` for sampling gaps.
The kit can also read a single Linux DRM device that exports total
and used VRAM. Check the vendor and device IDs against the Vulkan
renderer. For missing or ambiguous readings, use the device vendor's
monitor and record the interval, idle reading and peak separately.
Leave the memory check open until the readings are available.
Keep raw traces under `build/` or the project's `Saved/` folder.

## Linux greybox baseline

The 29 December 2026 run used the [reference PC](#test-machines) and
UE 5.9.0 Development at `8d71890`. The [classic draft](../worldbuilding/north_gate.json)
uses world v1 with SHA-256
`583e8fafbdb5e406e7eef0651e138deed574c988e5e7ebc286fe8c447552ee25`.
The copied package ran under XWayland with both the checkout and engine
installation hidden. The editor, Go tools, backend and Godot were closed.
Local traces are under `build/north-gate/u2/8d71890/{epic,low}/`.

Both runs used Vulkan SM6 at 1920 × 1080, 100% render scale and fixed
exposure. Audio, VSync, frame cap, dynamic resolution, hardware ray
tracing and frame generation were off. Epic used TSR, software Lumen
and virtual shadow maps. Low set the scalability groups to 0 at startup,
disabling dynamic shadows, Lumen diffuse lighting and Lumen reflections.
Both launches used fresh user and driver cache directories. The OS file
cache could be warm.

| Preset / run | Frames | p50 / p95 / p99 ms | Game / render / GPU p95 ms | Worst ms and activity |
|---|---:|---|---|---|
| Epic start + lap | 3,726 | 5.10 / 7.48 / 9.29 | 2.41 / 7.09 / 5.31 | 2,531 before spawn |
| Epic 1 | 13,383 | 4.27 / 6.76 / 7.77 | 1.00 / 5.69 / 5.62 | 10.33 walking from B to the posts |
| Epic 2 | 13,138 | 4.32 / 6.83 / 7.87 | 0.92 / 5.85 / 5.80 | 12.05 leaving B for A |
| Epic 3 | 13,177 | 4.30 / 6.87 / 8.07 | 1.06 / 5.93 / 5.73 | 22.69 turning north at A |
| Low start + lap | 5,905 | 2.81 / 7.60 / 11.66 | 3.55 / 7.48 / 1.37 | 2,230 before spawn |
| Low 1 | 53,668 | 1.05 / 1.47 / 2.29 | 0.70 / 1.29 / 1.12 | 8.42 leaving B for the shelter |
| Low 2 | 52,529 | 1.07 / 1.56 / 2.45 | 0.72 / 1.43 / 1.18 | 6.67 turning west at the bench |
| Low 3 | 53,509 | 1.06 / 1.51 / 2.20 | 0.70 / 1.33 / 1.12 | 10.66 approaching the posts |

| Same PC | Launch to A | Worst frame at A in warm-up | Peak game RAM | Desktop VRAM before launch | Peak total VRAM |
|---|---:|---:|---:|---:|---:|
| Epic | 4.62 s | 210.05 ms | 3.28 GiB | 2.16 GiB | 5.31 GiB |
| Low | 4.26 s | 207.78 ms | 3.16 GiB | 2.06 GiB | 4.55 GiB |

All three Epic runs met the reference frame-time and memory limits.
The longest warm frame exceeded 16.7 ms on the last run. Keep that
outlier when comparing the same route with art. Low checks settings on
the RTX 5080. **The 16 GB / 6 GB machine remains untested.**

### Issues to revisit before shipping

- The first view stuttered. Unreal logged at least 200 pipeline state
  creation hitches on Epic and 150 on Low around startup. Multiple
  pipelines can stall the same frame. Recheck startup with the final
  materials and pipeline cache.
- Vulkan reported three buffer allocators with outstanding resources on
  Epic and two on Low at shutdown. A symbolized allocation stack led to
  the engine's transient render heap. A diagnostic launch with
  `r.RDG.TransientAllocator=0` removed the warning. The measurements use
  the engine default. In a separate ten-lap Low run, `nvidia-smi pmon -s m`
  sampled the game process once per second. It held at 1,942 MiB for
  192 consecutive samples before falling at shutdown. Recheck with a
  longer session as the scene grows.

## What goes into Git

| Keep in the repository | Recreate locally |
|---|---|
| Draft JSON, world definitions, conversion tools, schema versions and checksums | Walkthrough snapshots, temporary exports and cooked data |
| Hand-edited maps, Blueprints, materials, meshes and the selected Linux pipeline recipe needed by a clean build | Derived Data Cache, compiled shaders, driver caches, `Binaries/`, `Intermediate/`, `Saved/` and packaged builds |
| Approved source art we can redistribute, editable masters and any hand-edited masks | Unchanged downloads from a pinned, verified source and deterministic conversions with a documented recipe |
| Source, creator, permission record, scale, import settings, generator version and prompts | Contact sheets, rejected variants, local previews and raw captures |
| Selected comparison images and concise measurements | Full-resolution capture sequences, logs and profiler traces |

Keep the selected original of a generated image with its provenance.
A prompt alone cannot recover the selected pixels. Record an immutable
source identifier and checksum for any externally maintained master.
If redistribution is restricted, use an approved substitute that can
ship and rebuild from the checkout.

The [preview manifest](../unreal/Tools/polyhaven.json) and
[installer](../unreal/Tools/surfaces.py) reproduce the local 1K material
set. Leave `build/world-editor/textures/` and
`unreal/Content/PreviewSurfaces/` ignored. Save approved project materials
under `unreal/Content/Surfaces/`. A shared map must reopen with the preview
cache absent. Run the clean-checkout test before promoting an asset.

The [Saltwind surface set](saltwind-resolution.md) uses 29 packages
under `unreal/Content/Surfaces/Saltwind/`. They occupy 125.54 MiB on
disk and the 21 textures use 66.71 MiB with all mips resident on the
reference PC. Keep source downloads and unselected sizes local.

The [North Gate forest](north-gate-forest.md#sources-and-rebuild)
at U4-T3 added 59.60 MiB under `unreal/Content/Woodland/`. Its 58 packages included
24 meshes, 25 textures and nine materials or instances. U4-T5 adds
one street mesh and one canvas material. The largest
package is the 2,048 × 2,048 ground weight map at 6.01 MiB. These
are checkout sizes. Measure residency in the packaged scene separately.

Use ordinary Git for the current small packages. The
[binary attributes](../.gitattributes) protect Unreal packages from line
ending conversion and text merges. Coordinate edits to the same map.
Before adding a large pack, list its download and checkout sizes, identify
the irreplaceable files and try rebuilding from the manifest. Revisit
storage if the remaining source set needs a separate bulk store. This
project does not require Git LFS.
