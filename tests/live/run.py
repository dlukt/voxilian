#!/usr/bin/env python3
"""Exercise two real desktop sessions against a private, disposable dev stack."""
import argparse
import contextlib
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import sys
import tempfile

from playwright.sync_api import sync_playwright


ROOT = Path(__file__).resolve().parents[2]
SERVER = ROOT / "backend/voxilian"


def browser(index):
    # This subprocess receives the short-lived login URL through stdin only.
    # Never use the desktop browser, its profiles or an existing realm.
    issuer = os.environ["VOXILIAN_ISSUER"]
    if issuer != f"http://127.0.0.1:{int(os.environ['VOX_DEV_IDP_PORT'])}/realms/voxilian":
        raise ValueError("unexpected issuer")
    url = sys.stdin.readline(4096).strip()
    if not url.startswith(issuer + "/protocol/openid-connect/auth?"):
        raise ValueError("unexpected endpoint")
    account = json.loads(Path(os.environ["VOX_TEST_REALM"]).read_text())["users"][index]
    with sync_playwright() as pw:
        client = pw.chromium.launch(executable_path=shutil.which("chromium"), headless=True)
        page = client.new_page()
        page.goto(url)
        if not page.url.startswith(issuer + "/"):
            raise ValueError("unexpected login page")
        page.locator("#username").fill(account["username"])
        page.locator("#password").fill(account["credentials"][0]["value"])
        page.locator("#kc-login").click()
        page.get_by_text("Return to Voxilian").wait_for(timeout=15000)
        client.close()


def configure(folder, mode):
    realm = json.loads((SERVER / "deploy/keycloak/voxilian-realm.json").read_text())
    realm["users"] = [
        dict(username=name, enabled=True, email=name + "@example.invalid", emailVerified=True,
             firstName="Test", lastName=name, realmRoles=["offline_access"],
             credentials=[dict(type="password", value=secrets.token_urlsafe(24), temporary=False)])
        for name in ("buyer", "observer")
    ]
    # The enclosing temporary directory is private. Keycloak runs as another UID.
    src = folder / "realm.json"
    src.write_text(json.dumps(realm))
    src.chmod(0o644)
    seed = "18446744073709551615" if mode == "procedural" else "0"
    (folder / "test.json").write_text(json.dumps({"services": {
        "keycloak": {"volumes": [f"{src}:/opt/keycloak/data/import/voxilian-realm.json:ro"]},
        "app": {"environment": {"VOX_WORLD_MODE": mode, "VOX_WORLD_SEED": seed}},
    }}))
    with socket.socket() as game, socket.socket() as login:
        game.bind(("127.0.0.1", 0))
        login.bind(("127.0.0.1", 0))
        ws, idp = game.getsockname()[1], login.getsockname()[1]
    env = {k: v for k, v in os.environ.items()
           if not k.startswith(("KC_BOOTSTRAP_", "COMPOSE_", "VOX_", "VOXILIAN_"))}
    return dict(env, VOX_DEV_PORT=str(ws), VOX_DEV_IDP_PORT=str(idp),
                VOXILIAN_WS_URL=f"ws://127.0.0.1:{ws}/ws",
                VOXILIAN_ISSUER=f"http://127.0.0.1:{idp}/realms/voxilian",
                VOX_TEST_REALM=str(src), VOX_TEST_PYTHON=sys.executable, VOX_TEST_MODE=mode,
                XDG_DATA_HOME=str(folder / "data"), XDG_CONFIG_HOME=str(folder / "config"))


def exercise(mode, render):
    project = "voxtest" + secrets.token_hex(8)
    with tempfile.TemporaryDirectory(prefix="voxilian-") as private:
        folder = Path(private)
        env = configure(folder, mode)
        compose = ["docker", "compose", "--env-file", os.devnull, "-p", project,
                   "-f", "compose.yaml", "-f", str(folder / "test.json"), "--profile", "dev"]
        print("Starting", mode, "in", project, flush=True)
        try:
            subprocess.run(compose + ["up", "--build", "--wait", "--wait-timeout", "240"],
                           cwd=SERVER, env=env, check=True)
            display = ["--disable-vsync", "--max-fps", "120", "--audio-driver", "Dummy"] if render else ["--headless"]
            result = subprocess.run(["godot", *display, "--path", ".", "--script", "res://tests/live/journey.gd"],
                                    cwd=ROOT, env=env, text=True, timeout=300,
                                    stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
            for line in result.stdout.splitlines():
                if line.startswith("Journey "):
                    print(line)
            if result.returncode or "ERROR:" in result.stdout or "Journey complete" not in result.stdout:
                raise RuntimeError(f"{mode} desktop test failed")
        finally:
            subprocess.run(compose + ["down", "--volumes"], cwd=SERVER, env=env, check=True)
            with contextlib.suppress(subprocess.CalledProcessError):
                subprocess.run(["docker", "image", "rm", project + "-game:dev"],
                               check=True, stdout=subprocess.DEVNULL)


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--browser":
        try:
            browser(int(sys.argv[2]))
        except Exception:
            # Browser exceptions can contain redirect URLs.
            sys.exit(1)
    else:
        parser = argparse.ArgumentParser(description=__doc__)
        parser.add_argument("--mode", choices=["classic", "procedural"])
        parser.add_argument("--render", action="store_true", help="show and time the primary viewport")
        options = parser.parse_args()
        for selected in ([options.mode] if options.mode else ["classic", "procedural"]):
            exercise(selected, options.render)
