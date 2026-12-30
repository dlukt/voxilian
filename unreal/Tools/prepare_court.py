"""Sample the pinned CC0 cobble heights for the forecourt geometry."""

import sys
from pathlib import Path

from PIL import Image
from saltwind_sources import CACHE, SOURCES, receive
from waystation.court import SAMPLES

if __name__ == "__main__":
    CACHE.mkdir(parents=True, exist_ok=True)
    spec = SOURCES["cobbles"]
    receive(dict(spec, sha256={"disp": spec["sha256"]["disp"]}), CACHE, False)
    with Image.open(CACHE / "cobblestone_floor_04_disp_1k.jpg") as image:
        heights = image.convert("L").resize((SAMPLES, SAMPLES), Image.Resampling.BOX)
    Path(sys.argv[1]).write_bytes(heights.tobytes())
