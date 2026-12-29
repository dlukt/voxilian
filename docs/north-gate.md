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
