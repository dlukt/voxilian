# Live movement in Unreal

[Sign in on Linux](unreal-online.md) with a disposable character. Press
**F3** in the market. The first pair of numbers shows predicted X and Z
in metres. The second shows the last position received from Go. A lead
while moving is normal. After the server confirms a stop the pairs should
match. **Tab** opens the menu and requests a stop.

![Fenn turns in place to face the fletcher](media/online/motion.webp)

## Rehearse a walk

Use the classic development world and a new character at the origin.
These are observations from separate Linux UE 5.9 runs on loopback.
A player can pass through a temporary figure. The arcade posts block movement.

| Check | How to repeat it | Observed |
| --- | --- | --- |
| First step | Face north and tap **W**. | The client crossed Z = 0 without a second login. Seven new cells delivered 28 chunks. |
| Blocked run | From the origin step left into −1 < X < 0. Hold **Shift + W** against the post. | The server stopped at Z = −4.900 m in the recorded run. Both positions agreed. The F3 display read **Blocked**. |
| Turn | Back away and turn right with the mouse or arrow keys. | At X = −1.400, Z = −2.108 the server accepted yaw 1011 of 4096 at speed zero. Neither coordinate changed. |
| Loss | Interrupt the disposable game connection against the post, release the keys and sign in again. | The world cleared. The new session opened at the saved (−0.350, −4.900) with a fresh input counter and no movement. |
| Focus | Switch windows during a walk. Return and resume while holding a movement key. | Go received zero directions. A fresh press was required to move again. |
| Delay | Add 120 ms each way to the test socket. Hold a run, make four turns, open the menu and switch windows. | One run sent 52 movement packets with a minimum interval of 100 ms. It received 68 owner updates, ended at (5.286, 3.099) on both sides and recorded zero corrections. |

In the original check a second character held **Shift + A** to run west.
The last mainland position in the test was X = −84.350 m. Go moved the
owner to X = −224.000 m. That 139.650 m jump counted as **one portal**
and **zero corrections**. The next update at X = −224.700 m counted as
**one correction** because the local landing terrain had not arrived
yet. After release both positions settled at X = −225.050 m. This checks
the movement counters before the landing preview was added. The
[two-way streaming test](unreal-west-gate.md) covers both world modes
with delayed delivery and explains the **Chunks** and **preview** counts.

## What to inspect

- Each 20 Hz prediction step uses the same [v1 movement and collision
  rules](north-gate.md#movement-checks) as the offline walk. The field of view
  follows the mouse immediately. During a turn the server holds the last
  sampled heading between packets. A frame stall can catch up at most
  five steps and send at most one new sample.
- A 102 carries an input counter, held directions, run flag and yaw.
  The header carries a separate message sequence and the estimated
  server tick. The minimum interval is 100 ms. A pending stop can
  retry once per second until the server confirms rest.
- An owner 205 carries the last processed input. Compare against that
  step in up to four seconds of history. Identical held controls can span
  several packets. Use elapsed server ticks to locate the matching
  prediction during that run, even if a packet arrived early or late.
  Keep each original sequence for replay. A new direction, turn or
  change of pace ends the run. Above 0.5 m, restore the server position
  and replay only newer inputs. If history has expired, take the confirmed position.
  A settling adjustment of 0.5 m or less does not increment **Corrections**.
- A v1 move has no portal flag. Count a transfer only if the previous
  server position and the landing are each within three metres of the
  corresponding entry volume and destination. This allows for skipped
  samples. Never interpolate across the map. A landing snapshot (203)
  resets the camera position immediately. It has no input sequence,
  so keep the input history until the next owner 205. Replay only
  inputs newer than its acknowledgement from the new ground. The
  transfer counts once, including when a 205 arrives on its own.
- A closed connection clears the visible and predicted worlds. A silent
  connection also has a WebSocket ping every 15 seconds with a 10-second
  reply limit. Signing in again requires a fresh Hello and a full
  baseline through 219.

Run `bash tools/world_editor.sh test` for the encoding, prediction, cell
crossing, camera clearance and connection tests. To inspect a live
Development session, run the following from the package directory.

```sh
./Online.sh -stdout '-LogCmds=LogOnlineMovement Verbose'
```

Filter for
`LogOnlineMovement:`. Input lines report direction bits, yaw, run and
sequence. In an acknowledgement, `server` is in millimetres and `local`
is in metres at receipt, including any later prediction. Use the counters to identify historical corrections.
Subtracting these two numbers also includes movement since the input. Keep full client logs private.
