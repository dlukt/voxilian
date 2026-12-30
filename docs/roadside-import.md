# Move the forest rest

The [covered seat](roadside-kit.md) sits on a 5 × 8 m pad in a
5 × 10 m clearing. The approved north edge is **Z = −57**. There is
room to slide the whole frame one metre either way between the trees.
These three views look east from the same point on the track.

| North · Z = −58 | Saved · Z = −57 | South · Z = −56 |
|---|---|---|
| [![Rest toward the fork, left post near the edge of the frame](media/north-gate/rest-z58.webp)](media/north-gate/rest-z58.webp) | [![Both posts frame the covered seat](media/north-gate/rest-z57.webp)](media/north-gate/rest-z57.webp) | [![Rest toward town, right post near the edge of the frame](media/north-gate/rest-z56.webp)](media/north-gate/rest-z56.webp) |

## Preview and apply

Save and close World Builder. Try this in a working copy on
[Linux](world-editor.md#start-on-linux). These commands change the local
North Gate draft, its runtime pin and the saved level. They leave the
published world, Saltwind and the source meshes alone.

```sh
python3 -B unreal/Tools/move_rest.py -58
python3 -B unreal/Tools/move_rest.py -58 --write
bash tools/world_editor.sh check worldbuilding/north_gate.json
bash tools/world_editor.sh site --plan
```

The [move tool](../unreal/Tools/move_rest.py) moves all eleven brushes
and the view pin together. Only the second command writes the draft.
Review the diff and the printed `fit.json` path. The preview uses a
temporary export. It does not update the runtime pin or save the level.
For this move expect **102 moves, 113 unchanged** and an empty
`conflicts` array. The report lists each moving ID, both draft hashes,
both snapshot hashes and the two north edges.

If an object is in the way, the command stops and reports its label
and level path. Inspect the object in the Outliner and move it yourself
or choose another position. Save and close the editor, then plan again.
The check uses conservative component bounds over the floor and eaves,
including meshes with collision disabled. A manual attachment to a
moving part also needs review. No prop is automatically deleted.

When the plan is clear, pin the export and apply it.

```sh
bash tools/world_editor.sh runtime --update
bash tools/world_editor.sh site --apply
bash tools/world_editor.sh site
bash tools/world_editor.sh game
```

If the level is still fitted to an earlier revision, play uses the
[greybox](north-gate-placement.md#play-the-saved-level) until the fit
succeeds. An unchanged apply skips the map save. To return to the
middle, repeat the sequence with `-57`. Inspect the draft, config and
level together before committing.

## What survives

- Each placed actor has one `Saltwind.` tag. The [slot](../unreal/Tools/roadside/fit.py)
  identifies the assembly, structural role and fixed local joint in
  millimetres. For example, `Saltwind.rest.footing.-3500.-2000.0` is the
  southwest foot. Its attached shell moves with the stone. Labels,
  folders, the order in the Outliner and the order of the site references
  can change. Keep the tag on the original. Remove it from a duplicate
  intended as a hand-placed prop.
- The [importer](../unreal/Tools/roadside/editor.py) updates existing
  actors in place. It stops on an unknown, missing, duplicated, detached
  or manually moved part. Inspect those conflicts before reapplying.
  The site stores **Applied Draft Hash**, **Snapshot Hash** and
  **Rest North** with the saved pieces.
- Label edits and brush reorders that produce the same boxes can update
  the revision with zero moves. The approved fingerprints cover the
  exported boxes, materials, world inputs and landscape relief pins.
  Changing brush order can change geometry because the last brush wins.
  Other shapes and locations require a new fit review.
- A continuous bed sits 2 cm below the stone. The three pad positions
  share the same ground mesh and 172 trunks. A reimport never rebuilds
  the ground. The [planting report](roadside-forest.md) records edits
  on individual forest instances alongside the assembly report.
  The one-time [site bake](north-gate-placement.md#play-the-saved-level)
  remains a separate operation for an empty copy.

## Rehearsal

`bash tools/world_editor.sh test` runs an [in-memory rehearsal](../unreal/Tools/roadside/rehearsal.py)
and checks the saved game. A non-colliding prop blocks a move. Once
clear, the frame moves, then two more imports preserve all actor GUIDs
and the edited label. The rehearsal never saves a level.

A second run in a disposable UE 5.9.0 copy used actual draft exports,
separate editor processes and saves. Moving north and then two metres
south retained all 215 actor GUIDs. A prop across the new entrance
stopped both preview and apply. A prop off to the side stayed put.
Reversing the saved reference array, renaming a stone, editing labels
and exchanging two independent brushes preserved the assignments.
Both unchanged imports and the rejected moves left the map byte-for-byte
intact. The three captures above use the Linux game in `-game` mode,
Epic, **After rain**, 1920 × 1080 at X = −3.58, Z = −53.
