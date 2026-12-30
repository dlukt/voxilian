"""Build the three aligned Saltwind textures per tile. Run with system Python."""

import argparse
import json
from pathlib import Path

import numpy as np
from PIL import Image
from saltwind_sources import CACHE, SOURCES, receive, source_files

# Tint in sRGB, saturation, tangent slope gain, roughness offset, exposed wetness.
# Keep the original UVs across all three maps. Use only the oak scan for the beam.
FINISHES = {
    "limestone": ((1.27, 1.29, 1.33), 0.60, 0.47, -0.12, 0.16),
    "oak":       ((0.86, 0.82, 0.80), 0.52, 2.40,  0.29, 0.00),
    "slate":     ((0.62, 0.68, 0.76), 0.47, 0.85,  0.08, 0.58),
    "copper":    ((0.58, 0.71, 0.70), 0.62, 1.45,  0.00, 0.38),
    "cobbles":   ((0.94, 1.00, 1.13), 0.72, 0.85,  0.03, 0.85),
    "soil":      ((1.09, 1.00, 0.93), 0.87, 0.66, -0.06, 0.66),
    "moss":      ((0.66, 0.81, 0.53), 0.82, 0.65,  0.15, 0.46),
}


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
    tint, saturation, gain, bias, _ = FINISHES[role]
    grey = colour.mean(axis=2, keepdims=True)
    colour = (grey + saturation * (colour - grey)) * np.float32(tint)
    roughness = roughness + bias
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
    return {"BC": encode(colour), "N": normal_dx(normal, gain), "ORM": encode(orm)}


def tile(role):
    spec = SOURCES[role]
    receive(spec, CACHE, check=True)
    _, archive, files = source_files(spec)
    paths = dict(zip(spec["sha256"], files, strict=True))

    def read(key, mode="RGB"):
        with Image.open(CACHE / paths[key]) as image:
            if image.size != (1024, 1024):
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


def write_set(output):
    specs = {}
    for role in [*FINISHES, "probe"]:
        maps = calibration() if role == "probe" else tile(role)
        spec = {"tile_cm": 100, "wetness": 0.0, "resolution": len(maps["BC"])}
        if role != "probe":
            spec.update(tile_cm=SOURCES[role]["tile_cm"], wetness=FINISHES[role][-1])
        for kind, pixels in maps.items():
            name = f"T_SW_{role.title()}_{kind}.png"
            Image.fromarray(pixels).save(output / name, compress_level=2)
            spec[kind] = name
        specs[role] = spec
    (output / "tiles.json").write_text(json.dumps(specs, indent=2) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    write_set(parser.parse_args().output)
