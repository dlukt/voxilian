"""Parts list and dry fit for the entrance gable. All transforms are rigid."""

import json
from typing import NamedTuple

from . import frame, masonry, roof
from .frame import EAVE, HALF, RISE


class Placement(NamedTuple):
    part: str
    xyz: tuple[float, float, float]
    yaw: int = 0


def blockout(snapshot):
    """Same boxes used for play, in local cm. Expose only 14 cm of subfloor."""
    data = json.loads(snapshot.read_text())
    boxes = []
    for kind, x, y, z, end_x, end_y, end_z in data["boxes"]:
        floor = end_y == 0 and data["materials"][kind] in ("limestone", "planks")
        if (y >= 0 or floor) and x >= 3 and end_x <= 13 and z >= -36 and end_z <= -26:
            low = ((-end_z - 31) * 100, (x - 8) * 100, -14 if floor else y * 100)
            high = ((-z - 31) * 100, (end_x - 8) * 100, end_y * 100)
            boxes.append((low, high))
    if not boxes:
        raise ValueError("No above-ground waystation geometry in North Gate")
    return boxes


def components():
    return {
        "FootingA": masonry.footing(10),
        "FootingB": masonry.footing(11),
        "PostA": frame.post(12),
        "PostB": frame.post(13),
        "Tie": frame.tie(),
        "Sun": frame.sun_mark(),
        "Brace": frame.knee(),
        "Plate": frame.runner(),
        "King": frame.king(),
        "Purlin": frame.beam((0, -496, 0), (0, 496, 0), 30, 30, 75),
        "Collar": frame.beam((-215, 0, 0), (215, 0, 0), 16, 18, 76),
        "JambA": masonry.wall(200, 400, 23),
        "JambB": masonry.wall(200, 400, 24),
        "Sill": masonry.wall(400, 100, 25, sill=True),
        "Lintel": masonry.wall(400, 100, 26, lintel=True),
        "Bench": frame.bench_top(),
        "Trestle": frame.trestle(),
        "Stretcher": frame.beam((-184, 0, 0), (184, 0, 0), 12, 12, 90),
        "Gable": roof.gable(),
        "Deck": roof.deck(),
        "Rafter": roof.rafter(),
        "Verge": roof.rake(),
        "RidgeA": roof.ridge(141),
        "RidgeB": roof.ridge(142),
        "Finial": roof.finial(),
        **{f"Slate{i}": roof.courses(i) for i in range(3)},
        **{f"Floor{i}": frame.floor(191 + i) for i in range(3)},
        **{f"Threshold{i}": masonry.threshold(43 + i) for i in range(4)},
    }


def assembly():
    """Local origin under the ridge, +Y from the entrance to the window."""
    parts = [
        Placement("Tie", (0, -350, 350)),
        Placement("Sun", (0, -374, 374)),
        Placement("King", (0, -350, 398)),
        Placement("Purlin", (0, 0, 610)),
        Placement("Sill", (0, 300, 0)),
        Placement("Lintel", (0, 300, 300)),
        Placement("Gable", (0, 350, 400)),
        Placement("Finial", (0, -500, EAVE + RISE)),
        Placement("Finial", (0, 500, EAVE + RISE), 180),
        Placement("Bench", (0, 200, 42)),
        Placement("Stretcher", (0, 247, 21)),
    ]
    for side, variant, yaw in [(-1, "A", 0), (1, "B", 180)]:
        x = side * 350
        parts.extend([
            Placement("Footing" + variant, (x, -350, 0)),
            Placement("Post" + variant, (x, -350, 62)),
            Placement("Brace", (side * 327, -350, 234), yaw),
            Placement("Brace", (x, -327, 282), 90),
            Placement("Plate", (x, 0, 398)),
            Placement("Collar", (0, side * 140, 509)),
            Placement("Jamb" + variant, (side * 300, 300, 0)),
            Placement("Deck", (side * HALF, 0, EAVE), yaw),
        ])
        for y in range(-490, 491, 70):
            parts.append(Placement("Rafter", (side * HALF, y, EAVE), yaw))
        for y in (-500, 500):
            parts.append(Placement("Verge", (side * HALF, y, EAVE), yaw))
        for i in range(3):
            start = (side * (HALF - i * HALF / 3), 0, EAVE + i * RISE / 3)
            parts.append(Placement(f"Slate{i}", start, yaw))
    for i, variant in enumerate("ABAAB"):
        parts.append(Placement("Ridge" + variant, (0, -500 + 200 * i, EAVE + RISE)))
    for x in (-171, 0, 171):
        parts.append(Placement("Trestle", (x, 247, 0)))
    for i, variant in enumerate([0, 2, 1, 0, 1, 2]):
        parts.append(Placement(f"Floor{variant}", (-250 + i * 100, 0, 0), 180 * (i % 2)))
    for i, x in enumerate(range(-350, 400, 100)):
        for j, y in enumerate(range(-450, 300, 100)):
            if abs(x) > 300 or y < -300:
                parts.append(Placement(f"Threshold{(j + 3 * i) % 4}", (x, y, 0), 180 * (j % 2)))
    return parts
