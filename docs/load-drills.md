# Load and session drills

Run commands from `backend/voxilian/` with Docker available. The driver
creates synthetic returning characters, a signing key and a private
key endpoint. It launches a compiled game on a new loopback socket
and starts its own PostgreSQL 18 database. Credentials are local to
the test. The race detector instruments the driver and fixtures. The
child game is an ordinary build.

## Authorization lifetime

```sh
VOXILIAN_LONG_RENEWAL=1 go test -race -v -count=1 -timeout=10m \
  ./internal/service -run '^TestLoadBeyondExpiryPG$'
```

On 26 December 2026 the driver committed in `1345517` exercised 16
players continuously in the procedural world, seed 257. Each login
used a five-minute signed token. The driver sent opcode 101 about
90 seconds before expiry. All 16 clients observed opcode 201 on the
existing session. The last original authorization deadline includes
the 90-second server grace period. The test checks that deadline
against the clock and rejects a closed socket or expired renewal.
No reconnect is performed.

| Measured interval | Result |
|---|---:|
| Play including final feedback | 402.055 s |
| Tick throughput | 20.00 Hz |
| Distinct movement input acknowledgements | 17,688 |
| Confirmed swings, including misses | 134 |
| Confirmed mace handoffs | 201 |
| Deposits / withdrawals | 51 / 50 |
| Ledger rows replayed after SIGTERM | 353 |
| Live / retired item identities | 31 / 51 |
| Initial coins | 8,120 |
| Carried / banked coins after shutdown | 7,616 / 504 |

The audit verified each character, item condition, owner, quantity,
location, bank revision and every transfer and service row. It found
no missing or duplicate items or unaccounted coins. The deployment
target, player target, external backup records and 24-hour soak stay
open. This authentication check used the standard disposable test
cluster with `fsync=off` and no application CPU quota. Its timings
are excluded from the capacity comparison.

## Short diagnostic runs

```sh
VOXILIAN_LOAD_DRILL=1 go test -race -v -count=1 -timeout=4m \
  ./internal/service -run '^TestLoad(Actions|Phases|Reconcile|Renewal)PG$'
```

These checks exercise both world modes, compare server and client
operation counts, reject an interrupted run and force an early renewal
across a 32-player group. The discrepancy checks change one fact at a
time in a private transaction and roll it back. The original totals
must still match after all 15 negative cases. A transfer requires
a new recipient handle and retirement of the old one. A bank reply
requires a matching private balance and the complete resulting pack.

## Isolated capacity runner

Use a clean Linux checkout with local Docker, a systemd user manager with
delegated cgroup v2 controllers, `taskset`, two logical CPUs on distinct
physical cores, and Python 3.11 or later. Pick two available CPU IDs in
ascending order. Run one trial at a time. This example uses CPUs 2
and 4 for the game. On this 32-thread host their siblings are 3 and
5. The driver uses CPUs 0–1 and 6–31. Adjust both lists to the test
machine. The game has its own affinity even when started by a pinned
driver. Do not run these measurements with the race detector.

```sh
trial=$(mktemp -d)
revision=$(git rev-parse HEAD)
trial_status=0
VOXILIAN_CAPACITY=1 VOXILIAN_LOAD_CPUS=2,4 \
  VOXILIAN_LOAD_MODE=classic VOXILIAN_LOAD_PLAYERS=16 \
  VOXILIAN_LOAD_WARMUP=10 VOXILIAN_LOAD_SECONDS=120 \
  VOXILIAN_LOAD_SNAPSHOT_SECONDS=60 \
  taskset --cpu-list 0-1,6-31 go test -v -count=1 -timeout=10m \
    ./internal/service -run '^TestCapacityPG$' \
  >"$trial/game.log" 2>&1 || trial_status=$?
printf 'Trial status %s, evidence in %s\n' "$trial_status" "$trial"
python3 -B deploy/capacity.py --revision "$revision" --check-inputs \
  --save "$trial/result.jsonl" "$trial/game.log"
python3 -B deploy/capacity.py "$trial/result.jsonl"
```

