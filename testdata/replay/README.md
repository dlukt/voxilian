# Saltwind offline replay

Open [project.godot](../../project.godot) in Godot 4.8, press **F5**, then
**2**. The client reads [saltwind.hex](saltwind.hex) from disk. Press **X**
during loading to simulate a disconnect. **R** starts a fresh session.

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
