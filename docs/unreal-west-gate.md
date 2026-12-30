# Through the west gate together

Use a fresh [Unreal](unreal-online.md) character and a separate
[Godot](client-guide.md) account on the same disposable v1 server. Try
the default classic world first. For the second run set
`VOX_WORLD_MODE=procedural` and `VOX_WORLD_SEED=125` on a separate server
with its own database. [Keep its descriptor stable](../backend/voxilian/README.md).
The local North Gate draft stays outside both worlds.

| Unreal | Godot |
| --- | --- |
| ![West gate from the road in Unreal](media/online/gate-road-ue.webp) | ![The same gate marked Western Vaults in Godot](media/online/gate-road-gd.webp) |

## Take the west road

1. Step apart at the market. Press **F3** in Unreal. Face west (270°)
   and run along the road at Z near zero. Keep holding **Shift + W**
   through the opening around X = −85 m.
2. Stop just inside the Western Vaults. The server lands each player at
   X = −224 m. A held key can carry you past it. The market disappears,
   the **Portals** counter reads **1** and no character screen appears.
   Wait for the other traveler. Crossing a tick apart can briefly put
   you in different districts.
3. Turn east (90°) and exchange a local chat line. Run through the
   opening marked **West Road** in Godot. After the landing at X = −80 m
   check **Portals 2**, stop and have the other player answer.
4. Continue east into town. Release movement, wait for the local and
   server positions to agree, then check the pack with **Tab**. Each
   traveler still has a mace and 500 coins. Sign out.

| Into the vault on classic terrain | Back on the west road |
| --- | --- |
| ![Unreal landing while the server is sending terrain](media/online/gate-vault.webp) | ![West road while the rest of the mainland loads](media/online/gate-return.webp) |

## Read the terrain counter

**Chunks** counts confirmed blocks of 16 × 16 × 16 voxels in the
current view. Classic receives them in 218 messages. Procedural builds
them from the announced v1 seed. The two districts have separate sets
of cells. Visible figures need terrain under them, even if the server
has introduced them already. A departing figure can disappear before
the corresponding removal message arrives.

A confirmed classic crossing may add **preview** to that counter.
Unreal uses the fixed v1 layout within a six-by-six chunk square around
the landing, clipped to the current view. The camera, prediction and
renderer can use that ground immediately. An actual chunk replaces its
preview. Different bytes also refresh shared edges and shadows. Matching
bytes leave the mesh in place. Unknown ground stays blocked. Preview
never completes entry or initiates a transfer.

| Facing the exit in Unreal | Looking at the same opening in Godot |
| --- | --- |
| ![Inside the procedural vault in Unreal](media/online/gate-east-ue.webp) | ![West Road exit from the procedural vault in Godot](media/online/gate-east-gd.webp) |

## Linux checks

