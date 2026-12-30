# Follow the forest track

At the north gate, look for the paired wheel marks and turn east at the
cobbles. The entrance is between the stone feet of the two posts. Following
the [ruts north](media/north-gate/forest-trail.webp) takes you to the west
fork. In the [North Gate level](north-gate.md#working-copies)
turn **Atlas** off to inspect the planted scene. Turn it back on to compare
the orange trunk boxes and rock banks with the [draft](../worldbuilding/north_gate.json).
**Big plan → Collision** shows every blocked square, including those
hidden under branches.

[![North Gate from the west shoulder of the road](media/north-gate/forest-entry.webp)](media/north-gate/forest-entry.webp)

These are UE 5.9.0 editor inspection views from 30 December 2026 on Linux.
Temporary fill lights reveal the fit in shadow. The reference overlay is
off, so these U4-T3 views end at the gate. The [standalone comparison](north-gate-review.md)
adds the street behind it. The [first placement](north-gate-placement.md#check-the-fit)
shows the same four [bookmarks](north-gate.md#editor-bookmarks) before planting.

| A · Road and east turn | B · Posts and window |
|---|---|
| [![Twin ruts beside the edge of the paving](media/north-gate/forest-a.webp)](media/north-gate/forest-a.webp) | [![Clear walk under the gable](media/north-gate/forest-b.webp)](media/north-gate/forest-b.webp) |
| **C · View through the opening** | **D · Return to the road** |
| [![The trees visible above the bench](media/north-gate/forest-c.webp)](media/north-gate/forest-c.webp) | [![No tall plants between the stone bases](media/north-gate/forest-d.webp)](media/north-gate/forest-d.webp) |

The Linux x86-64 package loaded all 3,192 boxes and returned to A after
400 simulation ticks on the reference PC. In this [game capture at B](media/north-gate/forest-before-light.webp),
the original sun and skylight leave the bench nearly black under the
new canopy. See [the two daylight settings](north-gate-light.md)
for the same view after lighting the shelter.

## Where the terrain ends

The forest and verge cover the northern 100 × 77 m of the
[100 × 100 m study area](north-gate.md#site-plan). The southern 23 m
belong to the town. The existing six-metre gate stays open to four
metres above the cobbles. The shelter, paving and threshold still occupy
14 × 10 m. Their ground plan and the full five-metre track to the fork
are unchanged.

| West knoll and shoulder | Rain hollow | Far ridge |
|---|---|---|
| [![Tree cover hidden to show the two hills meeting](media/north-gate/forest-west.webp)](media/north-gate/forest-west.webp) | [![Damp depression below the tree line](media/north-gate/forest-hollow.webp)](media/north-gate/forest-hollow.webp) | [![The raised ground beyond the fork](media/north-gate/forest-ridge.webp)](media/north-gate/forest-ridge.webp) |

The two outer views hide the vegetation for a height check. The
[terrain](../unreal/Tools/woodland/land.py) adds the same four pin
profiles as the [landscape tool](../unreal/Source/VoxilianEditor/Private/AtlasRelief.cpp).
It tapers them to the roads and patch boundary, with smaller variations
on the slopes. The western pins overlap. The combined profile crests at
about 9.4 m, then drops to about −1.1 m in the hollow. Ground relief
across the ruts is a few centimetres. The walk from A onto the forecourt
remains level.

**Movement still uses world v1 at Y = 0.** The higher ground and hollow
are scenery behind rock banks. Their footprint blocks movement in the
local draft until [shared elevation](unreal-implementation-plan.md#u9-walk-the-same-hill)
is available. A pin inside a bank lands on a nearby open square in the
[Godot preview](../tools/world_preview.gd). Ferns, litter, grass and
shrubs have no collision. The
published world and starter draft are unchanged.

## How to check it

The counts below describe the U4 planting. For the current exclusion
areas, editable instances and eastern track, see
[Replant the forest](roadside-forest.md).

```sh
bash tools/world_editor.sh runtime
python3 -B unreal/Tools/test_woodland.py
python3 -B unreal/Tools/test_woodland.py --sweep
bash tools/world_editor.sh site
bash tools/world_editor.sh test
```

- The [snapshot](../unreal/Config/DefaultGame.ini) contains 3,209 boxes.
  [NorthGateSite](../unreal/Source/Voxilian/Private/NorthGateSite.cpp)
  originally clipped the drawing at X = [−50, 50), Z = [−96, −19), Y = [−1, 15).
  The [street](../unreal/Tools/woodland/street.py) first reached Z = 4.
  The [market fixes](north-gate-review.md#corner-posts) extend it to
  Z = 24, leaving 2,549 box pieces outside the site. A newly pinned draft with
  a different revision reverts to the full greybox.
- The [walk check](../unreal/Tools/test_woodland.py) reaches every one of
  the 5,257 open squares in the forest patch from A. It checks the two roads,
  ground coverage, the six-metre gate, the entrance and 172 trunks.
  The original five trees remain. The draft adds 167 trunk and crown
  pairs and 37 stone strips. Compared with the gable draft, all 5,794
  changed voxels were previously air.
- The [site check](../unreal/Tools/woodland/place.py) compares 24 saved
  groups with the seeded [placement](../unreal/Tools/woodland/layout.py)
  and checks all 22,018 transforms plus a separate street group with
  one transform. Two independent 200-seed sweeps with
  different Python hash seeds gave the same 200 distinct valid layouts.
  The [game test](../unreal/Source/Voxilian/Private/NorthGateGameTests.cpp)
  compares the instanced trees to foot-level collision and counts the
  remaining voxel volume outside the site.

## Sources and rebuild

The [input list](../unreal/Tools/woodland/sources.json) records creators,
paths and SHA-256 values for 34 files from eight [CC0 assets on Poly Haven](https://polyhaven.com/license).
Play and offline verification use the [saved packages](../unreal/Content/Woodland).
Follow the [rebuild procedure](north-gate-placement.md#play-the-saved-level)
in a clean copy. The first run caches the source files in
`build/saltwind/forest`. Keep the editor closed during package creation.

| Part | Source and use |
|---|---|
| Road and forest floor | [Grass Path 2](https://polyhaven.com/a/grass_path_2) at 1 m and [Forest Ground 01](https://polyhaven.com/a/forrest_ground_01) at 2 m blend with the [approved soil](saltwind-materials.md). The [weight map](../unreal/Tools/prepare_woodland.py) packs road coverage, soil fraction, moisture and colour variation in RGBA. |
| Trees and fallen leaves | [Jolcham Oak Bark 01](https://polyhaven.com/a/jolcham_oak_bark_01) at 1 × 2 m, the leaf atlas from [Tree Small 02](https://polyhaven.com/a/tree_small_02) and the twig atlas from [Fir Tree 01](https://polyhaven.com/a/fir_tree_01) dress [original branching meshes](../unreal/Tools/woodland/trees.py). Species names describe the silhouettes. |
| Understorey and rocks | [Fern 02](https://polyhaven.com/a/fern_02), [Grass Medium 01](https://polyhaven.com/a/grass_medium_01) and [Rock Moss Set 01](https://polyhaven.com/a/rock_moss_set_01) supply the selected glTF shapes and matching surface maps. |
| North edge of town | The [road end](../unreal/Tools/woodland/verge.py) uses the [waystation kit](waystation-kit.md) finishes, stone courses, beams and hardware over the wall footprint. The buildings inside town are still blockouts. |
