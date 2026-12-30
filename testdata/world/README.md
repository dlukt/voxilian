# World v1 in Go, Godot and Unreal

Run `bash tools/world_editor.sh test` from the repository root with
Godot 4.8, UE 5.9, Go and Python 3.11 or later. This checks the published
layout, runs the Go world tests and the Godot contract, then requires
four Unreal editor tests under `Voxilian.Runtime.WorldV1`.

| Check | Shared input | What to compare |
| --- | --- | --- |
| Address | [Chunk example](chunk_v1.hex) | Cell (−2, 3), chunk 3 starts at (−48, −1, 112) metres. The plank at (−45, 0, 112) has offset 259. |
| Classic | [Chunk example](chunk_v1.hex) | Decode 4,096 materials in X, Z, Y order. Reject invalid counts, repeated adjacent runs, unknown materials and incomplete or extra bytes. |
| Portals | [Two test gates](portal.toml) | Include the minimum face and exclude the maximum on all three axes. Check each destination. Go decides when a player transfers. |
| Procedural | [88 terrain examples](procedural.toml) | Compare every generated material at 22 addresses for each of four seeds. Combine the two unsigned 32-bit words in low, high order. |

The [Go reference test](../../backend/voxilian/internal/world/godot_growth_test.go)
regenerates the examples in memory. [Godot](procedural.gd) and
[Unreal](../../unreal/Source/Voxilian/Private/World/WorldV1Tests.cpp)
read the same file directly. Seeds include zero, bit 63 alone, a mixed
value and all bits set. Unreal also toggles each bit in isolation and
checks that it changes terrain somewhere in the sample.

## Published layout

The [native generator](../../unreal/Source/Voxilian/Private/World/GeneratorV1.cpp)
uses the same [layout](../../backend/voxilian/seed/world/atlas.toml)
and [material IDs](../../backend/voxilian/world.toml) as Go and
[Godot](../../world/generator.gd). It paints the ordered boxes first,
including erasures. It grows features only on clear 8 × 8 metre tiles
away from reserved sites, encounters, districts, volumes and gates.
A view at the map edge can include chunks beyond the atlas. Those
chunks contain solid stone throughout in both modes.

[world_v1.py](../../unreal/Tools/world_v1.py) translates published layout
data into [numeric tables](../../unreal/Source/Voxilian/Private/World/AtlasV1.inl).
The three published gates are distinct from the test pair above. The
tables contain no generated terrain, local edits or fixture answers.
Keep local drafts separate from the [published arrival](../replay/README.md).

To check the shared data without installing Unreal, run the following.

```sh
python3 -B unreal/Tools/world_v1.py --check
go -C backend/voxilian test -count=1 ./internal/world
bash .github/scripts/client_test.sh
```

For an intentional public layout revision, review world compatibility
and the Go and Godot checks before regenerating the native tables with
`python3 -B unreal/Tools/world_v1.py`. A local draft never needs this step.
