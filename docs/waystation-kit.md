# North Gate waystation kit

The [Saltwind concept](media/saltwind-waystation-concept.png) puts
the gable over the entrance. Stand in the forecourt looking east. The
copper ridge now runs away from you toward the window. The first
[North Gate blockout](north-gate.md#blockout-captures) had the ridge
running across the entrance.

[![Dry fit of the oak shelter on its limestone threshold, with the window and bench visible between the posts](media/waystation/corner.webp)](media/waystation/corner.webp)

**Unreal study, 30 December 2026.** This is an isolated assembly of
[35 static meshes](../unreal/Content/Waystation) in UE 5.9.0. The kit
uses the [approved surface instances](saltwind-resolution.md), four
small accent materials for cut ends, checks, iron and mortar and
109 placements at unit scale. The backdrop and lights exist only in
the study. These pictures predate placement in the playable level.

The [forest rest](roadside-kit.md) adds four shorter cuts and named
sockets to this kit. Both assemblies share the same surface instances.

## Compare the outline

Each pair uses one camera and the same lights. The left column uses
the [runtime boxes](../unreal/Tools/waystation/layout.py) in the
10 × 10 m shelter footprint, including 14 cm of the threshold and floor.
Click an image to inspect the full 1920 × 1080 capture.

| Updated draft | Dry fit |
|---|---|
| [![Stepped roof, looking into the entrance](media/waystation/blockout-front.webp)](media/waystation/blockout-front.webp) | [![Front truss, opening and ridge cap](media/waystation/front.webp)](media/waystation/front.webp) |
| [![Draft post footprints and overhang](media/waystation/blockout-corner.webp)](media/waystation/blockout-corner.webp) | [![Threshold, stone bases and eaves](media/waystation/corner.webp)](media/waystation/corner.webp) |
| [![Rear window and stepped roof](media/waystation/blockout-back.webp)](media/waystation/blockout-back.webp) | [![Rear limestone wall, oak gable and slate courses](media/waystation/back.webp)](media/waystation/back.webp) |

The two upper roof brushes changed in the [draft](../worldbuilding/north_gate.json).
Of 9,437,184 exported voxels, 48 changed at Y = 5 and 32 at Y = 6.
Everything below them, including the posts, bench and travel surface,
stayed identical. The new [snapshot pin](../unreal/Config/DefaultGame.ini)
is `782a7c6f341e331bcb6ec66caa6e2355e8519a4f`. The
[U2 baseline](unreal-budgets.md#linux-greybox-baseline) retains its original
draft hash. The Saltwind draft, both saved levels and the published
world were unchanged in this kit revision.

## Dimensions and pivots

The assembly origin is at the floor under the ridge, game X = 8,
Z = −31. In Unreal it is (3100, 800, 0) cm. Local +X points north,
+Y goes from the posts to the window and +Z points up. All parts use
centimetres, without negative scale. Quarter turns reuse the same
brace at the sides.

| Module | Pivot and fit |
|---|---|
| Footing and post | Centred on the base. The first course occupies the blocked 1 m square. Moss trails over a few edges. The 46 cm square post starts 62 cm above the floor and meets the tie at 350 cm. |
| Brace and tie | The brace starts at the post face. The pivot of the 820 cm tie is on the centre of its underside. Its top supports two plates at 398 cm. |
| Back wall | Front bottom centre of each piece. Two 2 m jambs, a 4 m sill and the head leave the 4 × 2 m opening above a 1 m sill. Oak beams carry the upper masonry. |
| Bench | Front centre under the seat. The leading edge is at game X = 10, exactly where the blocked row starts. Three 42 cm trestles carry 10 cm oak boards. |
| Floor | Top centre. Six 1 × 6 m strips and 28 separate 1 m limestone squares cover the full 8 × 8 m pad at Y = 0. No step across the path. |
| Roof | At the low end of each run. Each half rises 268 cm over 500 cm, from 394 to 662 cm. Three groups per slope hold 42 courses. The folded ridge uses five 2 m lengths with a finial on each end. |

The stepped outline is intentionally approximate. The new eaves have
exposed rafter ends, the copper tops out near 6.70 m and a person can
sit on a 52 cm seat. The voxel proxy rises to 7 m and has a 1 m bench.
The simulation samples the feet and still blocks the original squares.
The art has no gameplay collision.

| Structure | Surface |
|---|---|
| [![Pegged knee, chamfered oak and iron fixings](media/waystation/joint.webp)](media/waystation/joint.webp) | [![Moss in joints between worn limestone courses](media/waystation/base.webp)](media/waystation/base.webp) |
| [![Overlapping slates and visible verge](media/waystation/roof.webp)](media/waystation/roof.webp) | [![Copper returns and raised seams](media/waystation/ridge.webp)](media/waystation/ridge.webp) |
| [![Opening exactly above the seat](media/waystation/window.webp)](media/waystation/window.webp) | [![Trestle bench and plank joints](media/waystation/seat.webp)](media/waystation/seat.webp) |

[The source geometry](../unreal/Tools/waystation/geometry.py) chamfers
the long edges and end cuts. U runs along the grain at one unit per
metre. Cut ends use centred coordinates and filtered growth rings.
For limestone, select intact faces of the scan, fitting the crop to the
block when the face exceeds it. This keeps the scan's mortar lines
out of the middle of a stone. On the [roof](../unreal/Tools/waystation/roof.py),
5,086 modelled slates use the course spacing of the 150 cm scan. UVs
follow the copper even around the lip.

## Reproduce the study

Use the [Linux setup](world-editor.md#start-on-linux), a Vulkan GPU
and a closed interactive editor. The saved assets need no separate
material download. The third command requires FFmpeg with libx264.

```sh
python3 -B unreal/Tools/test_waystation.py
bash tools/world_editor.sh kit
bash tools/world_editor.sh kit --turn
```

The [source tests](../unreal/Tools/test_waystation.py) check every
triangle's area, winding, normals, matched edges and UV area, then
compare the assembled bounds with the draft. The [Unreal check](../unreal/Tools/waystation/assets.py)
reads each source model and compares Nanite and fallback triangle counts,
material slots, bounds and UV coverage. The [study](../unreal/Tools/waystation/stage.py)
writes nine views, three box comparisons and a log to a new
`build/world-editor/waystation.*` directory. The optional 20 s orbit
renders 480 frames at 24 fps. This is an offscreen render, separate
from the standalone frame-time test.

To regenerate the meshes in a **separate working copy**, omit just
the kit directory. Install librsvg for `rsvg-convert`, used to bake the
shell decal. The build refuses an existing kit.

```sh
scratch=$(mktemp -d)
git archive HEAD -- . ':(exclude)unreal/Content/Waystation' | tar -x -C "$scratch"
cd "$scratch"
bash tools/world_editor.sh kit --rebuild
bash tools/world_editor.sh kit
```

### Reference run

Linux x86-64, Vulkan SM6, i9-14900K, RTX 5080, driver 620.85.02.
Development editor, manual EV100 = 0, FXAA, no GI, no screen reflections,
fixed key at pitch −22°, yaw 64°, four fills. The 35 meshes and four
accents total 2.75 MiB on disk. A complete instance of the shelter has
197,504 source triangles before view-dependent simplification.

A first conventional mesh pass triggered a virtual shadow page marking
warning. An early Nanite test also revealed checkerboards and incomplete
geometry during single-frame captures. The Saltwind parent and accents
now explicitly support Nanite. This small kit keeps its geometry pages
resident (4.95 MiB per the builder for all unique parts) and keeps all
triangles in the fallback. The repeat run had no shadow overflow. Revisit
this choice in [U5](unreal-implementation-plan.md#u5-reuse-the-kit-along-the-road)
before scaling up to a forest. The two Vulkan bindless startup warnings
still occur.

All 12 views were repeated from a clean checkout, then from rebuilt
meshes and from separately rebuilt Saltwind materials. The largest
normalized RGB root mean square error against the saved-package run
was 0.000100 for the checkout, 0.000162 for rebuilt meshes and 0.000054
for rebuilt materials (rounded up). The rebuild guard rejected an
existing kit and the asset hashes stayed unchanged. Seven kit tests,
the 20 movement fixtures, both Godot round trips and all ten Unreal
automation tests passed. The entire 480-frame orbit decoded successfully.