On 2026-12-30 we ran the packaged Unreal Engine 5.9.0 Development game
(`447a480`, Epic, 100% scale) alongside Godot 4.8 (default settings,
60 FPS cap). Both used 1440 × 810 windows in separate virtual X displays
on the [Linux reference PC](unreal-budgets.md#test-machines) with NVIDIA
620.85.02. The Godot client, Go server and v1 world inputs match
`86d10ea`. We used scripted keyboard and mouse input, separate accounts
and local servers. All captures are from the games. Figures are
temporary. These checks cover behavior on one computer. They do not
measure graphics performance or internet latency.

First we interrupted Unreal after receiving one classic chunk or one
procedural cell snapshot. The client never received world-ready (219)
on that attempt and never showed a partial world. After signing in again
we waited for both players to enter and added 120 ms of delay in each
direction on both game connections. Each successful journey had one
welcome, one 219, two portal transfers and two local messages delivered
once apiece. The owner kept handle 1. Neither client had duplicate
travelers. Both signed out with the same positions and pack contents
as the final server state.

The first three measurements show Unreal / Godot. A retirement (206)
removes a handle, including ordinary movement out of view. Counts
include the full trip from the market and back. Cells
can leave the subscription before all four classic chunks arrive.

| World | Cell snapshots | Terrain messages | Retirements | Unreal owner updates | Unreal corrections |
| --- | ---: | ---: | ---: | ---: | ---: |
| Classic | 179 / 182 | 688 / 712 | 97 / 108 | 273 | 0 |
| Procedural, seed 125 | 179 / 182 | 0 / 0 | 95 / 103 | 273 | 2 |

On the classic Unreal connection the server wrote the block beneath
the player 15 ticks after entering the vault and 12 after returning
(750 and 600 ms at 20 Hz). These are differences between server
ticks. Distant buildings can still appear in stages. The road under
the player was already visible on both landings.

The two transfers are separate from [movement corrections](unreal-movement.md).
They count once each even if both a snapshot and a movement report
describe the landing. Identical held inputs can span several packets.
On build `b49001a` we saw 10 corrections in 276 reports on classic
and 11 in 278 on procedural. Matching the held motion by server ticks
avoids treating early or late repeated packets as a change of pace.
The two corrections in the new procedural run were both on stop reports
(ticks 10731 and 11038). A separate classic run with 240 ms each way
in the editor game had one correction in 283 reports while stopping.
These are individual runs. The client can still correct after release
while a stop is in flight.

## Repeat the purchase with each buyer

Run the [fletcher visit](unreal-market.md) twice per world with fresh
characters, swapping the buyer. We left the connection delay off for
these visits. In each pair the buyer signed out and came back. A
single traveler was visible to each player when together. Both local
messages reached both players once. Each visit produced exactly one
buy request, no error frames and the following saved inventories.

| World | Buyer | After signing back in | Other player |
| --- | --- | --- | --- |
| Classic | Maren (Unreal) | 300 coins, 20 arrows | Flint (Godot), 500 coins, 0 arrows |
| Classic | Orin (Godot) | 300 coins, 20 arrows | Tilda (Unreal), 500 coins, 0 arrows |
| Procedural | Freya (Unreal) | 300 coins, 20 arrows | Einar (Godot), 500 coins, 0 arrows |
| Procedural | Nola (Godot) | 300 coins, 20 arrows | Levin (Unreal), 500 coins, 0 arrows |

Read-only database checks after delivery, re-entry and final sign-out
agreed. Both original maces stayed equipped with 200 durability and
both coin stacks kept their identities. The non-buyer's items,
quantities, durability and locations stayed unchanged.

One earlier classic attempt stopped before purchase. The Unreal launch
command exited with status 143. There was no crash report or purchase
request. The cause is unknown. The repeat with fresh accounts completed
the whole route.

## Recheck the protocol

Run `bash tools/world_editor.sh test`. The gate journey in
`Voxilian.Runtime.Online.Gate` covers both modes, a landing snapshot
followed by movement, a movement-only return, movement still in flight,
release, late chunks and a traveler on a chunk seam. The
`Voxilian.Online.Terrain` test checks actual mesh and shadow replacement.

Run the separate [gateway tests](world-streaming.md) for admission,
backpressure, isolation and persistence. Their shorter route starts
right by the gate. In a local cross-check we also fed server frames from
that journey through the Unreal session after the account setup. Both
runs delivered 126 cell snapshots and 22 shop lists. All 504 classic
chunks matched the fixed layout byte for byte. The procedural run used
no terrain messages. On classic, 30 temporary chunks at the vault and
36 at the return were all retired. The server wrote each landing chunk
12 ticks after the transfer. No frame after entry lacked ground at the
owner's position.

For the same captures we also enumerated the received and preview
chunks under every entity after each visible frame. All 20,214
visibility decisions agreed with that enumeration, including 4,570
observations of figures within subscribed cells but still waiting for
classic terrain. A single figure can contribute many observations.
