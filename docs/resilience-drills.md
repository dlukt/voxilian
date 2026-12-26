# Outage, shutdown and process loss

Run these checks on a disposable Docker host from `backend/voxilian`.
The driver builds a local binary, verifies signed test tokens against
an isolated key service, connects real WebSocket clients on loopback
and allocates a fresh PostgreSQL 18 database per test. It controls
only its own database sessions and child processes. Each drill needs
an explicit environment switch. No live DSN or production flag is used.

```bash
VOXILIAN_OUTAGE_DRILL=1 VOXILIAN_DRAIN_DRILL=1 VOXILIAN_CRASH_DRILL=1 \
  go test -v -race -count=1 -timeout=12m ./internal/service \
  -run '^Test(CompiledOutage|CompiledDrain|CrashSnapshot|CrashTrade|CrashDeath)PG$'
```

The race detector instruments the Go test harness. The real server
runs as a normal build of the checked-out revision. The standard
suite also covers the in-process server with controllable clocks,
including authorization, rollback, timer suspension and re-entry.

## Results on 26 December 2026

All five drills passed in one run. Times below are local observations
on a small fixture. They do not predict production recovery time.

| Test | Failure injected | Observed outcome |
| --- | --- | --- |
| `TestCompiledOutagePG` | Denied new database connections and terminated every game connection | Readiness fell in 981 ms. Liveness stayed up. Walking ended after 60.042 s. Readiness returned in 717 ms. |
| `TestCompiledDrainPG/commit` | Sent SIGTERM and released the blocked final update | Exit 0 after 8.3 ms. Revision 1 restored the final 175 mm position. |
| `TestCompiledDrainPG/deadline` | Held the same lock past the three-second budget | Exit 1 after 3.014 s. Revision 0 restored the original position. |
| `TestCrashSnapshotPG` | Killed the server after the snapshot update and before commit, then again after a confirmed purchase | Revision 0 survived the interrupted save. The purchase advanced to 1. A stale write was rejected. |
| `TestCrashTradePG` | Killed the server after the first ledger insert during settlement, then after a committed exchange | Four original item IDs, two maces and 1,000 coins survived. Exactly two trade records matched the final owners. |
| `TestCrashDeathPG` | Killed the server during the kill insert, then after receiving respawn and before acknowledging it | Rollback left both items with the victim. Commit created one corpse, one pending death, one kill and two protected drops. No ledger entries. |

## How to interpret a failure

- The outage clock starts with the first failed probe. The client
  keeps its connection and can walk, including when it requests a run.
  A valid new login, repeated purchases and an operator save must be
  refused without changes. During the hold the owner must still report
  pulses without advancing gameplay. The first accepted input after
  reconnect must not replay old movement. A fresh login must succeed
  and exactly one intentional purchase must persist.
- During SIGTERM an existing transport answers a ping while a database
  lock blocks retirement. A new upgrade must fail and a late purchase
  on the existing connection must leave no debit. Keep the failed
  process's logs if the deadline expires. Start the replacement only
  after the original world has released its database locks.
- The crash tests use fixture-only PostgreSQL triggers as barriers
  inside transactions and send SIGKILL to a child process. They bypass
  all graceful cleanup. Each restart reloads materialized rows. A
  conflicting old revision, duplicate transaction, wrong owner, missing
  drop or repeated death notification fails the drill. Do not retry
  an ambiguous player action before reconciling its durable result.

The [separate restore drill](recovery-drill.md) covers archived WAL.
These process tests cannot establish the external backup window or
hardware capacity.