Keep the original Go exit status and run the checker even if the trial
fails. It reads a single verbose test log or multiple archived JSON
Lines records. Only the checksummed measurement is exported. The
checker refuses to overwrite an existing output file. The checker returns 0 for
healthy trials, 1 for reported failures including interrupted play,
and 2 for incomplete logs, damaged evidence, a modified build or
inconsistent results. Only a completed trial can pass. The checksum
detects accidental changes. The observer remains responsible for the
provenance of the experiment.

Set the mode to `procedural` for seed 257. The runner accepts 8–512
players, 6–300 seconds of warm-up, 10–86,400 seconds of measured play,
and a save interval of 1–3,600 seconds up to the play duration.
Increase the Go timeout to allow both intervals plus five minutes
for setup, admission and shutdown. Test discovery skips the drill
unless explicitly enabled. No credentials or endpoint flags are used.

Only the compiled game is constrained. Its scope has 200% CPU quota,
1 GiB memory, no swap, two CPUs, GOMAXPROCS 2 and GOGC 100. PostgreSQL,
the test clients, signing service and Docker share the host outside
that scope. The driver verifies all three durable write settings at
setup. The client driver checks fresh introductions, item handles and
private balances before comparing play and ledger counts.

Version 2 records CPU usage and peak memory in bytes separately.
`Usage` measures the game cgroup. `Driver` uses user and system
CPU time and peak resident memory of the test process including its
clients and signing fixture. `Postgres` measures the database
container by its init PID and full Docker ID. Both cgroup memory
peaks include page cache. Peak values may occur at different times.
Each driver's sample encloses the game sample and the PostgreSQL
sample encloses both. The machine record shows all online CPU IDs,
the driver's allowed CPU list and its size (`LogicalCPUs`). The
checker still accepts version 1 for historical replay.

