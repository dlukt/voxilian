# Saltwind offline replay

Open [project.godot](../../project.godot) in Godot 4.8, press **F5**, then
**2**. The client reads [saltwind.hex](saltwind.hex) from disk. Press **X**
during loading to simulate a disconnect. **R** starts a fresh session.

## Play in Unreal

From the repository root, run `bash tools/world_editor.sh replay` with
[the Linux toolchain](../../docs/world-editor.md#start-on-linux).
Add `--paused` to inspect the first tick. After
`bash tools/world_editor.sh package`, run **Saltwind.sh** beside
**Voxilian.sh**. The first launcher opens the bundled recording, the
second still starts the North Gate walk. No account or network is needed.

| Action | Key | Controller binding |
|---|---|---|
| Pause or resume | **Space** | Bottom face button |
| Step 50 ms while paused | **.** | Right shoulder |
| Interrupt the replay | **X** | Right face button |
| Restart from tick 4200 | **R** | Left face button |

Restart keeps your pause setting. For a paused start and larger labels
in the packaged game, run `./Saltwind.sh -ArrivalPaused -ArrivalUIScale=2`.

The loading screen counts chunks. At tick 4249 the market, Mira and the
fletcher appear together. Watch for the visitor in red, Mira's mace
and 500 coins, then the mana change from 18 to 19. At tick 4344 the
visitor leaves and the last view stays on screen. The camera is fixed.
The figures are temporary and the blocks come directly from the trace.
The local North Gate draft never supplies terrain for this view.

![Mira, the visiting player and the fletcher in the Linux replay](../../docs/media/saltwind-arrival.webp)

## Compare the two clients

Disconnect from the network and start the recording in each client.
During loading, press **X**. Wait past the usual arrival time and check
that the market stays hidden. Press **R** and let the recording finish.
Use **Tab** to open the pack in Godot. Unreal keeps the inventory visible.

| Server tick | What to look for |
|---|---|
| 4200–4248 | Loading starts at zero. No figures or inventory appear. |
| 4249 | All 196 chunks are staged by packet 251. Packet 252 reveals Mira and the fletcher. |
| 4269 | A visitor enters. The next packet fills the hand and pack. |
| 4279–4323 | The visitor crosses the square from X = −3.85 m to +3.85 m and stops. |
| 4344 | Only Mira and the fletcher remain. Mira has one mace, 500 coins and 19/20 mana. |

Godot looks through Mira's eyes and calls the visitor “Blue traveler”.
Unreal shows Mira from behind and gives the visitor a red coat. Both
use handle 3 for the visitor. The colours and names are local choices.

![Godot after the visitor leaves, with the pack open](../../docs/media/saltwind-godot-pack.webp)
![Unreal after the same removal, with Mira's private inventory](../../docs/media/saltwind-unreal-pack.webp)

Run `bash tools/world_editor.sh test` to repeat the comparison on Linux.
Both clients interrupt at each of the 49 loading ticks in their test
suites. The [Godot recorder](../../tools/check_arrival.gd) and
[Unreal scene test](../../unreal/Source/Voxilian/Private/Saltwind/SaltwindTests.cpp)
also stop after 80 chunks, restart while the visitor is present, play
to the end and leave. The [comparison](../../unreal/Tools/compare_arrival.py)
checks 303 packet boundaries, 145 displayed ticks and four recovery
observations in order. Each visible state includes the actors, offers,
stats, abilities, inventory and a checksum of the sorted cell addresses,
chunk addresses and all 802,816 material bytes. The two logs cover only
the public recording. GitHub CI checks Godot against the recording's
schedule. The comparison with Unreal runs locally.

## What is in the trace

Each of the 303 lines is one complete binary frame in hex. The opcode
identifies the direction. Each direction has its own sequence counter.
[Replay](../../net/replay.gd) follows the 20 Hz header ticks. Wall time in
the welcome message is a fixed example. No tokens or saved players are used.

1. Begin after hello with welcome (200), request and receive Mira's slot
   (121, 216), then enter slot zero (124, 217).
2. Stage 49 ordered cell snapshots (203), the fletcher's example offer
   (220) and 196 complete classic chunks (218). The generator uses the
   Go world loader and the checked-in Saltwind atlas. Each simulated
   tick carries four chunks from one cell.
3. Commit on world ready (219). At this point the client can move locally.
   The owner has handle 1. The fletcher has handle 2 and prototype 2022.
4. A visitor with handle 3 appears (204), walks east (205), stops and
   disappears (206). The player's status, pack and learned abilities
   arrive independently (207, 208, 211). The encounter and private data
   are scripted. The replay has no live account, travel or transactions.

For the individual codec vectors see [the protocol fixtures](../protocol/README.md).
Those use fixture version zero. This trace uses runtime version one.

## Verify the trace

From the repository root, with the backend's Go toolchain available, run

```sh
go -C backend/voxilian run -overlay ../../testdata/replay/overlay.json offline_arrival.go | cmp - testdata/replay/saltwind.hex
```

A match produces no output. The [overlay](overlay.json) makes
[generate.go](generate.go) a temporary Go package inside the backend
module so it can import the internal encoders. It writes no files there.
To propose an intentional change, redirect the generator output to a
separate file and inspect the differences before replacing the replay.
Never regenerate the shared protocol vectors from this trace.
