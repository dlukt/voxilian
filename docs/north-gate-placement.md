# Fit the waystation to the draft

Open **Maps → NorthGate** and [select the North Gate draft](north-gate.md#working-copies).
Under **North Gate / Waystation** in the Outliner, select an individual
mesh to inspect a joint or the parent to see the whole assembly.
Use the draft to edit gameplay. Moving a prop in the level only moves the art.

With **Atlas** and **Floor** on, the [editor](../unreal/Source/VoxilianEditor/Private/AtlasScene.cpp)
draws the draft over this part of the level as boxes with coloured edges.
Turquoise outlines trace the top of the ground, orange marks shapes
starting at foot level and gold marks higher shapes, including the
roof. Use **Collision** on the plan for the exact blocked squares.
The colours here indicate height. They do not change the simulation.

Turn **Atlas** off to see just the placed meshes. The town beyond the
gate disappears from the viewport because it belongs to the reference.
The [kit](waystation-kit.md), paved forecourt and [forest](north-gate-forest.md)
stay in the level. Turn **Atlas** back on after the check. Press **G** to
exit Game View if the guides are still missing.

## Check the fit

Use [bookmarks 1–4 at fixed exposure](north-gate.md#editor-bookmarks)
with **Surfaces** off. These pairs were captured in the UE 5.9.0 editor
on Linux on 30 December 2026, before planting the forest at U4-T3.
Open a frame to inspect it at 1920 × 1080.

| Stop | Atlas on | Atlas off |
|---|---|---|
| A · Look north along the track. The stone base stays to the right of the route. | [![Gate with reference](media/north-gate/atlas-a.webp)](media/north-gate/atlas-a.webp) | [![Gate and edge of the paving](media/north-gate/art-a.webp)](media/north-gate/art-a.webp) |
| B · Look between the posts. The limestone and planks meet the cobbles at foot level. | [![Entrance with post boxes](media/north-gate/atlas-b.webp)](media/north-gate/atlas-b.webp) | [![Open entrance](media/north-gate/art-b.webp)](media/north-gate/art-b.webp) |
| C · The bench starts at the orange front edge. The window stays clear. | [![Window and seat guides](media/north-gate/atlas-c.webp)](media/north-gate/atlas-c.webp) | [![Bench below the window](media/north-gate/art-c.webp)](media/north-gate/art-c.webp) |
| D · Turn back. Neither footing extends into the six-metre entrance. | [![Threshold and draft outlines](media/north-gate/atlas-d.webp)](media/north-gate/atlas-d.webp) | [![Threshold from the inside](media/north-gate/art-d.webp)](media/north-gate/art-d.webp) |

The two posts have a stone base covering their blocked square. The
timber narrows above it. A low bench occupies the four blocked squares
in front of the window. Four [paving strips](../unreal/Tools/waystation/court.py)
cover the remaining 76 m² around the 8 × 8 m pad. The relief comes
from the [same CC0 scan](saltwind-materials.md) as the colour and normal
maps. It tapers to zero at every strip boundary. The v1 walk stays
on Y = 0 throughout. The original lighting leaves the bench in deep
shade. Light and terrain still have separate review steps.

## Play the saved level

Run `bash tools/world_editor.sh game` or use **Play** in the NorthGate
level. The [game mode](../unreal/Source/Voxilian/Private/NorthGateGame.cpp)
loads the complete snapshot for movement independently of the editor
checkbox. At U4-T2 the [site](../unreal/Source/Voxilian/Public/NorthGateSite.h)
covered X = [0, 14), Z = [−36, −26), Y = [−1, 7) in world metres.
It replaced the drawing of 19 of the original 2,734 boxes with 109 pieces
of the shelter and four paved strips. The [planted area](north-gate-forest.md)
surrounds these same 113 pieces. The [forest rest](roadside-kit.md)
adds 102 pieces farther north, bringing the total to 215.

The site's stored revision includes the [approved gable](waystation-kit.md#compare-the-outline)
and the forest footprint.
An unexported edit still fails the normal snapshot check. If a newly
exported revision has been pinned but the site has not been fitted to
it, play hides these meshes and draws the entire current greybox. This
also applies to edits elsewhere in the draft. Inspect the new fit
before changing the site revision. A check of the stored pin alone
cannot detect a hand-moved actor. Use the [import preview](roadside-import.md)
to check placement IDs, manual edits and conflicts before moving the rest.

```sh
bash tools/world_editor.sh site
bash tools/world_editor.sh test
```

The [site check](../unreal/Tools/north_gate_site.py) loads the saved map
in a separate commandlet. It compares mesh assignments, attachments,
transforms, collision and navigation settings against the approved
assembly. The [game test](../unreal/Source/Voxilian/Private/NorthGateGameTests.cpp)
compares visual bounds at every square centre with foot-level occupancy.
This catches a missing post or an extra barrier. Bounds cannot detect
every gap within a square, so inspect the pairs as well.

To reproduce the **current** placement, use the level immediately before
placement in a disposable copy. The rebuild needs NumPy, Pillow, the
[pinned displacement map](../unreal/Tools/saltwind_sources.json) and
[forest inputs](../unreal/Tools/woodland/sources.json). It uses the network
on the first fetch. The site check above is offline.

```sh
scratch=$(mktemp -d)
git archive HEAD -- . ':(exclude)unreal/Content/NorthGate' ':(exclude)unreal/Content/Woodland' | tar -x -C "$scratch"
git show 41b2ebe:unreal/Content/Maps/NorthGate.umap > "$scratch/unreal/Content/Maps/NorthGate.umap"
cd "$scratch"
bash tools/world_editor.sh site --place
bash tools/world_editor.sh site
```

The [daylight step](north-gate-light.md) replaces the four blockout lights,
adds cloud materials and applies the wet paving along the track.
The placement command refuses an existing site, forecourt or forest directory.
Keep the interactive editor closed when authoring packages.

## What the game draws

[![Stop B in the Linux build with the draft visible beyond the shelter](media/north-gate/placed-b.webp)](media/north-gate/placed-b.webp)

This intermediate Linux x86-64 build shows the placed shelter against
the surrounding greybox. On 30 December 2026 both the packaged game
and an uncooked `-game` run with a fresh shader cache loaded the 113
pieces and reached A again after 400 simulation ticks. The materials
were visible in all four captures, including the first approach. The
cook reported zero errors and zero warnings. Vulkan still reported
outstanding allocations at shutdown, as in the
[greybox run](unreal-budgets.md#linux-greybox-baseline).

In a disposable copy, moving the bench one metre south failed the
normal export check. After intentionally pinning that edit in the
copy, play showed the moved greybox bench with the old art hidden.
Restoring the approved draft and rebuilding from the pre-placement
map passed the offline site check again.
