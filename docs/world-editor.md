# Voxilian World Builder

Design the map in Unreal Engine 5.9, then walk it with the existing Godot 4.8 controls. The editor loads the classic server world and applies one local draft on top. You can work without a running backend, database or account.

The [Unreal roadmap](unreal-roadmap.md) and [task checklist](unreal-implementation-plan.md)
follow the north gate draft through the first playable UE scene and into the full game.
Use the [site plan](north-gate.md#site-plan) to follow the route or run
`bash tools/world_editor.sh test-walk` to check the bench and the return trip in Godot.
The North Gate game reads a [checked runtime snapshot](north-gate.md#runtime-snapshot)
of the saved draft. To see the public world instead, run
`bash tools/world_editor.sh replay` for the
[offline Saltwind arrival](../testdata/replay/README.md#play-in-unreal).
The separate [online game](unreal-online.md) opens a browser sign-in
when you ask to join a development server.

![The World Builder panel and Saltwind in the Unreal level editor](media/world-builder.webp)

## Start on Linux

Run these commands from the repository root. You need Go 1.27 and an Unreal Engine 5.9 installation with the Linux C++ toolchain. The walkthrough uses Godot 4.8. The material installer and test command use Python 3.

```sh
bash tools/world_editor.sh
```

This builds the Go helper and the C++ editor module, opens [Voxilian.uproject](../unreal/Voxilian.uproject) and brings up **World Builder**. Reopen the panel from the **Window** menu. If Unreal is installed elsewhere, set `UE_ROOT` to the directory containing `Engine/`. Set `VOXILIAN_GODOT` to the absolute path of your Godot binary if it is outside `PATH`. Allow time for shader compilation on first launch.

The launcher targets Linux and was tested with UE 5.9.0. Rebuild and run the checks below when upgrading the engine. Use **Walk in Godot** to explore unsaved changes and the normal Godot project for practice, replay and online play. To [play the checked North Gate map in Unreal](north-gate.md#play-in-unreal), open the **NorthGate** level and press **Play**, or run `bash tools/world_editor.sh game` from the repository root.

## First build together

For the [North Gate reference walk](north-gate.md#working-copies), open the existing copies. To try your own changes, start here.

1. Open the **saltwind** menu, select **New or save a copy…**, enter an unused name such as `my_waystation` and click **Copy**. **Blank** starts a fresh draft over the base world.
2. Open **Draft items** and choose **Forest waystation**. This pin sits just beyond the north gate. Select **Shelter · bench** to inspect its footprint under the roof.
3. Move the bench by dragging its selected outline or editing **X** and **Z**. **Undo** and **Redo** apply to the draft. Click **Save** for [worldbuilding/](../worldbuilding/).
4. Select a walkable square on the plan and press **Walk in Godot**. The walkthrough includes unsaved edits. Close it and run again to pick up more changes.
5. Press **Check routes** before sharing. Send the JSON filename and describe what you want to change in German, English or both. For example, “In `my_waystation.json`, verlängere das Vordach um zwei Meter nach Westen. Keep the entrance open and check the route to Pinewatch.”
6. After a collaborator changes the file, use **Reload from disk**. The editor refuses to overwrite a draft that changed externally. Save a copy first to keep both versions.

The panel writes recovery copies under `unreal/Saved/WorldBuilder/Recovery/` after edits. After an interrupted session choose **Recover** in the draft menu. This creates a separate JSON file and preserves the original. Save or explicitly discard to clear the current session's backup.

## Read and edit the plan

For the North Gate draft, [move the forest rest](roadside-import.md)
to shift all eleven brushes and the view pin together. The import
preview reports conflicts with props in the saved Unreal level.

**Big plan** opens a resizable second view. Both views share one draft, selection and zoom. North is up. Use the wheel to zoom around the pointer and drag with the right or middle button to pan. **Overview** fits the atlas. **Go to** lists destinations and **Focus** returns to the last picked location. **Eye level** looks north from that square.

[![Overview of the mainland and the two separate districts](media/world-plan.webp)](media/world-plan.webp)

| Tool | Use |
|---|---|
| **Select** | Click to aim the 3D viewport. Click a draft item and drag again to move it. **Draft items** also lists hidden and overlapping items. |
| **Box** | Choose a material, base **Y** and height **H**, then drag a rectangle. Release inside the plan to place it. **W** runs east, **D** south. A single click places one square. |
| **Pin** | Click to leave a named location and a note. **Radius** and **Rise** optionally shape the Unreal landscape. |
| **Earlier / Later** | Change application order. The last brush wins. Pins stay after terrain brushes. |
| **Copy / Delete** | Duplicate the selected item one metre east or remove it. |
| **Zones** | Outline districts, volumes, islands and portal triggers. Hover for names, flags and destinations. |
| **Spawns** | Show NPC and encounter locations with hostile radii. Gold marks settlements, blue marks mana nodes, purple marks portals and turquoise marks draft pins. |
| **Collision** | Inspect the server's walking plane. Red blocks movement. Green is open at foot height. Use this view to see rooms under a roof. |

[![Collision view revealing the Western Vaults](media/world-collision.webp)](media/world-collision.webp)

All numbers are in metres. X increases east, Y up, Z south. The atlas spans `[-576,576)` in X, `[-1,15)` in Y and `[-256,256)` in Z. Each brush includes its minimum corner and excludes its maximum corner. Unreal centimetres are `(-Z, X, Y) × 100`.

* Pave a path with **cobble**, **Y = -1**, **H = 1**. The surface ends at walking height.
* Block a square with **stone**, **Y = 0**, **H = 3**. Even water blocks walking at Y = 0.
* Cut a doorway with a later **air** brush at **Y = 0**. Keep the structural floor intact.
* Put a roof at **Y = 3**, **H = 1**. The v1 movement test samples the feet and does not check head clearance.

Use **Ctrl+S**, **Ctrl+Z** and **Ctrl+Y** with the plan focused. Text fields commit on Enter or loss of focus. Unreal's viewport has its own level undo history. Draft history holds up to 64 changes.

## Landscape and art

1. To keep the starter level pristine, use **File → Save Current Level As…** and choose a map under `/Game/Maps/`. The starter uses a standard, non-partitioned level.
2. Click **Landscape** in World Builder. After confirmation it creates a native 567 × 630 m mainland terrain at one metre per quad. A second Landscape is refused. The detached Western Vaults and Underworld retain their reference floors.
3. Press **Shift+2** for [Landscape mode](https://dev.epicgames.com/documentation/en-us/unreal-engine/editing-landscapes-in-unreal-engine). Expand **Edit Layers → Layers** and select the unlocked **Sculpt** layer before using a brush. Leave the lower **Voxilian Relief** layer locked.
4. To change the shared height sketch, select or add a mainland pin. Set **Rise** from −64 to +64 m and **Radius** from 1 to 192 m. A positive rise adds a hill. A negative rise creates a hollow. Zero radius clears the effect. Each contribution fades smoothly to zero at the rim. Overlapping contributions add together.
5. Choose **Update relief** and confirm. This rebuilds just the generated height layer from **all pins in the active draft**. A draft without height pins flattens that layer. The separate Sculpt layer stays intact. The tool checks the original transform, size, layer identity and lock before updating.
6. Save the **level** in Unreal to keep the terrain, lighting and placed art. Save the **draft** in World Builder to keep the brushes, locations, notes and relief parameters.

![Native Landscape sculpting above the locked relief layer](media/world-landscape.webp)

**Atlas** toggles the transient voxel reference. **Floor** hides the reference ground. With a Landscape in place, authored paths and plazas remain as flat alignment guides. Turn **Atlas** off to inspect the art by itself. If the reference disappears, exit Unreal's Game View with **G**. The reference meshes stay out of saved levels and have no Unreal physics collision.

At the [North Gate forecourt](north-gate-placement.md#check-the-fit) and
in the [forest](north-gate-forest.md), **Atlas** draws coloured outlines
over the saved level. Look for turquoise at the ground, orange on shapes
that start at foot level and gold higher up. Turn the reference off to
inspect the trees and the shelter by themselves. Select **Waystation**
in the Outliner to inspect the instanced plant groups in Details.
Use `bash tools/world_editor.sh site` to check the saved placements against
the approved draft. To [replant the forest](roadside-forest.md) and
keep individual edits, save the level, close the editor and try
`bash tools/world_editor.sh site --plan --seed 992`.

The [Landscape edit layers](https://dev.epicgames.com/documentation/en-us/unreal-engine/landscape-edit-layers-in-unreal-engine) are visual terrain. **World v1 walks on the fixed Y = 0 plane.** Hills, native props, lights and pin text cannot change server collision. Keep paths aligned with the walking plane until the server and both clients share an elevation model. Caves and overhangs can use separate meshes and the voxel reference.

## Optional PBR preview

The [asset plan](unreal-budgets.md#what-goes-into-git) lists the source
files and Unreal packages to keep when authoring production materials.

Close Unreal and run the following to install the local material set. This step requires a Vulkan-capable GPU and downloads missing source textures from Poly Haven. A plain launch uses fallback colours when materials are absent.

```sh
bash tools/world_editor.sh surfaces
bash tools/world_editor.sh
```

The [source manifest](../unreal/Tools/polyhaven.json) records artists, real-world tile sizes and SHA-256 digests for 16 [CC0 texture sets from Poly Haven](https://polyhaven.com/license). The [installer](../unreal/Tools/surfaces.py) imports 1K albedo, DirectX normal and packed ambient occlusion, roughness and metallic maps. It creates 27 textured material variants and four translucent materials. This gives the voxel blockout a material preview. Production meshes, foliage and lighting still need an art pass.

The **Surfaces** toggle controls the reference preview. A custom Unreal material at `/Game/Surfaces/MI_stone`, for example, takes priority over `/Game/PreviewSurfaces/MI_stone`. Use the names in [world.toml](../backend/voxilian/world.toml). The download cache in `build/world-editor/textures/` and generated `unreal/Content/PreviewSurfaces/` are ignored by Git. Keep custom art outside both directories.

A new Landscape takes the available grass material when **Surfaces** is enabled. If a level references generated materials, run **surfaces** on each workstation before opening it, or assign a project-owned Landscape material. Disable **Surfaces** before creating the Landscape to leave that slot unassigned.

## Walk, check and export

The offline walker uses the existing Godot scene, player, chunk decoder and renderer. It streams the classic cells around the player from a local snapshot. **WASD** moves, **Shift** runs, **F2** switches look modes, **Esc** releases the pointer and a click resumes. **R** returns to the start, **Home** to Saltwind, and **Page Up / Page Down** visit draft pins. A blocked start searches nearby open squares and falls back to home. Portal triggers send you to the configured destination. This preview has no live actors, combat or login.

```sh
bash tools/world_editor.sh check worldbuilding/saltwind.json
bash tools/world_editor.sh play worldbuilding/saltwind.json
bash tools/world_editor.sh build
bash tools/world_editor.sh test
```

**Check routes** runs the [server loader](../backend/voxilian/internal/world/) and editor checks on classic terrain and procedural seeds 0, 257 and 18446744073709551615. It checks release constraints, settlement and spawn access, mana nodes, encounter areas and portal routes. These seeds sample procedural growth. The check cannot guarantee every possible seed or replace a playtest.

**Export layer** runs those checks and writes a reviewable TOML layer in `unreal/Saved/WorldBuilder/<draft>.toml`. A layer needs at least one brush. Notes and relief stay in JSON. The [example draft](../worldbuilding/saltwind.json) uses one entry per line so edits are easy to review. The schema accepts up to 4096 brushes and 512 pins in a 1 MiB UTF-8 file.

The [Go helper](../backend/voxilian/tools/worldbuild/) stages changes in a temporary atlas. Nothing here publishes a world, changes a database or rewrites the pinned files in `backend/voxilian/seed/world/`. A release needs a separate review of the [versioned world contract](backend-spec.md), its client digests and parity tests.
