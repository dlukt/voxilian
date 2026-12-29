"""Check the UE captures in display space. Values are 8-bit luma, not irradiance."""

import json
import sys
from pathlib import Path

import numpy as np
from PIL import Image
from saltwind_maps import FINISHES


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


if __name__ == "__main__":
    print(json.dumps(check(Path(sys.argv[1])), indent=2))
