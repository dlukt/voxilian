# North Gate performance and asset budgets

These are engineering targets for the [reference walk](north-gate.md#site-plan).
Only the reference PC and the editor blockout have been checked so far.
The first standalone measurements belong to U2-T4. Repeat them with art
at U4 and with weather and streaming at U6.

## Test machines

Use **Linux x86-64 with Vulkan SM6** for the first packaged walkthrough.
**Windows x64 with DirectX 12** is the second target. Track results for
each OS and each machine separately. Keep both targets provisional until
the same route runs on the corresponding hardware.

| Profile | CPU and graphics | System RAM | Quality | Peak game RAM | Peak device VRAM |
|---|---|---:|---|---:|---:|
| Reference PC | Core i9-14900K, GeForce RTX 5080 (16 GB) | 125 GiB visible | Epic | 8 GiB | 12 GiB |
| Proposed minimum | Ryzen 5 5600, GeForce RTX 3060 Ti (8 GB) or equivalent | 16 GB | Medium | 6 GiB | 6 GiB |

On 29 December 2026 the reference PC ran Arch Linux with 32 logical CPUs,
131,033,312 KiB of system memory, 16,303 MiB of graphics memory and
NVIDIA driver 620.85.02. The [four editor captures](north-gate.md#blockout-captures)
use this PC. The minimum profile is a test candidate. A Medium run on the
reference PC cannot establish minimum hardware support.

## Standalone acceptance

Use **1920 × 1080 at 100% render scale** on both profiles. Target 60 FPS.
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
   percentile. Report each run separately. Each must meet **p95 ≤ 16.7 ms**
   and **p99 ≤ 33.3 ms**. Record the longest frame, its location and
   what the player was doing.
4. Record game thread, render thread and GPU times separately. Inspect
   the slow frames before choosing an optimization. Retest the same route
   and compare the change with the spread across runs.
5. From process start through the final return, record the game process
   peak resident memory (working set on Windows) and peak total dedicated
   GPU memory in use. Include the desktop in the VRAM figure and note the
   idle value. Record sampling interval and tools. Missing timing or
   memory data leaves the corresponding check open.

For each run keep the commit, world version and draft hash, engine patch,
build type, OS, driver, hardware, quality settings and trace location.
Copy this row for the cold launch and each warm run. Keep raw traces in
`build/` or the project's `Saved/` folder.

| Profile / run | Frames | p50 / p95 / p99 ms | Worst ms and location | Game / render / GPU p95 ms | Peak RAM / VRAM GiB | Result |
|---|---:|---|---|---|---|---|
| Pending first package | — | — | — | — | — | Unmeasured |

## What goes into Git

| Keep in the repository | Recreate locally |
|---|---|
| Draft JSON, world definitions, conversion tools, schema versions and checksums | Walkthrough snapshots, temporary exports and cooked data |
| Hand-edited maps, Blueprints, materials, meshes and other project assets needed by a clean build | Derived Data Cache, shader caches, `Binaries/`, `Intermediate/`, `Saved/` and packaged builds |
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

Use ordinary Git for the current small packages. The
[binary attributes](../.gitattributes) protect Unreal packages from line
ending conversion and text merges. Coordinate edits to the same map.
Before adding a large pack, list its download and checkout sizes, identify
the irreplaceable files and try rebuilding from the manifest. Revisit
storage if the remaining source set needs a separate bulk store. This
project does not require Git LFS.
