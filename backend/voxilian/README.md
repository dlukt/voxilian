# Voxilian world server

Run these commands from `backend/voxilian/`. The server hosts one
authoritative world. Its WebSocket protocol and private diagnostics
share a listener. Keep that listener private.

## Local development

Docker with Compose can run the Go service, an isolated PostgreSQL 18
database and a development Keycloak realm together.

```sh
docker compose --profile dev up --build --wait --wait-timeout 240
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
docker compose --profile dev logs seed app
```

The migration and seed jobs should exit successfully. Expect 150 spell,
19 skill, 183 item, 87 mob and 97 listing records. The server verifies
the deployed content and migrations on every start. A live game process
holds database ownership until shutdown.

| Local endpoint | Purpose |
| --- | --- |
| `ws://127.0.0.1:8080/ws` | Binary game connection |
| `http://127.0.0.1:8080/healthz` | Process and simulation liveness |
| `http://127.0.0.1:8080/readyz` | World and database readiness |
| `http://127.0.0.1:8080/metrics` | Prometheus metrics |
| `http://127.0.0.1:8180/realms/voxilian` | Local issuer |

The game shares the Keycloak container's loopback interface. This
keeps the issuer identical inside the game and on the desktop.
Set `VOX_DEV_PORT` and `VOX_DEV_IDP_PORT` to different unused host ports
before startup to override 8080 and 8180. Reserve 8080 and 9000 inside
the shared namespace for the game and Keycloak management respectively.
PostgreSQL and the management interface have no host port.

The [realm import](deploy/keycloak/README.md) contains no accounts.
To administer the local realm, set `KC_BOOTSTRAP_ADMIN_USERNAME` and
`KC_BOOTSTRAP_ADMIN_PASSWORD` in your environment before first startup.
Supply a unique local password from a secret manager. Open the Keycloak
admin console at `http://127.0.0.1:8180/admin/` and create test users
in the voxilian realm. Assign `offline_access` for offline refresh.
Only the game API client role `vox-admin` authorizes game commands.
The development stack keeps item grants disabled. See the
[Keycloak container guide](https://www.keycloak.org/server/containers)
for bootstrap account handling.

Stop the game before updating code, schema or seed data.

```sh
docker compose --profile dev stop app
docker compose --profile dev logs --tail=10 app
docker compose --profile dev down
```

Look for `world stopped` and exit code 0. Keep named volumes to retain
the database and realm. Removing the volumes deletes local data.
The default profile retains the original database and migration workflow.
The earlier `tools` profile also selects the development stack.

## Run the binary directly

Use Go 1.27, a dedicated PostgreSQL 18 database and an existing issuer
or the [local realm](deploy/keycloak/README.md). Set `VOX_PG_DSN`
privately for this shell. Use a direct PostgreSQL connection or session
pooling. Allow one extra connection for world ownership.

```sh
go build -o voxilian .
export VOX_WS_BIND=127.0.0.1:8080
export VOX_OIDC_ISSUER=http://127.0.0.1:8180/realms/voxilian
export VOX_OIDC_JWKS_URL="$VOX_OIDC_ISSUER/protocol/openid-connect/certs"
./voxilian seed --check
./voxilian migrate up
./voxilian migrate status
./voxilian seed
./voxilian serve
```

Use Ctrl+C or SIGTERM to save and exit. SIGKILL bypasses the final
save. An incomplete startup or shutdown returns a nonzero status.
Check the database and logs before restarting. Avoid overlapping
processes during replacement.

The optional `--config PATH` file defaults to `config.yaml` in the
current directory. Environment variables take precedence. For a
different working directory, set `VOX_WORLD_CONSTANTS_PATH` and
`VOX_SEED_DATA_DIR` to the release's `world.toml` and `seed/` paths.
The default map is classic. A separate procedural world uses
`VOX_WORLD_MODE=procedural` and a decimal `VOX_WORLD_SEED`. Keep the
descriptor stable for a given database.

See [the service specification](../../docs/backend-spec.md) for wire
formats, persistence, settings and release gates.

## Verification

```sh
go build ./...
go vet ./...
gofmt -l .
go test -race -count=1 ./...
```

Integration tests create disposable PostgreSQL databases and Keycloak
realms with Docker. The compiled service tests use ephemeral loopback
ports. Never point a test at a live world.
