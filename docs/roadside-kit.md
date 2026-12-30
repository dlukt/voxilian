# A covered seat on the way to Far ridge

Walk north from [stop B](north-gate.md#site-plan) along the soil track.
The open shelter on the right is **Forest rest** in the [local draft](../worldbuilding/north_gate.json).
Enter from either end. Look west from the bench across the wheel marks,
then continue north to the fork. The shelter has no rear wall.
To slide the whole frame along the track, [preview the move](roadside-import.md).

[![View from the road toward the open oak frame and covered seat](media/north-gate/rest-angle.webp)](media/north-gate/rest-angle.webp)

| Approach from the gate | Return from the fork |
|---|---|
| [![Looking north along the track toward the south entrance](media/north-gate/rest-approach.webp)](media/north-gate/rest-approach.webp) | [![Looking south toward the north entrance and town beyond](media/north-gate/rest-north.webp)](media/north-gate/rest-north.webp) |
| [![Three metres clear between the stone feet](media/north-gate/rest-enter.webp)](media/north-gate/rest-enter.webp) | [![Oak boards and trestle seat under the eaves](media/north-gate/rest-seat.webp)](media/north-gate/rest-seat.webp) |

## Two assemblies

The [parts list](../unreal/Tools/waystation/layout.py) describes both
frames in local centimetres. Use +X north, +Y east and +Z up. Their
origins sit on the finished floor under the middle of the ridge. Every
piece is at unit scale. Quarter turns keep the grain and bevels intact.

| | [Waystation](waystation-kit.md#dimensions-and-pivots) | Forest rest |
|---|---|---|
| Unreal origin, cm | (3100, 800, 0) | (5300, 350, 0) |
| Ridge direction | East toward the window | North along the track |
| Pad | 8 × 8 m | 5 × 8 m, 22 limestone squares around three 1 × 6 m strips |
| Bearings | Two posts and a masonry wall | Four posts, 7 m apart along the road and 4 m across |
| Seat | Front edge at world X = 10 | Front edge at X = 5, Z from −55 to −51 |
| Slate per slope | Three panels, 42 courses | Two panels, 28 courses |
| Eave to ridge axis | 394 to 662 cm | 360 to 538⅔ cm |
| Placement count | 109 plus four paving strips | 102 |

**Reuse.** Of 28 mesh types at the rest, 24 came from the waystation.
Those account for 64 of its 102 pieces. Two ties run lengthways. Two
collars span them and carry the ridge. Each half of the roof covers a
333⅓ cm run at the original 268 in 500 pitch. The five 2 m copper
caps, both finials, slate, bench, feet and all surface materials carry
over. The only new cuts are `ShortDeck` (two 16-board panels),
`ShortRafter` (30), `ShortVerge` (four) and `ShortKing` (two 58 cm
posts). All four are generated alongside the original meshes.

## Fit a joint

Open a mesh in **Content → Waystation** and use the
[Socket Manager](https://dev.epicgames.com/community/learning/knowledge-base/4yxE/unreal-engine-how-do-you-add-a-socket-to-a-static-mesh)
to inspect its connections. The [joint table](../unreal/Tools/waystation/joints.py)
defines 95 named sockets across 39 meshes. Work from bearing centres.
Slate overlaps, pegs and bevels extend beyond those points.

Run with `PYTHONPATH=unreal/Tools python3 -B` from the repository root.
This fits one lengthwise tie at the west edge, then turns a collar
inward. `fit` aligns the new pivot unless a third argument names a
specific socket on the incoming piece. Yaw is relative to the parent.

```python
from waystation.joints import Placement
from waystation.layout import assembly, rest

foot = Placement("FootingA", (-350, -200, 0))
post = foot.fit("Post", "PostA")
tie = post.fit("Head", "Tie", "EndA")
cross = tie.fit("PlateA", "Collar", "BearingA", yaw=90)
assert tie.point("EndB") == (350, -200, 350)
assert cross.point("BearingB") == (-350, 200, 398)
assert (len(assembly()), len(rest())) == (109, 102)
```

The [shell inclusion](saltwind-wall.md#shell-inclusions) is a single
10 × 10 cm projection on the southwest footing. The `Fossil` socket
sits 37 cm above the floor on its west face. `MI_SW_Shell` tints the
linear mask from the original SVG. The socket and decal move with the
block. Use the [kit rebuild](waystation-kit.md#reproduce-the-study) to
rebake the mask or joints in a disposable copy.

[![Two pale mineral rings on one cut stone, above the moss](media/north-gate/rest-detail2.webp)](media/north-gate/rest-detail2.webp)

## Check the fit

The local revision `64708a4af21d68db490134f6950fb89a6bdaacd7`
changes 152 voxels relative to the [inn lighting pass](north-gate-review.md#market-follow-up).
The only eight new obstacles at foot level are the four posts and
the four seat cells. X = [2, 5) stays clear from end to end. The
five-metre track at X = [−5, 0) stays open. This build kept all 172 trunk
positions. Three taller crowns clear the eaves. The subsequent
[forest pass](roadside-forest.md) moves five trunks in the east.

```sh
bash tools/world_editor.sh runtime
python3 -B unreal/Tools/test_waystation.py
python3 -B unreal/Tools/test_woodland.py
bash tools/world_editor.sh kit
bash tools/world_editor.sh site
bash tools/world_editor.sh test
```

The [source tests](../unreal/Tools/test_woodland.py) check branch and leaf
triangles against the pad and eaves. The [site check](../unreal/Tools/north_gate_site.py)
reloads the native map. The [game test](../unreal/Source/Voxilian/Private/NorthGateGameTests.cpp)
compares both pads against the exported obstacles. In a separate capture
run the Godot and Unreal walks agreed on 9,437,184 material samples and
36,456 directed steps, including 1,470 blocked steps.

The images above are from the UE 5.9.0 Linux development game in
`-game` mode at 1920 × 1080, Epic, **After rain**, with fixed camera
stops at eye height and a detail view at 37 cm. The published world
and the original Saltwind map are unchanged.
