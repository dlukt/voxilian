"""Parts list and dry fit for the entrance gable. All transforms are rigid."""

import json

from . import frame, masonry, roof
from .frame import EAVE, HALF, RISE
from .joints import Placement, SHORT_RISE, SHORT_RUN, sockets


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
        "ShortRafter": roof.rafter(SHORT_RUN),
        "ShortDeck": roof.deck(16),
        "ShortVerge": roof.rake(SHORT_RUN),
        "ShortKing": frame.beam((0, 0, 0), (0, 0, 58), 29, 29, 96),
        **{f"Slate{i}": roof.courses(i) for i in range(3)},
        **{f"Floor{i}": frame.floor(191 + i) for i in range(3)},
        **{f"Threshold{i}": masonry.threshold(43 + i) for i in range(4)},
    }


def seat(front):
    bench = Placement("Bench", (0, front, 42))
    legs = [bench.fit(key, "Trestle", "Seat") for key in ("LegA", "LegB", "LegC")]
    return [bench, legs[1].fit("Rail", "Stretcher"), *legs]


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
        *seat(200),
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
    for i, variant in enumerate([0, 2, 1, 0, 1, 2]):
        parts.append(Placement(f"Floor{variant}", (-250 + i * 100, 0, 0), 180 * (i % 2)))
    for i, x in enumerate(range(-350, 400, 100)):
        for j, y in enumerate(range(-450, 300, 100)):
            if abs(x) > 300 or y < -300:
                parts.append(Placement(f"Threshold{(j + 3 * i) % 4}", (x, y, 0), 180 * (j % 2)))
    return parts


def rest():
    """Open on four sides. The ridge runs north, the seat looks west."""
    parts = seat(150)
    for side in (-1, 1):
        bases = [Placement("Footing" + v, (x, side*200, 0))
                 for x, v in [(-350, "A"), (350, "B")]]
        posts = [b.fit("Post", "Post" + b.part[-1]) for b in bases]
        tie = posts[0].fit("Head", "Tie", "EndA")
        if tie.point("EndB") != posts[1].point("Head"):
            raise ValueError("Check the spacing of the posts")
        parts.extend([*bases, *posts, tie, posts[0].fit("KneeA", "Brace"),
                      posts[1].fit("KneeB", "Brace", yaw=180)])
        for post in posts:
            parts.append(post.fit("ReturnA" if side < 0 else "ReturnB", "Brace", yaw=-side*90))
        if side < 0:
            for name in ("PlateA", "PlateB"):
                cross = tie.fit(name, "Collar", "BearingA", yaw=90)
                king = cross.fit("Crown", "ShortKing", yaw=180 if name == "PlateA" else 0)
                parts.extend([cross, king, king.fit("Boss", "Sun")])
                if name == "PlateA":
                    parts.append(king.fit("Head", "Purlin", "BearingA"))

    # Keep the slate overlaps, pitch and UV scale. Two panels cover this
    # shorter run. The same copper cap and finials close the full ridge.
    eave = 360
    for side in (-1, 1):
        yaw = 90 if side < 0 else 270
        edge = (0, side*SHORT_RUN, eave)
        first = Placement("Slate0", edge, yaw)
        parts.extend([first, first.fit("Next", "Slate1"), Placement("ShortDeck", edge, yaw)])
        for x in range(-490, 491, 70):
            parts.append(Placement("ShortRafter", (x, *edge[1:]), yaw))
        for x in (-500, 500):
            parts.append(Placement("ShortVerge", (x, *edge[1:]), yaw))
    ridge = Placement("RidgeB", (-500, 0, eave + SHORT_RISE), 270)
    parts.extend([ridge, Placement("Finial", ridge.xyz, ridge.yaw)])
    for variant in "ABAA":
        ridge = ridge.fit("Next", "Ridge"+variant)
        parts.append(ridge)
    parts.append(ridge.fit("Next", "Finial", yaw=180))

    for j in range(5):
        if 0 < j < 4:
            parts.append(Placement(f"Floor{j-1}", (0, j*100-200, 0), 90 if j % 2 else 270))
        for i in range(8):
            if j in (0, 4) or i in (0, 7):
                parts.append(Placement(f"Threshold{(3*i+j)%4}", (i*100-350, j*100-200, 0), 180*(i%2)))
    return parts
