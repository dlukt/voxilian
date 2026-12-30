"""Reconcile editable ISMs against the previous deterministic forest."""

from collections import Counter
import hashlib
import json
import math
import struct
from typing import NamedTuple

from . import land, layout


def reservations(preview):
    """Use the editor export. Coordinates and spawn rolls are discrete v1 cells."""
    cells = set()

    def cover(x, u, z, v):
        cells.update((i, j) for i in range(max(x, land.WEST), min(u, land.EAST))
                     for j in range(max(z, land.NORTH), min(v, land.SOUTH)))

    def approach(point):
        x, _, z = point
        cover(x-1, x+2, z-1, z+2)

    for rect in (land.GATE, land.COURT, land.CLEARING, (0, 1, -36, -24)):
        cover(*rect)
    for material, x, y, z, u, h, v in preview["boxes"]:
        if y <= -1 < h and preview["materials"][material] == "soil":
            cover(x, u, z, v)
    for marker in preview["markers"]:
        if marker["kind"] == "hostile":
            x, _, z = marker["position"]
            r = marker.get("radius", 0)
            cells.update((i, j) for i in range(max(x-r, land.WEST), min(x+r+1, land.EAST))
                         for j in range(max(z-r, land.NORTH), min(z+r+1, land.SOUTH))
                         if (i-x)**2 + (j-z)**2 <= r*r)
        else:
            approach(marker["position"])
    for region in preview["regions"]:
        if region["kind"] == "portal":
            x, _, z = region["min"]
            u, _, v = region["max"]
            cover(x, u, z, v)
            approach(region["destination"])
    return cells


class Plan(NamedTuple):
    groups: dict
    recipe: str
    manual: int


def stamp(groups):
    # Sort, including duplicate poses. Instance indices can change on delete.
    digest = hashlib.sha256()
    for name in sorted(groups):
        digest.update(name.encode())
        digest.update(struct.pack("<I", len(groups[name])))
        for p in sorted(groups[name]):
            digest.update(struct.pack("<9d", *p))
    return digest.hexdigest()


def slot(name, p):
    # A hand-shaped trunk or rock owns its whole anchor across seed changes.
    # Deleting one of many grass blades in a square must leave its neighbours.
    if name in layout.TREES:
        return ("Tree", *p.cell)
    if name.startswith("Boulder"):
        return ("Boulder", *p.cell)
    return (name, round(p.x*10000), round(p.z*10000))


def changes(before, after):
    """Remove only surplus indices. Never reconstruct a retained hand edit."""
    for name, group in before.items():
        wanted = Counter(after[name])
        remove = []
        for i, p in enumerate(group):
            if wanted[p]:
                wanted[p] -= 1
            else:
                remove.append(i)
        if remove or any(wanted.values()):
            yield name, remove, list(wanted.elements())


def plan(relief, world, blocked, seed=None, *, history=None, saved=None):
    """Replay the last recipe before interpreting edits, then use the new mask."""
    manual, cut = {}, set()
    if history is not None:
        previous = json.loads(history)
        if previous["version"] != 1:
            raise ValueError("Unsupported woodland recipe")
        old = layout.forest(relief, world, set(map(tuple, previous["blocked"])), previous["seed"])
        if previous["source"] != stamp(old) or old.keys() != saved.keys():
            raise ValueError("Check the previous woodland recipe and the saved mesh groups")
        cut.update(map(tuple, previous["cut"]))
        for name, group in old.items():
            expected = Counter(p for p in group if slot(name, p) not in cut)
            live = Counter(saved[name])
            if name in ("Ground", "GateEdge") and expected != live:
                raise ValueError(f"Unexpected transform for {name}")
            cut.update(slot(name, p) for p in expected - live)
            cut.update(slot(name, p) for p in live - expected)
        # A second rock at a generated anchor makes the whole arrangement
        # manual, even when it uses a different mesh variant. Keep both.
        for name, group in saved.items():
            manual[name] = [p for p in group if slot(name, p) in cut]
            for p in manual[name]:
                if (not all(map(math.isfinite, p)) or not land.inside(layout.BOUNDS, p.x, p.z)
                        or p.cell in blocked or min(p.width, p.depth, p.tall) <= 0):
                    raise ValueError(f"Check the hand-placed {name} at {p.cell}")
        if seed is None:
            seed = previous["seed"]
    if seed is None:
        seed = layout.SEED
    if type(seed) is not int or not 0 <= seed <= 0xffffffff:
        raise ValueError("Use a seed between 0 and 4294967295")
    groups = layout.forest(relief, world, blocked, seed)
    source = stamp(groups)
    for name, group in groups.items():
        groups[name] = [p for p in group if slot(name, p) not in cut] + manual.get(name, [])
        if not groups[name]:
            raise ValueError(f"The saved level requires a nonempty {name} group")
    trees, _ = layout.ground_truth(world)
    if Counter(p.cell for k in layout.TREES for p in groups[k]) != Counter(trees.keys()):
        raise ValueError("Keep one trunk in each draft tree cell")
    record = dict(version=1, seed=seed, blocked=sorted(blocked), source=source,
                  cut=sorted(cut), placed=stamp(groups))
    return Plan(groups, json.dumps(record, separators=(",", ":")), sum(map(len, manual.values())))
