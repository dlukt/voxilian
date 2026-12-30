# Choosing texture sizes for Saltwind

Keep **4K limestone, 2K oak and 1K for the other five surfaces**.
The three maps of each finish share one resolution. The set costs
**66.71 MiB** with every mip resident, compared with **298.71 MiB**
for seven 4K sets. This saves 232 MiB on the [reference PC](unreal-budgets.md).

Use the [seven material instances](../unreal/Content/Surfaces/Saltwind)
in the playable scene. Keep U along the grain or course and use one
unit of UV0 per metre. The [recipes](../unreal/Art/Saltwind/finishes.json)
contain the colour, slope, roughness, wetness, selected sizes and
measurement distances. See the [source board](saltwind-materials.md)
for scale, links, authors and usage rights.

[![Dry oak above the limestone joints under raking light](media/saltwind/resolution/selected-beam.webp)](media/saltwind/resolution/selected-beam.webp)

*The saved packages in Unreal.* The roof casts a narrow shadow
across the 2K beam. Side light picks out the pores in the 4K stone.
Compare the [same angle in the 1K study](media/saltwind/beam-right.webp).

## Compare the same pixels

Each table image is a lossless WebP of the central 384 × 216 pixels of a native
1920 × 1080 Unreal capture. Open at actual size. Only the source
resolution changes within a row.

| Surface and distance | 1K | 2K | 4K |
|---|---|---|---|
| Stone at 50 cm | ![Soft stone at 1K](media/saltwind/resolution/limestone-50cm-1k.webp) | ![Finer pores at 2K](media/saltwind/resolution/limestone-50cm-2k.webp) | ![Cut stone under side light at 4K](media/saltwind/resolution/limestone-50cm-4k.webp) |
| Oak at 50 cm | ![Oak grain at 1K](media/saltwind/resolution/oak-50cm-1k.webp) | ![Sharper oak fibres at 2K](media/saltwind/resolution/oak-50cm-2k.webp) | ![Similar grain at 4K](media/saltwind/resolution/oak-50cm-4k.webp) |
| Road at 165 cm | ![Wet joints at 1K](media/saltwind/resolution/cobbles-165cm-1k.webp) | ![Wet joints at 2K](media/saltwind/resolution/cobbles-165cm-2k.webp) | ![Wet joints at 4K](media/saltwind/resolution/cobbles-165cm-4k.webp) |
| Stone at 2.5 cm | ![Extreme close-up at 1K](media/saltwind/resolution/limestone-2.5cm-1k.webp) | ![Extreme close-up at 2K](media/saltwind/resolution/limestone-2.5cm-2k.webp) | ![Extreme close-up at 4K](media/saltwind/resolution/limestone-2.5cm-4k.webp) |

At half a metre the limestone pores and the dark edge of a joint
continue to sharpen at 4K. The 2 m stone tile spans 3,840 screen pixels
at that distance. The 1.2 m oak tile spans 2,304. On the beam and
seat the jump from 1K to 2K restores fine grain. Going to 4K adds
little at 50–65 cm. Individual cobble joints gain slightly at 2K,
but their shape and the broken wet highlight hold up at 1K.

