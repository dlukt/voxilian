#!/usr/bin/env python3
"""Reproduce the Saltwind references and resolution samples outside Unreal."""

import argparse
import hashlib
import io
import json
import re
import zipfile
from pathlib import Path
from urllib.request import Request, urlopen

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
SOURCES = json.loads((HERE / "saltwind_sources.json").read_text())["textures"]
FINISHES = json.loads((HERE.parent / "Art/Saltwind/finishes.json").read_text())
CACHE = ROOT / "build/saltwind/1k"
POLY = "https://dl.polyhaven.org/file/ph-assets/Textures/jpg"
AMBIENT = "https://ambientcg.com/get?file="
SIZES = ("1k", "2k", "4k")


def sources_at(size):
    if size == "1k":
        return SOURCES
    hashes = json.loads((HERE / "saltwind_sizes.json").read_text())[size]
    return {role: dict(SOURCES[role], sha256=channels) for role, channels in hashes.items()}


def fetch(url, limit):
    request = Request(url, headers={"User-Agent": "Voxilian/1.0 (Saltwind material references)"})
    with urlopen(request, timeout=60) as response:
        data = response.read(limit + 1)
    if len(data) > limit:
        raise ValueError(f"Oversize response for {url}")
    return data


def source_files(spec, size="1k"):
    source = spec["source"]
    asset = source.rsplit("/", 1)[1]
    if size not in SIZES or not re.fullmatch(r"[A-Za-z0-9_]+", asset) or not spec["sha256"]:
        raise ValueError(f"Invalid source {source}")
    if source.startswith("https://polyhaven.com/a/"):
        pattern = asset + "_{}_" + size + ".jpg"
        archive = None
    elif source.startswith("https://ambientcg.com/a/"):
        stem = asset + "_" + size.upper() + "-JPG"
        pattern = stem + "_{}.jpg"
        archive = AMBIENT + stem + ".zip"
    else:
        raise ValueError(f"Unknown source {source}")
    files = {}
    for channel, digest in spec["sha256"].items():
        if not re.fullmatch(r"[A-Za-z_]+", channel) or not re.fullmatch(r"[0-9a-f]{64}", digest):
            raise ValueError(f"Invalid {channel} record for {asset}")
        files[pattern.format(channel)] = digest
    return asset, archive, files


def receive(spec, cache, check, size="1k"):
    asset, archive, files = source_files(spec, size)
    map_limit, zip_limit = {"1k": (8, 32), "2k": (16, 48), "4k": (48, 160)}[size]
    missing = {}
    for name, digest in files.items():
        path = cache / name
        if not path.is_file() or hashlib.sha256(path.read_bytes()).hexdigest() != digest:
            if check:
                raise ValueError(f"Missing or modified {name}")
            missing[name] = digest

    def store(name, data):
        if hashlib.sha256(data).hexdigest() != missing[name]:
            raise ValueError(f"Unexpected data for {name}")
        (cache / name).write_bytes(data)

    if missing and archive:
        # Pin the maps themselves. Ignore bundled DCC projects and other zip entries.
        with zipfile.ZipFile(io.BytesIO(fetch(archive, zip_limit << 20))) as bundle:
            for name in missing:
                if bundle.getinfo(name).file_size > map_limit << 20:
                    raise ValueError(f"Oversize image {name}")
                store(name, bundle.read(name))
    else:
        for name in missing:
            store(name, fetch(f"{POLY}/{size}/{asset}/{name}", map_limit << 20))
    return len(files)


def check_references():
    records = json.loads((ROOT / "docs/media/saltwind/generated.json").read_text())["images"]
    for item in records.values():
        path = ROOT / item["path"]
        if hashlib.sha256(path.read_bytes()).hexdigest() != item["sha256"]:
            raise ValueError(f"Modified reference {path.name}")
        if not (ROOT / item["prompt"]).read_text().strip() or set(item["references"]) - records.keys():
            raise ValueError(f"Incomplete provenance for {path.name}")
    return len(records)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--size", choices=SIZES, default="1k")
    parser.add_argument("--check", action="store_true", help="only verify existing files, without network access")
    args = parser.parse_args()
    try:
        cache = CACHE.parent / args.size
        if not args.check:
            cache.mkdir(parents=True, exist_ok=True)
            # The artist may run this before either project launcher creates build/.gdignore.
            (CACHE.parent / ".gdignore").touch()
        count = sum(receive(spec, cache, args.check, args.size) for spec in sources_at(args.size).values())
        images = check_references()
    except (OSError, KeyError, ValueError, zipfile.BadZipFile) as error:
        parser.exit(1, f"Saltwind references: {error}\n")
    print(f"Verified {count} CC0 maps in {cache} and {images} generated references.")


if __name__ == "__main__":
    main()
