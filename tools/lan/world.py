#!/usr/bin/env python3
"""Start a separate development world for one private LAN playtest."""
import argparse
import ipaddress
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess


HERE = Path(__file__).resolve().parent
SERVER = HERE.parents[1] / "backend/voxilian"


def is_lan(host):
    ip = ipaddress.IPv4Address(host)
    return any(ip in ipaddress.ip_network(block)
               for block in ("192.168.0.0/16", "10.0.0.0/8", "172.16.0.0/12"))


def public_profile(path):
    data = json.loads(Path(path).read_text())
    host, port = data["address"].split(":")
    if not is_lan(host) or not 1024 <= int(port) <= 65535:
        raise SystemExit("Invalid LAN address.")
    cert = subprocess.check_output(["openssl", "x509", "-outform", "PEM"],
                                   input=data["certificate"], text=True)
    print(json.dumps(dict(address=f"{host}:{int(port)}", certificate=cert)))


def provision(folder, address):
    """Keep the original password, realm and certificate across restarts."""
    host, port = address.split(":")
    profile = folder / "lan.json"
    if profile.exists():
        if json.loads(profile.read_text())["address"] != address:
            raise SystemExit("This port already belongs to a different LAN profile.")
        return
    with socket.socket() as probe:
        probe.bind((host, int(port)))
    folder.mkdir(mode=0o700, parents=True, exist_ok=False)
    password = secrets.token_urlsafe(15)
    realm = json.loads((SERVER / "deploy/keycloak/voxilian-realm.json").read_text())
    realm["users"] = [dict(username="nuc", enabled=True, email="nuc@example.invalid",
                           firstName="Test", lastName="Player", emailVerified=True,
                           realmRoles=["offline_access"],
                           credentials=[dict(type="password", value=password, temporary=False)])]
    (folder / "player.txt").write_text(f"Voxilian   {address}\nUsername   nuc\nPassword   {password}\n")
    (folder / "realm.json").write_text(json.dumps(realm))
    # Keycloak reads the single bind-mounted file as its own UID.
    (folder / "realm.json").chmod(0o644)
    subprocess.run(["openssl", "req", "-new", "-x509", "-newkey", "ec",
                    "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes", "-days", "365",
                    "-subj", "/CN=Voxilian LAN", "-addext", f"subjectAltName=IP:{host}",
                    "-addext", "basicConstraints=critical,CA:FALSE", "-addext", "extendedKeyUsage=serverAuth",
                    "-out", "public.crt", "-keyout", "private.key"], cwd=folder, check=True)
    profile.write_text(json.dumps(dict(address=address, certificate=(folder / "public.crt").read_text())))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["up", "stop", "down", "ps", "profile"])
    parser.add_argument("host", nargs="?", help="private IPv4 address for up, or profile path for packaging")
    parser.add_argument("--port", type=int, default=27590)
    args = parser.parse_args()
    if args.command == "profile":
        if not args.host:
            parser.error("Supply the path to lan.json.")
        return public_profile(args.host)
    if not 1024 <= args.port <= 65535:
        parser.error("Choose a port from 1024 through 65535.")
    os.umask(0o077)
    folder = Path.home() / ".local/share/voxilian-lan" / str(args.port)
    if args.command == "up":
        if not args.host or not is_lan(args.host):
            parser.error("Supply the host's private IPv4 address.")
        provision(folder, f"{args.host}:{args.port}")
    env = {k: v for k, v in os.environ.items()
           if not k.startswith(("VOX_", "COMPOSE_", "KC_BOOTSTRAP_"))}
    env.update(LAN_PORT=str(args.port), LAN_DIR=str(folder), LAN_CONFIG=str(HERE / "nginx.conf"),
               LAN_UID=str(os.getuid()), LAN_GID=str(os.getgid()))
    command = ["up", "--build", "--wait", "--wait-timeout", "240"] if args.command == "up" else [args.command]
    subprocess.run(["docker", "compose", "--env-file", os.devnull, "-p", f"voxilian-lan-{args.port}",
                    "-f", "compose.yaml", "-f", str(HERE / "compose.yaml"), "--profile", "dev",
                    *command], cwd=SERVER, env=env, check=True)
    if args.command == "up":
        print("Client profile:", folder / "lan.json")
        print("Private player login:", folder / "player.txt")


if __name__ == "__main__":
    main()
