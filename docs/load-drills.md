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
