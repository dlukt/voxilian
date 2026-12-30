# Saltwind under a moving light

The oak stays dry under the eave. Water breaks the highlight into
individual cobbles. The thin metal at the ridge catches the light along
the fold, with cooler, rougher patches where the copper has oxidized.

[![Two masonry courses, oak beam, overlapping slate, folded copper, damp soil, moss and wet cobbles in the Unreal lighting test](media/saltwind/section-left.webp)](media/saltwind/section-left.webp)

This is a material test in Unreal Engine 5.9.0. The sample has two
40 cm masonry courses and a 2.22 m beam. Inspect the same section with
[light from the right](media/saltwind/section-right.webp). The final
walkable shelter, its surroundings and outdoor lighting follow in
[U4](unreal-implementation-plan.md#u4-finish-the-waystation).

## What moves with the light

| Light from the left | Light from the right |
|---|---|
| ![Bright folded lip above five slate courses](media/saltwind/ridge-left.webp) | ![Patina and small steps at the slate ends](media/saltwind/ridge-right.webp) |
| ![Grain in the shadow of the eave](media/saltwind/beam-left.webp) | ![Dry oak and raking light across limestone](media/saltwind/beam-right.webp) |
| ![Broken highlights and moss at the footing](media/saltwind/footing-left.webp) | ![Paving with the same film of water](media/saltwind/footing-right.webp) |

The [section](../unreal/Tools/saltwind_section.py) has real bevels,
staggered slate lips, five bent copper strips with standing seams and
small raised clumps of moss. The stone faces use the
[scan chosen in the wall test](saltwind-wall.md). Its 1K height image
is flat white. Keep the profile in geometry. Fine relief uses the
matching tangent normals. The separate shell mask stays off the
repeating tile.

The key light moves between ±54° at a fixed −24° pitch. Three fixed
fill lights keep the underside visible. The test locks exposure at
EV100 0, with auto exposure, bloom, global illumination and screen
reflections off. These controls isolate the direct light response.
The outdoor pass still needs a sky, bounce and local reflections.

## Material contract

[Source board and credits](saltwind-materials.md) ·
[Map preparation](../unreal/Tools/saltwind_maps.py) ·
[Unreal graph](../unreal/Tools/saltwind_shader.py)

Each finish uses a single, registered set of three textures. One unit
of UV0 spans one metre. The instance scales all three samples by
`100 / tile_cm` before wrapping. Point U along a course or the grain.
Keep the same origin across adjoining faces.

| Parameter | Import and use |
|---|---|
| `BC` | Default compression, sRGB on. Adjust the scan colour in sRGB. Unreal converts to linear before the wet tint. |
| `N` | Normalmap compression, sRGB off. Remove scan tilt, rescale slopes and renormalize. Preserve DirectX green. |
| `ORM` | Masks compression, sRGB off. R feeds ambient occlusion, G feeds roughness and B feeds metallic. |
| `Wetness` | Clamp to 0–1. At 1, scale dielectric base colour by 0.54 and blend roughness 80% toward 0.13. Keep the conductor colour and normal field. |

Only the copper uses the source metalness mask. White marks exposed
metal and black marks patina. Pack its missing occlusion as white.
Zero the other six blue channels explicitly to remove JPEG colour
leakage. The drier oak roughness replaces the varnished source finish.
The weathering guide contributes no mismatched seams or normals.

## Measurements

The test swaps material instances on one 1 m square. The same
perpendicular camera is 50 cm away with a 90° field of view. A single
light shines head-on and then from 48° to the side. In each pair change
only `Wetness` from 0 to 1. The **section** column gives the actual
art setting for the assembled sample. The forced wet oak is a control.

| Surface | Section | Side mean, dry → wet | Front 99.5th percentile, dry → wet |
|---|---:|---:|---:|
| Limestone | 0.16 | 117.9 → 78.9 | 190 → 218 |
| Oak | 0.00 | 82.9 → 51.6 | 150 → 226 |
| Slate | 0.58 | 61.7 → 33.6 | 130 → 222 |
| Copper | 0.38 | 105.2 → 63.8 | 242 → 252 |
| Cobbles | 0.85 | 101.9 → 66.6 | 198 → 222 |
| Soil | 0.66 | 44.9 → 26.1 | 113 → 175 |
| Moss | 0.46 | 74.5 → 44.1 | 158 → 193 |

Values are 8-bit display luma from the 768 × 768 PNGs on the
[reference PC](unreal-budgets.md). The [checks](../unreal/Tools/saltwind_check.py)
require darker means, brighter highlights and retained surface detail
for both angles. Treat these numbers as comparisons within this rig.

A calibration normal map tilts the upper two quadrants toward the
left and right and the lower two toward the top and bottom. Under
each of four 55° lights the matching patch measured 158.6–159.6 and
its opposite 0.1. Inverting green swaps the last two results and
fails the test. The importer also checks texture flags, instance
bindings and the three mask connections in Unreal.

## Reproduce

Use the [Linux editor setup](world-editor.md), Python 3.10+ with
NumPy and Pillow, and a Vulkan GPU. The movie also uses FFmpeg with
libx264. Run from the repository root. The first run downloads the
[pinned maps](../unreal/Tools/saltwind_sources.json).

```sh
python3 -B -m unittest discover -s unreal/Tools
bash tools/world_editor.sh materials
bash tools/world_editor.sh materials --turn
```

The launcher prints a unique directory under `build/world-editor/`.
It contains the prepared maps, `tiles.json`, `study.log`, 32 calibration
and response images, eight section views and `metrics.json`. The last
command adds 384 frames and a 16-second 1080p `turn.mp4`. The WebP
views above are compressed copies of the stills.

[The study](../unreal/Tools/saltwind_study.py) runs in a separate editor
commandlet with a blank world. It keeps all mip levels resident for
inspection and saves no level or Unreal assets. It uses neither the
preview cache nor the playable map. See the [resolution comparison](saltwind-resolution.md)
for the selected sizes, texture memory and verification of the saved packages.

On 30 December 2026 a fresh source export on the same PC fetched all
34 source images again. The 21 surface maps and three calibration maps
matched byte for byte. All 40 stills matched in RGB and the measurements
were identical. The full movie decoded with 384 distinct frames.
