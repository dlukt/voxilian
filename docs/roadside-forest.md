# Replant the forest

Stand at [B on the track](north-gate.md#editor-bookmarks) and look north.
The west fork, the foot of every tree and both entrances to the
[covered seat](roadside-kit.md) have to work on every roll. The current
seed is **45171**. Try **992** to change the planting.

| Saved · 45171 | Alternate · 992 |
|---|---|
| [![Wheel marks north past the first oak](media/north-gate/forest-road-45171.webp)](media/north-gate/forest-road-45171.webp) | [![Same path with a brighter patch of ferns](media/north-gate/forest-road-992.webp)](media/north-gate/forest-road-992.webp) |
| [![Rock line and shrubs from the bench](media/north-gate/forest-view-45171.webp)](media/north-gate/forest-view-45171.webp) | [![Changed stones and ground cover behind the same road](media/north-gate/forest-view-992.webp)](media/north-gate/forest-view-992.webp) |

These are eye-height captures in the UE 5.9.0 Linux game at 1920 × 1080,
Epic, **After rain**. The first pair looks up the road from B. The second
looks west from the rest. The two rolls use the same camera positions.

## Preview a seed

Save the level and close World Builder. Work in a local copy. Previewing
writes a temporary export and two reports under `build/world-editor`.
Check `scatter.json` for the seed, protected squares, hand edits and
counts to add or remove. Check [`fit.json`](roadside-import.md) for
changes to buildings. A seed change alone moves no building parts.

```sh
bash tools/world_editor.sh site --plan --seed 992
bash tools/world_editor.sh site --apply --seed 992
bash tools/world_editor.sh site
bash tools/world_editor.sh game
```

Only `--apply` saves the level. It accepts a decimal seed from 0 to
4294967295. Omit the seed to keep the last one saved in the level.
To return to the original planting, repeat the first two commands with
`45171`. The game loads the saved instances without running Python.

## Keep a hand edit

In the North Gate level, select **Waystation** and edit individual
instances on its woodland components. Try rotating a shrub, adding a
fern or removing a tuft. Save and close the editor. Preview and apply
without a seed to record the edits, then try another seed.

- The [importer](../unreal/Tools/woodland/place.py) reconstructs the
  previous planting from the seed and exclusions on the site. It checks
  the original layout digest before interpreting differences. Mesh and
  transform identify a match even after an instance reorder. Comparison
  precision is 0.1 mm, 0.001° and 0.00001 in scale.
- The [plan](../unreal/Tools/woodland/scatter.py) keeps edited instances
  in place. A deletion retires that mesh at that point. A new seed can
  still grow other grass nearby. A hand-shaped boulder or tree reserves
  its anchor square across variants. Keep one trunk per draft tree cell
  and at least one instance per group. A missing trunk or a hand edit
  inside a protected square stops the import before saving.
- The terrain, gate and street meshes stay in place. A hand-sculpted
  change to the mesh survives. Plant heights follow the draft relief,
  so check the fit around a sculpt. A [pad move](roadside-import.md)
  also checks for conflicts with separate props.

## What stays clear

The editor [export](../backend/voxilian/tools/worldbuild/preview.go)
supplies road boxes, spawn radii, service and resource points, portal
volumes and destinations. It must match the game export on materials
and geometry. The mask protects **1,151** metre squares, including the
gate, the forecourt, both benches and the entire rest clearing. Each
arrival, service, node and portal destination has a one-cell approach
on all sides. Hostile spawns use the inclusive integer disc. A portal
reserves its whole half-open footprint. The rule applies to instance
origins. Branches may overhang the track.

The [local draft](../worldbuilding/north_gate.json) moves five trunks in
the east, one off a side road and four out of spawn areas. It clears an
inherited tree with three air brushes and replants it beside the road.
The published world and Saltwind draft are unchanged. The two clients
still use [level movement](north-gate-forest.md#where-the-terrain-ends).
A seed changes the angle, scale and root offset within a tree cell. The
conifers vary between fir and spruce. Three crowns beside the rest keep
their fitted shapes. Rocks follow the banks. Shrubs, fern beds and grass
vary with their own random streams.

## Check the planting

```sh
bash tools/world_editor.sh runtime
python3 -B unreal/Tools/test_scatter.py
python3 -B unreal/Tools/test_woodland.py --sweep
bash tools/world_editor.sh test
```

Two independent sweeps with different Python hash seeds produced the same
200 distinct valid layouts. [Mask tests](../unreal/Tools/test_scatter.py)
include a portal and service points moved into the patch. In the actual
draft these are in other parts of the world.

The local export `26d9736366cabfb0749430c53bbe0482abe66cc4` has 3,226
boxes. Godot and Unreal agreed on all 9,437,184 material samples and
36,456 directed steps, including 1,470 blocked steps. Seed 45171 has
172 trees, 314 rocks, 391 shrubs, 4,751 ferns and 13,204 tufts. The rest
of the 19,545 instances are grit, leaf litter, ground, gate and street.
The [Unreal test](../unreal/Tools/woodland/place.py) tilts a shrub and
deletes a tuft, applies another seed and restores the original. It
compares every instance in memory before discarding the test level.
