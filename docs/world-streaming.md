# World streaming transport check

From `backend/voxilian/` with Docker available, run

```sh
go test -race -count=8 -v ./internal/gateway -run '^Test(StreamedPortalPG|TerrainDelayedAdmission|TerrainDelayedByteWindow|TerrainSessionIsolation|LiveTerrainProgress)$'
```

The test migrates a disposable PostgreSQL 18 database, seeds the
release catalog, installs the landmarks and fills all 148 population
slots. A test account starts 20 cm east of the Saltwind vault gate.
The test supplies authentication at the registry boundary, places the
character through the regular creation service with a test spawn, and
uses a recording downstream exit hook. The database supplies actual
recovery data, item revisions, gear and abilities. Periodic saves and
the external login path have their own integration gates.

## WebSocket journey

1. Cut the first connection after one classic 218 or one procedural
   203. Verify retirement of the reserved character and revisions.
2. Enter again. Wait for all 203, 220 and applicable 218 frames,
   followed by the physical 219 and private state.
3. Send held movement over the socket. Walk west for two ticks,
   land at x = −224 and stop. Check that the entire visible region
   belongs to the vault. Walk east for 46 ticks and stop on the
   return landing at x = −80. Acknowledge the received sequence
   after entry and both crossings.
4. Replay the received frames, including handle introductions,
   retirements, listings and motion. Compare every decoded chunk
   to the world source. Verify one ready message, one continuing
   session, own handle 1 throughout, then disconnect and verify
   cleanup.

## Measurements on 2026-12-26

| Mode | Cell snapshots | Shop lists | Terrain frames | Terrain bytes | Active windows | Peak frames | Peak bytes |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Classic v1 | 126 | 22 | 504 | 112,944 | 64 | 8 | 5,075 |
| Procedural v1, seed 125 | 126 | 22 | 0 | 0 | 0 | 0 | 0 |

Counts cover the uninterrupted second connection from entry through
the return landing. The two districts have disjoint subscriptions.
Every covered classic cell contributes four complete fragments per
visit. The peer measures the entire Voxilian frame, including the
header. Terrain totals exclude other opcodes and WebSocket, TLS,
TCP and IP overhead. Movement can coalesce between reads.

The test drives the real simulation owner with a deterministic 20 Hz
clock. Each tick represents a 50 ms window. Each received frame's
header carries its physical writer tick. Limits are eight fragments
per tick and 6,144 bytes per window on this route. A separate delayed
writer test crosses a window while the first write is pending and
checks the next burst. The single larger-fragment exception in §4.6
is covered by `TestTerrainBudget`.

These measurements verify server pacing on loopback. Before release,
measure throughput and latency on representative networks, client
decoding and rendering on target hardware, and behavior under the
planned concurrent load and sustained soak.
