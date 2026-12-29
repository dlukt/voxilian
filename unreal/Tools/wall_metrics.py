"""Reproduce the Saltwind edge and grazing-light measurements from the wall study."""

import itertools
import json
import statistics
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def rgb(path, width, height, *, transpose=False):
    # Work in the files' encoded RGB values. Alpha is not part of the comparison.
    command = ["magick", str(path), "-alpha", "off", "-depth", "8"]
    if transpose:
        command.append("-transpose")
    output = subprocess.check_output([*command, "-format", "%wx%h\n", "-write", "info:-", "rgb:-"])
    size, _, data = output.partition(b"\n")
    if size != f"{width}x{height}".encode() or len(data) != width * height * 3:
        raise ValueError(f"Unexpected image size in {path}")
    return data


def difference(a, b):
    return sum(abs(x - y) for x, y in zip(a, b, strict=True)) / len(a)


def seam(rows):
    border = difference(rows[-1], rows[0])
    middle = statistics.median(difference(a, b) for a, b in itertools.pairwise(rows))
    if not middle:
        raise ValueError("Flat sample, no interior contrast")
    return {"border": round(border, 3), "interior_median": round(middle, 3), "ratio": round(border / middle, 3)}


def tile(path, span):
    report = {}
    for axis in ("left_right", "top_bottom"):
        data = rgb(path, span, span, transpose=axis == "left_right")
        stride = 3 * span
        report[axis] = seam([data[i:i + stride] for i in range(0, len(data), stride)])
    return report


def measure(directory):
    response = {}
    for key in ("scan", "image", "relief"):
        left, right = (rgb(directory / f"{key}-{side}.png", 1920, 1080) for side in ("left", "right"))
        response[key] = round(difference(left, right), 3)
    if response["relief"] <= max(response["scan"], response["image"]):
        raise ValueError("The normal map control did not respond more strongly than both flat samples")
    return {
        "scan_1k": tile(ROOT / "build/saltwind/1k/medieval_blocks_03_diff_1k.jpg", 1024),
        "image_original": tile(ROOT / "docs/media/saltwind/shell-limestone.png", 1254),
        "image_1k": tile(directory / "Study.png", 1024),
        "lighting_mean_absolute_difference": response,
    }


if __name__ == "__main__":
    print(json.dumps(measure(Path(sys.argv[1])), indent=2))
