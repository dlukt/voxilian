# Population smoke test

Run this from `backend/voxilian/` on a host with Docker. The test
provisions and discards its own PostgreSQL 18 database.

```sh
VOXILIAN_POPULATION_SOAK=5m go test -count=1 -timeout 20m -v ./internal/persist -run '^TestPopulationSoakPG$'
```

The test accepts 5m through 15m. The manual CI workflow runs 5m.
Use `-count=1` to prevent reuse of a cached result.

A real 20 Hz owner simulates 2,048 roaming creatures in 32 discs
with narrow obstacles, an immobile caster and a respawning target.
One in-process player repeatedly attacks the target and picks up
each stack. The engine, death worker, item transfer service, Saver,
migrations and PG writes all run in this test. The PCG seed is fixed,
but tick scheduling and kill counts can vary.

The check requires at least 98% of scheduled ticks, live AI, spells,
navigation and respawns, no roamer idle for more than 15 seconds,
no repeated entity identity, no outstanding kill at shutdown and
no leaked registrations. Each committed kill must have exactly one
loot grant and one matching pickup of the same item and quantity.
The final owned total must equal the initial 500 plus all grants.
A blocked movement attempt is a navigation input. The longest
observed interval without progress measures stalls separately.

## Local result on 2026-12-26

Linux amd64, Intel Core i9-14900K, 32 logical processors, Go 1.27.5,
PostgreSQL 18 Alpine. This measures the population and persistence
paths in process. WebSocket load, production terrain, restore testing
and the 24-hour launch soak have separate gates.

| Measurement | Observed |
|---|---:|
| Workload duration | 300.001 s |
| Ticks | 5,999 |
| Roaming movements | 3,898,893 |
| Longest idle interval | 114 ticks (5.7 s) |
| Blocked attempts | 85,350 |
| Navigation expansions | 8,581,223 |
| Resolved caster hits | 28 |
| Active / waiting / pending at drain | 2,049 / 1 / 0 |
| Kills / grants / pickups / distinct matching items | 278 / 278 / 278 / 278 |
| Units granted | 1,478 |
| Final owned units | 1,978 |
| Unaccounted units | 0 |
