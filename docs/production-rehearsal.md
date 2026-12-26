# Production profile rehearsal

On 26 December 2026 the following build passed a local release drill.
The database and identity service were disposable and separate from the
application project. No production service or user data was involved.

| Field | Verified value |
| --- | --- |
| [GitHub Actions](https://github.com/dlukt/voxilian/actions/runs/52007013086) | [3c074177baf42b148c891a39eceb92d2ca0c73c2](https://github.com/dlukt/voxilian/commit/3c074177baf42b148c891a39eceb92d2ca0c73c2) |
| Linux/amd64 image | `ghcr.io/dlukt/voxilian@sha256:d3b454ffb61aaf6b5ab4d54d5bd9d9c6f8736c32ae14f776dfd1a4f4607c7ba1` |
| Identity | OCI revision label, binary and running build metric matched the commit. User `65532:65532`. |
| Database | PostgreSQL 18, all 11 migrations through `0011_catalog_locks.sql` |
| SQL manifest SHA-256 | `76bdc2d82a4884d53abe8a538036ec0f96cdabc899681f8bf156036e4647224c` |
| Seed manifest SHA-256 | `caeea935e14b880b8dcf528b950c67e1f3c4628feb510d23a4ba34b1e3719ea3` (30 files) |
| `world.toml` SHA-256 | `b0c1df3c4f6fe65c25e86673eb3d8bfe61375ed03416670f1002403128becda7` |
| Realm export SHA-256 | `c02a59acd5d5c69ca52992f801458ed5cd099c913b86e6005aeb6024b9505e22` |
| Catalog validation | 150 spells, 19 skills, 183 items, 87 mobs and 97 listings |
| Environment | Linux, Docker Engine 29.10.2, Compose 5.8.1, Go 1.27.5, Keycloak 26.8.3 |

## What passed

1. A missing runtime login blocked grants. The database had no seeded
   products. Only the proxy remained running.
2. With the restricted login present, the same image migrated, granted
   permissions, seeded and served. The game used TLS on its PostgreSQL
   sessions. The proxy rejected query strings, encoded variants and
   diagnostics. It replaced duplicate client address headers.
3. Two users logged in through the isolated HTTPS realm. A player
   entered the classic world over WSS, bought 20 arrows for 200 of 500
   coins and moved after an operator requested a save.
4. Compose stopped the game with exit status zero. Recreating the
   project against the same database restored the exact final position,
   the mace, 300 coins and 20 arrows. The ledger had one purchase and
   one matching debit. Both shutdowns reported a clean stop.
5. The driver checked command and service output for passwords, tokens
   and a query canary. Cleanup removed the test project and fixtures.

## Repeat the check

Use a local Docker host with Compose and a checkout containing
`TestProductionComposePG`. Run from `backend/voxilian`. Use the release
revision for the manifests. For this record the driver was added after
the tested build in [aa0734f](https://github.com/dlukt/voxilian/commit/aa0734f) and the deployment
inputs were unchanged. The opt-in
test accepts only a digest in the fixed Voxilian repository. It creates
its own trust root, private network, logins and loopback listeners.

```bash
set -euo pipefail
export LC_ALL=C
export VOXILIAN_RELEASE_DIGEST=sha256:d3b454ffb61aaf6b5ab4d54d5bd9d9c6f8736c32ae14f776dfd1a4f4607c7ba1
image="ghcr.io/dlukt/voxilian@$VOXILIAN_RELEASE_DIGEST"
docker pull "$image"
docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}} {{.Config.User}}' "$image"
sha256sum migrations/*.sql | sha256sum
find seed -type f | sort | xargs sha256sum | sha256sum
sha256sum world.toml deploy/keycloak/voxilian-realm.json
docker run --rm --network none --read-only --cap-drop ALL --entrypoint sh "$image" \
  -ec 'find seed -type f | LC_ALL=C sort | xargs sha256sum | sha256sum && sha256sum world.toml'
docker run --rm --network none --read-only --cap-drop ALL "$image" seed --check
go test -race -v -count=1 -timeout=14m ./internal/service -run '^TestProductionComposePG$'
```

Record a new digest, commit, configuration and observed results before
deploying any other build. External backup retention and recovery,
hardware capacity and the 24-hour soak still need independent evidence.
