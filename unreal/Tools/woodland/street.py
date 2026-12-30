"""Draw the street and market from North Gate to the south wall."""

import math

from waystation.geometry import Mesh

from .land import EAST, HIGH, SOUTH, WEST
from .lanterns import DEPTH, LAMPS, facing

WALL = {
    "stone": "Stonework", "brick": "Stonework", "limestone": "Stonework",
    "slate": "Slate", "shingle": "Slate", "terracotta": "Slate",
    "glass": "Split", "copper": "Copper", "ember": "Copper", "planks": "Oak", "timber": "Oak",
}
FLOOR = {"cobble": "Cobbles", "limestone": "Stonework", "grass": "Soil",
         "soil": "Soil", "gravel": "Soil", "copper": "Copper"}


def boxes(snapshot):
    """Clip first, then convert the half-open v1 bounds into Unreal cm."""
    for material, x, y, z, end_x, end_y, end_z in snapshot["boxes"]:
        x, z = max(x, WEST), max(z, SOUTH)
        end_x, end_z = min(end_x, EAST), min(end_z, HIGH[2])
        if x < end_x and z < end_z:
            yield snapshot["materials"][material], (-100*end_z, 100*x, 100*y), (-100*z, 100*end_x, 100*end_y)


def paving(mesh, role, lo, hi):
    # Slight bends in the stone courses continue through the full plaza.
    def uv(x, y):
        return x + 7*math.sin(y/145) + 10*math.sin((x+y)/272), y + 9*math.sin((x-y)/167)

    for x in range(lo[0], hi[0], 100):
        for y in range(lo[1], hi[1], 100):
            corners = [(x, y), (x+100, y), (x+100, y+100), (x, y+100)]
            mesh.face(role, [(u, v, 0) for u, v in corners], [uv(u, v) for u, v in corners])


def post(mesh, lo, hi):
    x, y = lo[0]+50, lo[1]+50
    mesh.box(lo, (x+50, y+50, 36), "Stonework", 3)
    mesh.box((x-42, y-42, 34), (x+42, y+42, 47), "Limestone", 2)
    mesh.bar((x, y, 44), (x, y, hi[2]), 46, 46, 1.8)
    for h in (56, 265):
        mesh.box((x-24, y-24, h), (x+24, y+24, h+9), "Iron", .65)
        mesh.bolt((x+24, y, h+4.5), (1, 0, 0), 2.4)


def canopy(mesh, lo, hi):
    x, y, z = lo
    end, right, top = hi
    centre = (y+right)/2
    # Seat each tie on a pair of posts. Carry the ridge on two short
    # uprights and brace both faces of each corner above head height.
    for u, along in ((x+50, 1), (end-50, -1)):
        mesh.bar((u, y+3, z+12), (u, right-3, z+12), 21, 24, 1.3)
        mesh.bar((u, centre, z+20), (u, centre, top-17), 16, 16, 1)
        for v, across in ((y+50, 1), (right-50, -1)):
            mesh.bar((u, v+across*16, z-57), (u, v+across*91, z+9), 13, 14, .9)
            mesh.bar((u+along*16, v, z-57), (u+along*98, v, z+21), 13, 14, .9)
            mesh.bolt((u-along*10.5, v, z+12), (-along, 0, 0), 2.4)
    for v in (y+50, right-50):
        mesh.bar((x+3, v, z+23), (end-3, v, z+23), 18, 19, 1)
    mesh.bar((x+1, centre, top-13), (end-1, centre, top-13), 14, 17, .7)

    ridge = 7  # Half the ridge beam width.
    outer, inner = 50-9, 50+9  # Rail edges from either side of the awning.
    half = right-centre

    def cloth(u, v):
        # The cloth rests on the ridge and eave rails. Sag only in the
        # unsupported spans so the ridge cannot cut through the canvas.
        offset = abs(v-centre)
        distance = min(1., max(0., (offset-ridge)/(half-inner-ridge)))
        sag = (6 + 7*math.sin(math.pi*(u-x)/(end-x))) * math.sin(math.pi*distance)
        return u, v, top - 4 - 63*distance - sag - .16*max(0., offset-half+outer)

    step = 25
    folds = sorted({*range(y, right+1, step), y+outer, y+inner, centre-ridge,
                    centre+ridge, right-inner, right-outer})
    for u in range(x, end, step):
        for v, w in zip(folds, folds[1:]):
            corners = [(u, v), (u+step, v), (u+step, w), (u, w)]
            mesh.face("Canvas", [cloth(i, j) for i, j in corners], [(i, j-centre) for i, j in corners])
        for v in (y, right):
            a, b = cloth(u, v), cloth(u+step, v)
            mesh.face("Canvas", [a, b, (u+step, v, z+6), (u, v, z+6)],
                      [(u, 24), (u+step, 24), (u+step, 0), (u, 0)])


def build(snapshot):
    mesh = Mesh(5322)
    walls = []
    for name, lo, hi in boxes(snapshot):
        if hi[2] == 0:
            paving(mesh, FLOOR[name], lo, hi)
        elif name == "canvas":
            canopy(mesh, lo, hi)
        elif name == "timber" and tuple(b-a for a, b in zip(lo, hi)) == (100, 100, 300):
            post(mesh, lo, hi)
        else:
            if name == "planks":
                lamps = [lamp for lamp in LAMPS if 100*lamp.x == lo[1] and lo[0] < lamp.location[0] < hi[0]
                         and lo[2] < lamp.location[2] < hi[2]]
                if lamps:
                    walls.append((lo, hi, lamps))
                    lo = (lo[0], lo[1]+DEPTH, lo[2])
            mesh.box(lo, hi, WALL[name], 2.7, wear=.37, end_grain=name != "planks")
    # Keep the seeded wear and grain on the rest of the street unchanged.
    if sum(len(group) for _, _, group in walls) != len(LAMPS):
        raise ValueError("Check lantern positions against the inn walls")
    for lo, hi, lamps in walls:
        facing(mesh, lo, hi, lamps)
    return mesh
