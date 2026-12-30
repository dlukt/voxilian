"""Check the UE captures in display space. Values are 8-bit luma, not irradiance."""

import argparse
import json
from itertools import pairwise
from pathlib import Path

import numpy as np
from PIL import Image
from saltwind_sources import FINISHES, SIZES


def luma(folder, stem):
    with Image.open(folder / f"{stem}.png") as image:
        if image.size != (768, 768):
            raise ValueError(f"Unexpected swatch size for {stem}")
        return np.float32(image.convert("L"))


def probe(pixels, side):
    # Stay off quadrant boundaries and the very edge of the reference plane.
    centres = [pixels[y-90:y+90, x-90:x+90] for y in (192, 576) for x in (192, 576)]
    levels = [round(float(c.mean()), 1) for c in centres]
    index = ["left", "right", "top", "bottom"].index(side)
    if levels[index] - levels[index ^ 1] < 80:
        raise ValueError(f"Normal orientation failed from {side}: {levels}")
    return levels


def compare(dry, wet, label):
    def measure(pixels):
        if float(np.mean(np.abs(np.diff(pixels, axis=0)))) < 1:
            raise ValueError(f"Lost surface detail in {label}")
        return {"mean": round(float(pixels.mean()), 1),
                "p99.5": round(float(np.percentile(pixels, 99.5)), 1)}

    a, b = measure(dry), measure(wet)
    if b["mean"] >= a["mean"] or b["p99.5"] <= a["p99.5"]:
        raise ValueError(f"No darkening or highlight gain in {label}: {a}, {b}")
    return {"dry": a, "wet": b}


def check(folder):
    results = {"probe": {side: probe(luma(folder, f"probe-{side}"), side)
                         for side in ("left", "right", "top", "bottom")}}
    for role in FINISHES:
        results[role] = {}
        for angle in ("front", "side"):
            dry, wet = [luma(folder, f"{role}-{state}-{angle}") for state in ("dry", "wet")]
            results[role][angle] = compare(dry, wet, f"{role} {angle}")
    return results


def detail(image):
    # One value per horizontal pair. Interpolation also affects this number.
    y = np.float32(image.convert("L"))
    return round(float(np.abs(np.diff(y, axis=1)).mean()), 2)


def resolutions(folder):
    report = {}
    for role, recipe in FINISHES.items():
        for cm in recipe["views_cm"]:
            key = f"{role}-{cm}cm"
            samples = []
            contrast = {}
            for size in SIZES:
                with Image.open(folder / size / f"{key}.png") as shot:
                    low, high = shot.convert("L").getextrema()
                    if shot.size != (1920, 1080) or low == high:
                        raise ValueError(f"Bad capture {size}/{key}")
                    contrast[size] = detail(shot)
                    samples.append(np.asarray(shot.convert("RGB"), dtype=np.int16))
            deltas = [round(float(np.abs(b - a).mean()), 2) for a, b in pairwise(samples)]
            report[key] = {"horizontal_contrast": contrast, "mean_rgb_change": deltas}
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", type=Path)
    parser.add_argument("--resolutions", action="store_true")
    args = parser.parse_args()
    print(json.dumps((resolutions if args.resolutions else check)(args.folder), indent=2))
