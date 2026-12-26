# Point-in-time recovery check

The launch gate in [§13.6](backend-spec.md#13-decisions-and-remaining-external-dependencies)
is open. The external service still needs a retention record and a
successful restore verified by its operator.

## Repeat the isolated drill

On a local Docker host, from `backend/voxilian`, run

```bash
VOXILIAN_PITR_DRILL=1 go test -v -race -count=1 -timeout=8m \
  ./internal/service -run '^TestPointInTimeRecoveryPG$'
```

The test creates a fresh PostgreSQL 18 primary with fsync and archiving
enabled. No existing database URL or archive path is accepted. It installs
the schema and content, then takes a physical [base backup](https://www.postgresql.org/docs/18/app-pgbasebackup.html)
before creating the player. A compiled game server processes a purchase,
movement and graceful shutdown. The test creates a named restore point,
restarts the game and commits a second purchase. It switches WAL and
waits for complete archived segments covering both purchases.

A second container mounts the backup volume read-only. It runs
[pg_verifybackup](https://www.postgresql.org/docs/18/app-pgverifybackup.html),
copies the base into a fresh data directory, and starts with
`recovery.signal` and the [named recovery target](https://www.postgresql.org/docs/18/runtime-config-wal.html#RUNTIME-CONFIG-WAL-RECOVERY-TARGET)
`after_first_purchase`. Startup must complete on a new timeline.

### Local results on 26 December 2026

| Observation | Revision | Coins | Arrows | Ledger rows |
| --- | ---: | ---: | ---: | ---: |
| Base backup | No character | — | — | 0 |
| Target | 2 | 300 | 20 | 2 |
| Source after the second purchase | 4 | 100 | 40 | 4 |
| Promoted copy before starting the game | 2 | 300 | 20 | 2 |
| Copy after buying another lot | Advanced | 100 | 40 | 4 |

Three consecutive race-enabled runs passed. Archive completion through
clone startup took 1.80–2.28 seconds on this small fixture. These timings
cannot predict recovery time for a live world.

The test compares complete rows for accounts, characters, spells, skills,
banks, items, locations, ledger and world ownership before opening the
copy for play. It checks every purchase against a distinct owned stack
and every debit against the owned currency. It logs in on the restored
server, checks the exact saved position and inventory, buys a second
lot and verifies the source stayed unchanged. Temporary clusters and
their backup volume are removed at the end of the run.

## External verification procedure

1. Have the service owner confirm the effective retention policy and
   the actual earliest and latest recoverable UTC times. Record the
   date, operator and a non-sensitive evidence reference. Check coverage
   for the intended recovery target, including uninterrupted WAL.
2. Select a UTC target before a known committed change. Establish a
   checkpoint that must be present and a later event that must be
   absent. Use the approved provider workflow or the
   [PostgreSQL recovery procedure](https://www.postgresql.org/docs/18/continuous-archiving.html).
   Restore to an isolated copy with separate storage, restricted access,
   no live traffic and no path to write into the source archive.
   Never overwrite the serving database.
3. Record the requested and actual recovery points, start and completion
   times and provider outcome. Check recovery has ended before testing
   writes. Verify the schema, release digest, seed manifest, permissions
   and both sides of the target boundary before applying changes.
   Stop on any mismatch. Preserve the evidence and the original source.
4. Reconcile character revisions, item identities, unique locations,
   bank balances and ledger transfers against the approved checkpoint.
   Exercise a separate test account only in the isolated copy. Verify a
   save, a reload and an audited transfer. Record divergence counts, the
   recovery duration and any gap between the requested and actual data.
5. Securely dispose of the isolated copy according to the provider's
   retention rules. Save the restricted report outside the checkout.
   Record only a sanitized reference, retention window, UTC dates,
   result and reconciliation totals here when they are available.
   Do not include endpoints, credentials, personal data or raw backups.

Any production cutover requires a separate operator decision, a drained
old world and protection against two writable worlds. This drill never
requests a cutover.
