"""Kit joints in centimetres. The same points drive level placement and UE sockets."""

from typing import NamedTuple

from .frame import HALF, RISE

# X along a tie, Y from the entrance into the building. At a long beam
# the bearing points are inset from the sawn ends. Do not use mesh bounds
# for a joint (pegs, moss, bevels and slate overlaps change the bounds).
TILE = {"West": (-50, 0, 0), "East": (50, 0, 0)}
SHORT_RUN, SHORT_RISE = HALF * 2/3, RISE * 2/3
SOCKETS = {
    **{f"Footing{s}": {"Post": (0, 0, 62), "Fossil": (0, -41, 37)} for s in "AB"},
    **{f"Post{s}": {"Head": (0, 0, 288), "KneeA": (23, 0, 172), "KneeB": (-23, 0, 172),
                   "ReturnA": (0, 23, 220), "ReturnB": (0, -23, 220)} for s in "AB"},
    "Tie": {"EndA": (-350, 0, 0), "EndB": (350, 0, 0), "Boss": (0, -24, 24),
            "Crown": (0, 0, 48), "PlateA": (-350, 0, 48), "PlateB": (350, 0, 48)},
    "Brace": {"Seat": (116, 0, 116)},
    "Sun": {"Hub": (0, 0, 0)},
    "Plate": {"BearingA": (0, -350, 0), "BearingB": (0, 350, 0)},
    "King": {"Head": (0, 0, 203)},
    "ShortKing": {"Head": (0, 0, 58), "Boss": (0, -14.5, 29)},
    "Purlin": {"BearingA": (0, -350, -15), "BearingB": (0, 350, -15)},
    "Collar": {"Crown": (0, 0, 9), "BearingA": (-200, 0, -9), "BearingB": (200, 0, -9)},
    **{f"Jamb{s}": {"EdgeA": (-100, 0, 0), "EdgeB": (100, 0, 0),
                    "LintelA": (-100, 0, 300), "LintelB": (100, 0, 300)} for s in "AB"},
    **{key: {"EndA": (-200, 0, 0), "EndB": (200, 0, 0), "Crown": (0, 50, 100)}
       for key in ["Sill", "Lintel"]},
    "Bench": {"LegA": (-171, 47, 0), "LegB": (0, 47, 0), "LegC": (171, 47, 0)},
    "Trestle": {"Seat": (0, 0, 42), "Rail": (0, 0, 21)},
    "Stretcher": {"LegA": (-171, 0, 0), "LegB": (0, 0, 0), "LegC": (171, 0, 0)},
    "Gable": {"Peak": (0, 0, 250)},
    **{key: {"Peak": (HALF, 0, RISE)} for key in ["Deck", "Rafter", "Verge"]},
    **{"Short"+key: {"Peak": (SHORT_RUN, 0, SHORT_RISE)} for key in ["Deck", "Rafter", "Verge"]},
    **{f"Slate{i}": {"Next": (HALF/3, 0, RISE/3)} for i in range(3)},
    **{f"Ridge{s}": {"Next": (0, 200, 0)} for s in "AB"},
    "Finial": {"Lip": (0, 0, 0)},
    **{f"Floor{i}": {**TILE, "Front": (0, -300, 0), "Back": (0, 300, 0)} for i in range(3)},
    **{f"Threshold{i}": {**TILE, "Front": (0, -50, 0), "Back": (0, 50, 0)} for i in range(4)},
}


def sockets(key):
    return SOCKETS[key]


def rotate(point, yaw):
    if yaw % 90:
        raise ValueError("The Saltwind grid uses quarter turns")
    x, y, z = point
    for _ in range((yaw % 360) // 90):
        x, y = -y, x
    return x, y, z


class Placement(NamedTuple):
    part: str
    xyz: tuple[float, float, float]
    yaw: int = 0

    def point(self, socket):
        offset = rotate(sockets(self.part)[socket], self.yaw)
        return tuple(a+b for a, b in zip(self.xyz, offset))

    def fit(self, socket, part, joint=None, *, yaw=0):
        """Fit another part's pivot (or named joint) at this socket."""
        turn = (self.yaw + yaw) % 360
        offset = rotate(sockets(part)[joint] if joint else (0, 0, 0), turn)
        return Placement(part, tuple(a-b for a, b in zip(self.point(socket), offset)), turn)
