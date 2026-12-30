"""Recognise the approved clearing and describe persistent assembly slots."""

from copy import deepcopy
import hashlib
import json
from typing import NamedTuple

from waystation import court, layout
from waystation.joints import Placement


# Hash the exported geometry, published inputs and relief. A text edit or
# harmless reorder changes the draft revision, but needs no new art review.
# Each value covers one surveyed pad position between the existing trees.
APPROVED = {
    -58: "6dcd94362863a897751471eb4204da1f87012223f2e9d22585530cad6079089f",
    -57: "c51fd277153394948930a326b5e2b035ec3c5480045e4ec4ea4f1265f4d9923a",
    -56: "f759d934872cf8d5093e6d95cdd74b19cd8402f5ccf8f686b2edbf4137c4a5f4",
}
ORIGIN = (3100, 800, 0)
# The eleven local boxes, relative to the north edge of the pad in Z.
# Only their material and dimensions identify them. Names are user text.
BOXES = (
    ("limestone", 1, -1, 0, 6, 0, 8),
    ("planks", 2, -1, 1, 5, 0, 7),
    *(("timber", x, 0, z, x+1, 3, z+1) for x in (1, 5) for z in (0, 7)),
    *(("timber", x, 3, 0, x+1, 4, 8) for x in (1, 5)),
    ("shingle", 0, 4, -1, 7, 5, 9),
    ("copper", 3, 5, -1, 4, 6, 9),
    ("planks", 5, 0, 2, 6, 1, 6),
)


class Revision(NamedTuple):
    draft: str
    snapshot: str
    north: int


def match(data, z):
    brushes = []
    for brush in data["brushes"]:
        x, y, a = brush["min"]
        u, v, b = brush["max"]
        if (brush["material"], x, y, a-z, u, v, b-z) in BOXES:
            brushes.append(brush)
    return brushes


def north(data):
    candidates = []
    for z in APPROVED:
        found = match(data, z)
        if len(found) == len(BOXES) and len({(b["material"], *b["min"], *b["max"]) for b in found}) == len(BOXES):
            candidates.append(z)
    if len(candidates) != 1:
        raise ValueError("Check all eleven rest brushes in the clearing")
    return candidates[0]


def move(data, z):
    """Move the brushes and viewpoint together, preserving labels and order."""
    if z not in APPROVED:
        raise ValueError("Outside the surveyed clearing")
    result = deepcopy(data)
    old = north(result)
    pins = [p for p in result["pins"] if p["position"] == [4, 0, old+4] and not p.get("rise")]
    if len(pins) != 1:
        raise ValueError("Expected one view pin in front of the seat")
    pins[0]["position"][2] = z+4
    for brush in match(result, old):
        for corner in ("min", "max"):
            brush[corner][2] += z-old
    return result


def fingerprint(data, world):
    # The game export omits the landscape pins themselves.
    relief = sorted((*p["position"], p["radius"], p["rise"]) for p in data["pins"]
                    if p.get("radius") and p.get("rise"))
    shape = {k: v for k, v in world.items() if k != "draft_hash"}
    return hashlib.sha256(json.dumps([shape, relief], sort_keys=True).encode()).hexdigest()


def read(raw, snapshot):
    data = json.loads(raw)
    world = json.loads(snapshot)
    draft = hashlib.sha1(raw, usedforsecurity=False).hexdigest()
    if world["draft_hash"] != draft:
        raise ValueError("North Gate export is stale")
    z = north(data)
    if fingerprint(data, world) != APPROVED[z]:
        raise ValueError("Review the art fit before accepting a new shape, relief or world")
    return Revision(draft, hashlib.sha1(snapshot, usedforsecurity=False).hexdigest(), z)


def placements(z, station=None, rest=None):
    """ID = assembly, structural role and joint in local millimetres.

    Local joints are immutable addresses in the kit. Neither the world
    transform, chosen finish, UE label nor iteration order identifies a slot.
    """
    plan = {}

    def add(group, parts, centre):
        for item in parts:
            role = item.part.rstrip("AB0123").lower()
            key = ".".join([group, role, *(str(round(x*10)) for x in item.xyz)])
            if key in plan:
                raise ValueError(f"Duplicate assembly slot {key}")
            plan[key] = item._replace(xyz=tuple(a+b for a, b in zip(centre, item.xyz)))

    add("station", layout.assembly() if station is None else station, ORIGIN)
    add("court", (Placement(k, (0, 0, 0)) for k in court.STRIPS), ORIGIN)
    add("rest", layout.rest() if rest is None else rest, (-100*(z+4), 350, 0))
    return plan