At the [camera clearance](north-gate.md#movement-checks) of 2.5 cm
even 4K looks soft. Only 5 cm of wall spans the **whole** screen, about
102 texels on a 4K stone tile. Check close approaches to the final posts
and wall in U4. Consider a separate fine detail layer if that softness
distracts during a walk. Keep the movement and camera collision contract.

## Measurement

The [test rig](../unreal/Tools/saltwind_resolution.py) faces a 10 m
plane with a 90° horizontal field of view, 1 cm near clip, manual
EV100 0, fixed wetness per surface and one light at yaw 46°, pitch −17°.
This gives a conservative front-facing view. Every resolution uses
independently downloaded maps from the same material.

The [draft](../worldbuilding/north_gate.json) and 165 cm eye height
set the distances. Use the tightest wall and post clearance first,
then a half-cell approach and a 65 cm drop to the bench top. Look down
165 cm to the paving and soil. Allow up to 5 cm for moss. The eave
and ridge start at 4 and 6 m. Their vertical separations are lower
bounds. A real roof is oblique and the near slope can hide the ridge.
These are controlled camera tests outside the game.

| Surface | Eye to face | Horizontal contrast at 1K / 2K / 4K | Mean RGB change 1K → 2K / 2K → 4K |
|---|---:|---:|---:|
| Limestone | 2.5 cm | 0.57 / 0.66 / 0.86 | 7.95 / 7.06 |
| Limestone | 50 cm | 3.60 / 6.25 / 9.46 | 7.72 / 6.65 |
| Oak | 2.5 cm | 0.50 / 0.54 / 0.66 | 4.52 / 6.95 |
| Oak | 50 cm | 1.68 / 2.96 / 2.81 | 4.43 / 2.25 |
| Oak | 65 cm | 2.12 / 3.46 / 3.31 | 4.24 / 2.23 |
| Slate | 235 cm | 6.29 / 6.42 / 6.47 | 1.78 / 1.19 |
| Copper | 435 cm | 8.62 / 8.65 / 8.64 | 1.05 / 0.89 |
| Cobbles | 165 cm | 9.07 / 9.58 / 9.69 | 3.65 / 2.28 |
| Soil | 165 cm | 9.52 / 9.44 / 9.43 | 2.51 / 1.70 |
| Moss | 160 cm | 14.02 / 14.12 / 14.15 | 2.44 / 1.77 |

[Horizontal contrast](../unreal/Tools/saltwind_check.py) averages
absolute luma differences between adjacent pixels along each row.
RGB change averages absolute per-channel differences between captures.
Both use 8-bit values on the entire image. Compression noise and
filtering also affect these numbers. Inspect the crops before choosing.

### Fully resident texture memory

Unreal Engine 5.9.0, Linux Vulkan SM6. The test waits for compilation,
checks built dimensions and reads `blueprint_get_memory_size()` for
each texture. It temporarily disables streaming only in the test world.

| Source | Base colour | DirectX normal | ORM | Per surface | Selected count |
|---|---:|---:|---:|---:|---:|
| 1K | 701,440 B | 1,400,320 B | 701,440 B | 2.67 MiB | 5 |
| 2K | 2,798,592 B | 5,594,624 B | 2,798,592 B | 10.67 MiB | 1 |
| 4K | 11,187,200 B | 22,371,840 B | 11,187,200 B | 42.67 MiB | 1 |

The saved assets allow normal streaming. These totals exclude the
renderer, geometry, other textures and driver overhead. Repeat the
[standalone walk](unreal-budgets.md) after placing the kit. The 6 GB
minimum still needs its own machine test.

## Use and reproduce

From the repository root, use the [editor setup](world-editor.md).
The first command loads the versioned assets without fetching art or
requiring the preview cache. Add `--turn` for the 16 s movie with FFmpeg
and libx264. The source comparison uses Python 3.10+, Pillow and NumPy.

```sh
bash tools/world_editor.sh materials --verify
bash tools/world_editor.sh materials --verify --turn
bash tools/world_editor.sh materials --compare
```

Each run prints a directory under `build/world-editor/`. Inspect
`resident.json`, the distance shots and the eight assembly views from
verification. The comparison writes 30 shots in `1k/`, `2k/` and
`4k/`, plus `metrics.json`. Its cold download includes the
[1K references](../unreal/Tools/saltwind_sources.json) and 477,317,388
additional bytes for the [2K and 4K inputs](../unreal/Tools/saltwind_sizes.json).
Use `python3 -B unreal/Tools/saltwind_sources.py --size 4k --check`
to recheck a cached size offline.

### Recreate the packages

The [asset builder](../unreal/Tools/saltwind_assets.py) produces one
parent, seven instances and 21 textures. The checked-in files occupy
131,640,949 bytes. The largest is 33,375,620 bytes. The editable work
is in the recipes, graph code and source records. Preserve those and
the separately authored [shell mask](../unreal/Art/Saltwind/shell-fossils.svg).
The selected inputs need a 73,714,368-byte cold download. The import
images stay in the ignored `unreal/Saved/Saltwind/Maps` directory.

To test a rebuild, export a separate copy that omits the generated
packages. The command refuses to overwrite an existing Saltwind folder.

```sh
scratch=$(mktemp -d)
git archive HEAD -- . ':(exclude)unreal/Content/Surfaces/Saltwind' | tar -x -C "$scratch"
(cd "$scratch" && bash tools/world_editor.sh materials --rebuild &&
  bash tools/world_editor.sh materials --verify)
```

On 30 December 2026 a clean source export loaded the committed assets
without a local map cache or preview. A second run rebuilt the set
from pinned downloads, then ran verification with the downloads and
import images removed. All ten distance views and eight assembly views
matched in RGB. Memory results matched too. Package IDs and timestamps
can differ across builds. Compare rendered results and bindings.
