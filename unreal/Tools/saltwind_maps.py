"""Build the three aligned Saltwind textures per tile. Run with system Python."""

import argparse
import json
from pathlib import Path

import numpy as np
from PIL import Image
from saltwind_sources import (
    CACHE,
    FINISHES,
    SIZES,
    SOURCES,
    receive,
    source_files,
    sources_at,
)


def encode(values):
    return np.rint(values.clip(0, 1) * 255).astype(np.uint8)


def normal_dx(normal, gain):
    # Some scans have a constant tilt. Centre XY but preserve both channel signs.
    xy = normal[:, :, :2] * 2 - 1
    xy -= xy.mean(axis=(0, 1), dtype=np.float64)
    xy *= gain
    z = np.maximum(0.10, normal[:, :, 2:] * 2 - 1)
    unit = np.concatenate((xy, z), axis=2)
    unit /= np.linalg.norm(unit, axis=2, keepdims=True)
    return encode(unit * 0.5 + 0.5)


def finish(role, colour, normal, occlusion, roughness, metal=None):
    recipe = FINISHES[role]
    grey = colour.mean(axis=2, keepdims=True)
    colour = (grey + recipe["saturation"] * (colour - grey)) * np.float32(recipe["tint"])
    roughness = roughness + recipe["roughness_bias"]
    if role == "oak":
        # Increase grain contrast around the weathered midtone, without borrowing
        # highlights or joints from the unrelated worn plank reference.
        colour += (grey - 0.47) * 0.38
    if role == "copper":
        # The oxide is a dielectric. Give the exposed conductor a warm reflection.
        fraction = metal[:, :, None]
        colour = colour * (1 - fraction) + fraction * np.float32([0.96, 0.79, 0.67])
        roughness += (1 - metal) * 0.16
    else:
        # Even the non-metal ARM JPEGs have a little colour leakage into blue.
        metal = np.zeros_like(occlusion)
    orm = np.stack((occlusion, roughness.clip(0.22, 0.96), metal), axis=2)
    return {"BC": encode(colour), "N": normal_dx(normal, recipe["slope"]), "ORM": encode(orm)}


def tile(role, size):
    spec = sources_at(size)[role]
    cache = CACHE.parent / size
    receive(spec, cache, check=True, size=size)
    _, archive, files = source_files(spec, size)
    paths = dict(zip(spec["sha256"], files, strict=True))

    def read(key, mode="RGB"):
        with Image.open(cache / paths[key]) as image:
            if image.size != (int(size[0]) * 1024,) * 2:
                raise ValueError(f"Bad tile size for {paths[key]}")
            return np.asarray(image.convert(mode), dtype=np.float32) / 255

    if archive:
        roughness = read("Roughness", "L")
        ao = read("AmbientOcclusion", "L") if role == "moss" else np.ones_like(roughness)
        metal = read("Metalness", "L") if role == "copper" else None
        return finish(role, read("Color"), read("NormalDX"), ao, roughness, metal)
    arm = read("arm")
    return finish(role, read("diff"), read("nor_dx"), arm[:, :, 0], arm[:, :, 1])


def calibration():
    # A known outward tilt in each quadrant, ordered left/right, up/down.
    normal = np.empty((256, 256, 3), dtype=np.uint8)
    normal[:128, :128], normal[:128, 128:] = (51, 128, 230), (204, 128, 230)
    normal[128:, :128], normal[128:, 128:] = (128, 51, 230), (128, 204, 230)
    return {"BC": np.full_like(normal, 150), "N": normal, "ORM": np.full_like(normal, [255, 215, 0])}


def write_set(output, size=None):
    specs = {}
    for role in ([*FINISHES, "probe"] if size is None else FINISHES):
        if role == "probe":
            maps = calibration()
        else:
            target = FINISHES[role]["size"] if size == "selected" else size or "1k"
            maps = tile(role, target)
        spec = {"tile_cm": 100, "wetness": 0.0, "resolution": len(maps["BC"])}
        if role != "probe":
            spec.update(tile_cm=SOURCES[role]["tile_cm"], wetness=FINISHES[role]["wetness"])
        for kind, pixels in maps.items():
            name = f"T_SW_{role.title()}_{kind}.png"
            Image.fromarray(pixels).save(output / name, compress_level=2)
            spec[kind] = name
        specs[role] = spec
    (output / "tiles.json").write_text(json.dumps(specs, indent=2) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    parser.add_argument("--size", choices=[*SIZES, "selected"], help="build without the calibration tile")
    args = parser.parse_args()
    if args.size == "selected":
        for role, recipe in FINISHES.items():
            size = recipe["size"]
            cache = CACHE.parent / size
            cache.mkdir(parents=True, exist_ok=True)
            (cache.parent / ".gdignore").touch()
            receive(sources_at(size)[role], cache, check=False, size=size)
    write_set(args.output, args.size)