The archive uses nanoseconds for Go durations, seconds for fields
ending in `Seconds`, and the units in the metric names. Admission
elapsed time includes the login limiter. Each latency starts after
credential acquisition. The play interval includes settling the final
receipts. Each server window runs between scrape midpoints. The CPU
sample encloses both scrapes. Memory peak is cumulative over the life
of the process. Queue gauges record just the two boundaries. Histogram
frequencies are cumulative through each inclusive upper bound.
`Count` includes the overflow bucket. The strict 50 ms tick test uses
the separate overrun counter. See [the full criteria](backend-spec.md#121-load-and-capacity-evidence).

```sh
python3 -B deploy/test_capacity.py
python3 -B deploy/capacity.py deploy/testdata/mixed.jsonl
```

The small committed fixture came from a 12-second classic run with
16 players at `11575e6`. Use it for checker regression tests only.

## Isolated slow clients

```sh
VOXILIAN_FAULT_DRILL=1 VOXILIAN_LOAD_CPUS=2,4 \
  go test -race -v -count=1 -timeout=4m ./internal/service -run '^TestLoadSlowPeerPG$'
```

At revision `328300c` on 26 December 2026 each run used 24 active players plus one
deliberately faulty viewer, the game limits above, three-second
checkpoints and a dedicated durable PostgreSQL 18 database. One
viewer decoded every live message but sent no ACK after the private
baseline. In the separate stall test the viewer stopped reading at
the same boundary. Its Linux socket requested a 1 KiB receive
buffer and 256-byte TCP segments before connect to force the writer
to block. Both used the default 1,024-message ACK and queue limits,
256 KiB queue and five-second server write deadline.

| Mode | Only session drop | Detected ms | Live frames read | Queued states cleared | Rejoin ms | Tick Hz |
|---|---|---:|---:|---:|---:|---:|
| Classic | `ack_lag` | 2932 | 1024 | 6 | 1205 | 20.002 |
| Classic | `write_timeout` | 5917 | 0 | 47 | 1170 | 20.007 |
| Procedural | `ack_lag` | 3043 | 1024 | 1 | 13 | 20.017 |
| Procedural | `write_timeout` | 5973 | 0 | 47 | 13 | 20.017 |

Detection runs from the initial viewer checks through observation
of the drop counter, including workload start and 40 ms polling.
Rejoin runs from the fresh connection attempt through full baseline,
private inventory and handle checks on every client. The
`closed` counter counts queued state discarded at retirement. Only
the faulty session closed, the total fit one queue and the count
was unchanged between retirement and the end of play. Any
additional session loss, eviction, saturation or fanout drop
fails this drill. Continuous healthy runs still require zero
`closed` discards.

Every 15-second run sent 1,080 movement inputs. All 24 healthy
clients saw movement across the fault and the replacement saw
more than 1,024 live frames. Each run confirmed five swings,
seven handoffs and eight bank operations. Each database reconciled
25 characters, 19 ledger rows and 12,800 coins after shutdown.

## Concurrent reconnects

```sh
VOXILIAN_RECONNECT_DRILL=1 VOXILIAN_LOAD_CPUS=2,4 \
  go test -v -race -count=2 -timeout=5m ./internal/service -run '^TestReconnectCohortPG$'
```

At revision `328300c` on 26 December 2026 each run started 32 active
players and 32 returning viewers in the same Saltwind area. During
24 seconds of mixed play, three waves each disconnected all viewers
together, waited for retirement, then logged them in again under the
shared 16-per-second test budget. Checkpoints ran every four seconds.
The game used the same two CPUs, 1 GiB and dedicated durable PG18
setup as the slow-client check.

Every active client had to lose the old handles and acquire 32 new
ones. Each returning viewer had a unique position and coin quantity.
Every replacement progressed beyond the previous ACK window before
the next disconnect. At the end each turned to a different bearing.
All 32 ongoing connections had to see the correct character turn.
After shutdown the audit checked individual item identities,
condition, location, quantity and ownership against the original
roots and committed ledger.

Each row covers one wave of 32 clients. Retirement includes socket
closure, database retirement and removal on all surviving clients.
Join time includes admission pacing. The slowest single login starts
after token issuance. Traffic counts include the binary header and
all messages read through each client's last private entry frame.
They exclude subsequent play and network overhead. Every wave
received 1,568 cell snapshots and either 6,272 terrain fragments
(classic) or none (procedural). The last column counts queued states discarded
when a socket closed. No further discards were allowed.

| Mode | Run.wave | Retire ms | Join ms | Slowest login ms | Frames | Bytes | Cleared states |
|---|---:|---:|---:|---:|---:|---:|---:|
| classic | 1.1 | 31 | 2411 | 1217 | 8975 | 1178793 | 0 |
| classic | 1.2 | 25 | 2446 | 1246 | 9546 | 1198766 | 0 |
| classic | 1.3 | 43 | 2423 | 1223 | 9458 | 1195776 | 0 |
| procedural | 1.1 | 43 | 1665 | 28 | 2158 | 202692 | 0 |
| procedural | 1.2 | 42 | 1029 | 26 | 2161 | 202746 | 0 |
| procedural | 1.3 | 35 | 1034 | 30 | 2172 | 203216 | 0 |
| classic | 2.1 | 34 | 2422 | 1229 | 9561 | 1199242 | 0 |
| classic | 2.2 | 27 | 2434 | 1238 | 9119 | 1184071 | 0 |
| classic | 2.3 | 35 | 2424 | 1220 | 8869 | 1175089 | 0 |
| procedural | 2.1 | 54 | 1614 | 29 | 2163 | 202790 | 0 |
| procedural | 2.2 | 47 | 1027 | 23 | 2161 | 202746 | 0 |
| procedural | 2.3 | 31 | 1029 | 25 | 2160 | 202832 | 0 |

The four runs covered 384 returning sessions. Each delivered 2,496
movement inputs, 42 chat messages, eight attacks, 12 transfers and
12 banking operations. The two classic trials measured 20.018 and 20.023 Hz.
The two procedural trials measured 20.028 and 19.998 Hz. All four passed
the strict tick p99 check. Each reconciled 64 characters, 30 ledger
rows and 34,016 coins. No healthy client disconnected.
