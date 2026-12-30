# Saltwind wall comparison

**Use the scan for the wall.** Keep its joint spacing and matching
surface relief. Use the generated limestone for the warmer, paler colour
direction and place [shell details](#shell-inclusions) individually.
Both tiles have repeating landmarks that need variation on a long wall.

These are UE 5.9.0 editor render targets from an isolated test scene on
the [Linux reference PC](unreal-budgets.md#test-machines), 30 December
2026. See the [material board](saltwind-materials.md#sources-and-permissions)
for sources, prompts and permissions. This test leaves both game maps alone.

## Nine tiles on the same wall

| Medieval Blocks 03 · Rob Tuytel | Shell limestone · ChatGPT Images |
|---|---|
| [![Nine repeats of the masonry scan](media/saltwind/wall-scan-grid.webp)](media/saltwind/wall-scan-grid.webp) | [![Nine repeats of the generated limestone study](media/saltwind/wall-image-grid.webp)](media/saltwind/wall-image-grid.webp) |

Both views use one vertical 6 × 6 m plane with a 2 × 2 m UV repeat.
Each colour map is 1024 × 1024, sampled in sRGB with the same matte
finish and flat normal. The square view is 3 m from the wall.

- **Scale.** The scan fits five courses into 2 m, roughly 40 cm each.
  The generated wall has seven full courses and a cut row, roughly
  27 cm per course. A change of colour map would move the joints away
  from the scan's relief. Keep the 40 cm module at the window returns.
- **Landmarks.** Follow the scan's pale block beside a dark one across
  the middle of each tile. That pair repeats every 2 m. The generated
  sample repeats a pair of white shell rings and a pale mineral streak.
  Vary stone faces within courses and keep recognisable marks sparse.
- **Seams.** The extra partial course on the generated sample ends
  abruptly at the vertical repeat. On the horizontal wrap a change in
  tool marks crosses a block face. Neither jump is as strong on the scan.

## Close pass and grazing light

The near camera sees **1.56 m** across the centre of each 1920 × 1080
frame. Eye height is 1.65 m, the wall is 78 cm away and the horizontal
field of view is 90°. The join between neighbouring tiles is at the
centre of each still. The pan moves 32 cm along the wall and turns
from −18° to +18° in four seconds.

| Light from the left | Light from the right |
|---|---|
| [![Raw scan under left-hand light](media/saltwind/wall-scan-left.webp)](media/saltwind/wall-scan-left.webp) | [![Raw scan under right-hand light](media/saltwind/wall-scan-right.webp)](media/saltwind/wall-scan-right.webp) |
| [![Generated sample under left-hand light](media/saltwind/wall-image-left.webp)](media/saltwind/wall-image-left.webp) | [![Generated sample under right-hand light](media/saltwind/wall-image-right.webp)](media/saltwind/wall-image-right.webp) |
| [![Normal map lit from the left](media/saltwind/wall-relief-left.webp)](media/saltwind/wall-relief-left.webp) | [![Normal map lit from the right](media/saltwind/wall-relief-right.webp)](media/saltwind/wall-relief-right.webp) |

The first two rows isolate the colour maps. In the generated sample,
the dark edge below the top course and the bright ridges of the diagonal
tool marks stay put as the light moves. The pan makes the cut through
the middle block easier to spot. Both flat samples lack moving relief.
The third row adds **only** the scan's DirectX normal. The light now
changes sides on the pitted faces and chipped edges. Its full-strength
contrast is excessive for the shelter. Check a softer response next to
the oak and slate before choosing the final normal strength.

## Measurements

The [measurement script](../unreal/Tools/wall_metrics.py) averages
absolute 8-bit RGB differences between the first and last column and
divides by the median difference between adjacent interior columns.
It repeats this for rows. A value above 1 means a stronger jump at the
wrap than at a typical interior boundary. The ratio cannot detect a
repeated block or guarantee that mortar lines meet.

| Colour source | Left to right | Top to bottom |
|---|---:|---:|
| 1024 px scan | 0.926 | 0.873 |
| 1254 px generated original | 1.470 | 1.400 |
| 1024 px generated input | 1.366 | 1.319 |

For the near views, the light pitches down 10° and swings between yaw
+72° and −72°. Intensity compensates for incidence on the plane.
Exposure is fixed at EV100 0, roughness at 0.82 and specular at 0.25.
The mean absolute RGB change between the two light directions was
**6.03** for the flat scan, **2.48** for the generated tile and
**88.44** for the scan with its normal map. These numbers quantify
the response to this light change. The calculations
use the original PNG captures before WebP compression.

## Shell inclusions

<img src="../unreal/Art/Saltwind/shell-fossils.svg" width="160" alt="Coverage mask of two broken shell rings on black">

The [hand-drawn coverage mask](../unreal/Art/Saltwind/shell-fossils.svg)
takes its shape from the two small rings near the middle of the
[generated study](media/saltwind/shell-limestone.png). It carries no
photographic colour or shading. Map the whole square to 10 × 10 cm with
linear sampling. White selects the mineral tint. Place it once on a
single cut face clear of the mortar. The SVG stays outside cooked
content. The [forest rest](roadside-kit.md) uses a baked copy on one
limestone footing.

## Repeat the comparison

Close the editor. On the [Linux development machine](world-editor.md#start-on-linux)
use Python 3.10+, ImageMagick 7 and Vulkan SM6. The first run downloads
the [pinned maps](saltwind-materials.md#reproduce-the-sources).

```sh
bash tools/world_editor.sh wall
bash tools/world_editor.sh wall --pan
```

Each command prints a fresh directory with nine PNG captures,
`Study.png` (the generated input resized with Lanczos), `metrics.json`
and `wall.log`. The optional second command adds three silent H.264
clips and their 96 source frames each. It needs FFmpeg with libx264 and
about 1.5 GiB of free space. These offscreen images are a visual test.
Use the [standalone walk](unreal-budgets.md#standalone-acceptance) to
measure frame times.

The [scene script](../unreal/Tools/wall_study.py) creates a blank
editor world, imports temporary textures, waits for shader compilation
and captures the same geometry for each pass. It saves no level or
material packages. The Linux editor reported outstanding Vulkan image
allocations on exit. An empty offscreen Python commandlet also produced
the image allocator warning. All three 96-frame sequences decoded.

A repeat from a clean checkout on the same PC, with no preview assets
or runtime snapshot, reproduced the nine stills pixel for pixel in RGB.
Both saved maps were byte-identical before and after the test.
