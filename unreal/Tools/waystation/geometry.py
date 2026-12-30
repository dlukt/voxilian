"""Centimetre solids for the North Gate kit. No Unreal dependency."""

import math
import random
from itertools import pairwise

UP = (0, 0, 1)


def add(a, b):
    return tuple(x + y for x, y in zip(a, b))


def sub(a, b):
    return tuple(x - y for x, y in zip(a, b))


def scale(a, k):
    return tuple(x * k for x in a)


def cross(a, b):
    x, y, z = a
    u, v, w = b
    return y * w - z * v, z * u - x * w, x * v - y * u


def unit(a):
    return scale(a, 1 / math.hypot(*a))


def basis(a, b):
    length = math.dist(a, b)
    axis = scale(sub(b, a), 1 / length)
    side = unit(cross(UP if abs(axis[2]) < 0.999 else (0, 1, 0), axis))
    return length, axis, side, cross(axis, side)


def normal(points):
    return unit(cross(sub(points[1], points[0]), sub(points[2], points[0])))


# Rectangles inside cut faces of the selected 2 m scan. Avoid drawing a
# second mortar joint across a modelled block. Coordinates in centimetres.
CUTS = [(29, 91, 2), (96, 153, 2), (58, 130, 42), (6, 74, 83),
        (118, 195, 83), (2, 60, 124), (65, 146, 124), (39, 101, 164), (132, 196, 164)]


class Mesh:
    def __init__(self, seed=0):
        self.rng = random.Random(seed)
        self.sections = {}

    def face(self, material, points, uv):
        """Convex ring in outward mathematical order. Reverse for Unreal's winding."""
        if len(points) != len(uv) or len(points) < 3:
            raise ValueError(f"Invalid polygon in {material}")
        vertices, triangles = self.sections.setdefault(material, ([], []))
        n = normal(points)
        start = len(vertices)
        for i, (p, (u, v)) in enumerate(zip(points, uv)):
            vertices.append((p, n, (u / 100, v / 100)))
            if i >= 2:
                triangles.append((start, start + i, start + i - 1))

    def bounds(self, *, exclude=None):
        points = [p for key, (vertices, _) in self.sections.items() if key != exclude for p, _, _ in vertices]
        return tuple(min(c) for c in zip(*points)), tuple(max(c) for c in zip(*points))

    def stone(self, face_uv):
        # Pick an intact face. Preserve world scale wherever it fits.
        us, vs = zip(*face_uv)
        w, h = max(us) - min(us), max(vs) - min(vs)
        start, end, top = self.rng.choice([cut for cut in CUTS if cut[1] - cut[0] >= w] or CUTS)
        su, sv = min(1, (end - start) / max(w, 0.01)), min(1, 34 / max(h, 0.01))
        u = start + self.rng.uniform(0, end - start - su * w)
        v = top + self.rng.uniform(0, 34 - sv * h)
        if self.rng.getrandbits(1):
            u, v, su, sv = u + w * su, v + h * sv, -su, -sv
        return [(u + (x - min(us)) * su, v + (y - min(vs)) * sv) for x, y in face_uv]

    def bar(self, a, b, width, height, bevel, material="Oak", *, wear=0, side_axis=None, end_grain=True):
        """Chamfer both ends and all four long edges. The local U axis follows the timber."""
        length, axis, side, up = basis(a, b)
        if side_axis:
            side = unit(side_axis)
            up = unit(cross(axis, side))
        half, rise = width / 2, height / 2
        if not 0 < bevel < min(half, rise, length / 2):
            raise ValueError(f"Bevel does not fit {a}, {b}, {width}, {height}, {bevel}")
        offset = self.rng.uniform(0, 120), self.rng.uniform(0, 120)
        inset = bevel * 0.63
        # A limestone block uses one intact crop per face.
        steps = max(1, math.ceil(length / 55)) if wear and material == "Oak" else 1
        cuts = [0] + [inset + (length - 2 * inset) * i / steps for i in range(steps + 1)] + [length]
        rings = []
        for i, along in enumerate(cuts):
            tip = i == 0 or i == len(cuts) - 1
            r = inset if tip else 0
            w, h = half - r, rise - r
            r = bevel * (0.32 if tip else 1)
            radii = [min(min(w, h) * 0.85, r * (1 + self.rng.uniform(-0.4, 1.1) * wear))
                     for _ in range(4)]
            d, e, f, g = radii
            corners = [(-w + d, -h), (w - e, -h), (w, -h + e), (w, h - f),
                       (w - f, h), (-w + g, h), (-w, h - g), (-w, -h + d)]
            centre = add(a, scale(axis, along))
            ring = [add(add(centre, scale(side, u)), scale(up, v)) for u, v in corners]
            rings.append(ring)
            if tip:
                cap = "EndGrain" if material == "Oak" and end_grain else material
                tex = self.stone(corners) if material == "Limestone" else corners
                direction = 1 if i else -1
                self.face(cap, ring[::direction], tex[::direction])

        bands = [2 * (half - bevel), bevel * math.sqrt(2),
                 2 * (rise - bevel), bevel * math.sqrt(2)] * 2
        for i, (start, end) in enumerate(pairwise(rings)):
            u0, u1 = cuts[i] + offset[0], cuts[i + 1] + offset[0]
            v = offset[1]
            for j in range(8):
                k = (j + 1) % 8
                width = bands[j]
                uv = [(u0, v), (u0, v + width), (u1, v + width), (u1, v)]
                if material == "Limestone":
                    uv = self.stone(uv)
                self.face(material, [start[j], start[k], end[k], end[j]], uv)
                v += width

    def box(self, lo, hi, material, bevel, *, wear=0, end_grain=True):
        x, y, z = lo
        w, d, h = sub(hi, lo)
        self.bar((x, y + d / 2, z + h / 2), (x + w, y + d / 2, z + h / 2),
                 d, h, bevel, material, wear=wear, end_grain=end_grain)

    def pin(self, centre, axis, radius, length, material="Iron", sides=12):
        """Turned washer or peg, with a small chamfer on the exposed end."""
        axis = unit(axis)
        _, _, u, v = basis(centre, add(centre, axis))
        points = [(math.cos(i * math.tau / sides), math.sin(i * math.tau / sides)) for i in range(sides)]
        previous = None
        for t, r in [(-0.5, radius), (length * 0.63, radius), (length, radius * 0.80)]:
            tex = [(x * r, y * r) for x, y in points]
            p = add(centre, scale(axis, t))
            ring = [add(add(p, scale(u, x)), scale(v, y)) for x, y in tex]
            if previous is None:
                self.face(material, ring[::-1], tex[::-1])
            else:
                for i in range(sides):
                    j = (i + 1) % sides
                    self.face(material, [previous[i], previous[j], ring[j], ring[i]],
                              [(0, 0), (r, 0), (r, length), (0, length)])
            previous = ring
        self.face(material, ring, tex)

    def bolt(self, p, axis, radius=4.2):
        self.pin(p, axis, radius, 0.65, sides=18)
        self.pin(add(p, scale(axis, 0.62)), axis, radius * 0.59, 1.8, sides=8)
