"""Check resolved Docker Compose settings without starting or contacting services."""

import json
import os
import subprocess
from pathlib import Path

BACKEND = Path(__file__).resolve().parents[1]
PROD = "compose.prod.yaml"
SAMPLE = {
    "VOX_IMAGE_DIGEST": "sha256:" + "a" * 64,
    "VOX_PG_MIGRATE_DSN": "postgres://owner@db/world?sslmode=verify-full",
    "VOX_PG_DSN": "postgres://game@db/world?sslmode=verify-full",
    "VOX_PG_RUNTIME_ROLE": "game",
    "VOX_OIDC_ISSUER": "https://id.example/realm",
    "VOX_OIDC_JWKS_URL": "https://id.example/keys",
    "VOX_TLS_DIR": "/run/voxilian/tls",
}


def model(file, profile=None, settings=None, missing=None):
    env = {
        k: v
        for k, v in os.environ.items()
        if not k.startswith(("VOX_", "COMPOSE_", "KC_"))
    }
    env.update(settings or {})
    cmd = ["docker", "compose", "--env-file", os.devnull, "-f", file]
    if profile:
        cmd.extend(["--profile", profile])
    result = subprocess.run(
        [*cmd, "config", "--format", "json"],
        cwd=BACKEND,
        env=env,
        text=True,
        capture_output=True,
        check=False,
    )
    if missing:
        assert result.returncode and missing in result.stderr, (
            f"missing {missing} accepted"
        )
        return
    assert result.returncode == 0, result.stderr
    return json.loads(result.stdout)


def check():
    local = model("compose.yaml")
    assert set(local["services"]) == {"postgres", "migrate"}
    dev = model("compose.yaml", "dev")
    assert set(dev["services"]) == {"postgres", "migrate", "seed", "app", "keycloak"}
    assert dev["services"]["app"]["environment"]["VOX_DEVELOPMENT"] == "true"

    # Ambient dev options cannot turn on debug access in this profile.
    prod = model(
        PROD,
        "prod",
        {
            **SAMPLE,
            "VOX_DEVELOPMENT": "true",
            "VOX_ALLOW_GIVE": "true",
            "VOX_WS_BIND": ":7000",
            "VOX_TRUSTED_PROXIES": "10.0.0.0/8",
        },
    )
    for name in SAMPLE:
        model(PROD, "prod", {**SAMPLE, name: ""}, missing=name)
    assert prod["name"] != local["name"]
    services = prod["services"]
    assert set(services) == {"proxy", "migrate", "grant", "seed", "app"}
    for name, service in services.items():
        assert "build" not in service and service["profiles"] == ["prod"]
        assert service["read_only"] and service["cap_drop"] == ["ALL"]
        if name == "proxy":
            assert "@sha256:" in service["image"] and not service.get("environment")
            assert len(service["ports"]) == 1 and service["ports"][0]["target"] == 8443
            assert {v["target"] for v in service["volumes"]} == {
                "/etc/nginx/nginx.conf",
                "/run/tls",
            }
            assert all(
                v["read_only"] and not v["bind"]["create_host_path"]
                for v in service["volumes"]
            )
            continue
        assert (
            service["image"] == "ghcr.io/dlukt/voxilian@" + SAMPLE["VOX_IMAGE_DIGEST"]
        )
        assert service["platform"] == "linux/amd64"
        assert not service.get("ports") and not service.get("volumes")
        env = service["environment"]
        assert env["VOX_PRODUCTION"] == "true"
        assert service["restart"] == "no"
        if name != "app":
            assert env == {
                "VOX_PRODUCTION": "true",
                "VOX_PG_DSN": SAMPLE["VOX_PG_MIGRATE_DSN"],
            }
    assert services["migrate"]["command"] == ["migrate", "up"]
    assert services["grant"]["command"] == ["migrate", "grant-runtime", "--", "game"]
    assert services["seed"]["command"] == ["seed"]
    for first, second in [("migrate", "grant"), ("grant", "seed"), ("seed", "app")]:
        assert (
            services[second]["depends_on"][first]["condition"]
            == "service_completed_successfully"
        )
    app = services["app"]
    for svc in [services["migrate"], app]:
        assert svc["depends_on"]["proxy"]["condition"] == "service_healthy"
    assert app["network_mode"] == "service:proxy" and app["command"] == ["serve"]
    assert SAMPLE["VOX_PG_MIGRATE_DSN"] not in json.dumps(app)
    env = app["environment"]
    for var in [
        "VOX_PG_DSN",
        "VOX_PG_RUNTIME_ROLE",
        "VOX_OIDC_ISSUER",
        "VOX_OIDC_JWKS_URL",
    ]:
        assert env[var] == SAMPLE[var]
    assert (
        env["VOX_WS_BIND"] == "127.0.0.1:8080"
        and env["VOX_TRUSTED_PROXIES"] == "127.0.0.1/32"
    )
    assert not {"VOX_DEVELOPMENT", "VOX_ALLOW_GIVE", "VOX_PG_MIGRATE_DSN"} & set(env)
    assert (
        app["stop_grace_period"] == "40s"
        and env["VOX_SHUTDOWN_TIMEOUT_SECONDS"] == "30"
    )
    assert "http://127.0.0.1:8080/readyz" in app["healthcheck"]["test"]


if __name__ == "__main__":
    check()
    print("Default, development and production Compose settings verified")
