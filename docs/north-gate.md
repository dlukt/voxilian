# North Gate reference walk

## Working copies

Start [World Builder](world-editor.md#start-on-linux) with
`bash tools/world_editor.sh`. Select the level and the draft separately.

1. In **File → Open Level…**, open [NorthGate](../unreal/Content/Maps/NorthGate.umap)
   under **Content → Maps**. Check the level tab says **NorthGate**.
2. In World Builder's draft menu, choose [north_gate.json](../worldbuilding/north_gate.json).
   Check **north_gate** appears above the plan. Opening a level alone
   leaves the active draft unchanged.
3. Use **Draft items → Forest waystation** to find the shelter.
   Click **Check routes** before editing.

Save lighting, bookmarks and placed objects in the level. Save brushes and
pins in World Builder. The [starter level](../unreal/Content/Maps/Saltwind.umap)
and [starter draft](../worldbuilding/saltwind.json) remain the defaults.

### U1-T1 verification

Created the draft with **New or save a copy… → Copy** and the level with
**File → Save Current Level As…**. On 29 December 2026 a fresh UE 5.9.0
session on Linux loaded `/Game/Maps/NorthGate` with zero Map Check errors
or warnings. Both **Check routes** and the command below passed on classic
terrain and three procedural seeds. The initial copy contained 12 brushes
and six pins. The draft matched Saltwind byte for byte and both starter
files retained their original SHA-256 checksums.

```sh
bash tools/world_editor.sh check worldbuilding/north_gate.json
git diff --exit-code 8680b18 -- worldbuilding/saltwind.json unreal/Content/Maps/Saltwind.umap
```

## Site plan

[![The 100 by 100 metre art area and the approach from the north gate to the bench](media/north-gate-plan.svg)](media/north-gate-plan.svg)

North decreases Z. The four **Art area** pins mark the outermost squares
of `X = [-50, 50)`, `Z = [-96, 4)`. The overview shows the boundary
coordinates. The detail shows square indices at one metre per square.
Only the route and nearby geometry are shown.

Open **Big plan** and enable **Collision** to see under the roof.
Under **Draft items**, select **Shelter · bench**, **Shelter · left post**
or **Shelter · right post** to outline each footprint. The first four
pins are A–D in walking order. All new pins leave the relief unchanged.

| What to preserve | Squares at Y = 0, endpoints included |
|---|---|
| Forest track to the fork | Keep X −5 through −1 clear from Z −84 through −25. A–B follows the east edge at X 0. |
| Timber posts | Occupied at (4, −35) and (4, −28). The six squares between them stay open. |
| Approach | (3, −31), (4, −31) and (5, −31) are open before, at and after the threshold. |
| Bench | Planks block X 10 from Z −33 through −30. The attempted step from D lands against (10, −31). |

## Godot round trip

```sh
bash tools/world_editor.sh play worldbuilding/north_gate.json
```

Press **Page Down** once to start at **North gate**. Walk five metres
north to **Forecourt**, turn east, then walk seven metres across the
threshold to **Forest waystation**. Continue to **Bench approach** and
hold forward. X stops at 9. Turn west to the forecourt, then south to
the gate. For inspection, **Page Down** cycles through the pins.

On 29 December 2026 both the windowed Godot 4.8 client and the
[headless walk](../tools/north_gate_walk.gd) reached A–B–C–D and
returned via C and B to A. The check uses the classic draft snapshot
and the offline player's movement input. It exercises the blocked step
without teleporting between stops. The published v1 world has no bench.

```sh
bash tools/world_editor.sh test-walk
```

This command requires Go and Godot. It runs in the Godot CI job and in
`bash tools/world_editor.sh test`. A successful run prints `North Gate OK`.
