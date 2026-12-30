"""North Gate relief in world metres. +X east, +Z south. No game height change."""

import math
from functools import cached_property

from waystation.geometry import Mesh, unit

WEST, EAST, NORTH, SOUTH = -50, 50, -96, -19
GATE = (-3, 3, -24, SOUTH)
LOW = (WEST, -1, NORTH)
# Continue the street beyond the reference square to the far edge of the
# south gate. Stopping at Z = 4 cuts a market stall and the temple in two.
HIGH = (EAST, 15, 24)
COURT = (0, 14, -36, -26)
CLEARING = (1, 6, -58, -48)
ROADS = ((-5, 0, -84, -24), (-50, 0, -84, -79), (40, 44, -74, SOUTH), (44, 50, -73, -69),
         (-5, -3, -24, -20), GATE)


def inside(rect, x, z, margin=0):
    a, b, c, d = rect
    return a-margin <= x < b+margin and c-margin <= z < d+margin


def clear(x, z, margin=0):
    return inside(COURT, x, z, margin) or any(inside(r, x, z, margin) for r in ROADS)


def smooth(t):
    t = min(1., max(0., t))
    return t*t*(3-2*t)


def wheel(x, z, trig=math.sin):
    """Also sampled by the external material mask baker."""
    middle = -2.52 + .26*trig(z*.21) + .088*trig(.77*z + .4)
    return abs(abs(x-middle) - (.785 + .043*trig(z*.67)))


class Relief:
    def __init__(self, draft):
        # Same centre and squared falloff as AtlasRelief::Heights.
        self.pins = [(p["position"][0]+.5, p["position"][2]+.5, p["rise"], p["radius"]**2)
                     for p in draft["pins"] if p.get("radius") and p.get("rise")]

    def hill(self, x, z, *, extent=False):
        elevation = sum((abs(rise) if extent else rise) * max(0., 1-((x-a)**2+(z-b)**2)/r2)**2
                        for a, b, rise, r2 in self.pins)
        # Match the surrounding flat greybox and the existing roads at both rims.
        edge = min(x-WEST, EAST-x, z-NORTH, SOUTH-z)
        track = min(max(a-x, x-b, c-z, z-d) for a, b, c, d in ROADS)
        return elevation * smooth(edge/6) * smooth(track/3)

    @cached_property
    def slopes(self):
        # v1 cannot follow a hill. A hollow cancelling a slope can leave
        # isolated open cells, so use the extent of both for the rock line.
        return frozenset((x, z) for x in range(WEST, EAST) for z in range(NORTH, SOUTH)
                         if self.hill(x+.5, z+.5, extent=True) > .10)

    def height(self, x, z):
        h = self.hill(x, z)
        edge = min(x-WEST, EAST-x, z-NORTH, SOUTH-z)
        apron = max(-x, x-14, -36-z, z+26)
        gate = max(-x, x-1, -36-z)
        weight = smooth(min(edge, apron, gate, max(-3-x, x-3, -24-z))/.82)
        # The wheel marks stop short of the stone and fade before the fork.
        rut = .023*smooth((z+82)/3) * math.exp(-(wheel(x, z)/.16)**2) if -5 < x < 0 else 0
        rough = .015*math.sin(1.63*x+.26*z)*math.sin(z*1.35) + .009*math.cos(z*.91-x*3.4)
        if h > .2:
            rough += smooth((h-.2)/1.8)*(.24*math.sin(1.08*x+.31*z)*math.cos(.85*z-.11*x)
                                        + .31*math.sin(.63*x-.64*z) + .08*math.cos(x*3+z*.7))
        # A continuous bed 2 cm below the stone. Sliding the pad by a
        # metre leaves no hole and never requires reauthoring this mesh.
        a, b, c, d = CLEARING
        blend = smooth(max(a-x, x-b, c-z, z-d)/.82)
        return h + blend*weight*(rough-rut) - .02*(1-blend)

    def surface(self):
        # A continuous grid with closer samples across the ruts. Omit the
        # precise rectangle covered by the four paving strips and the shelter.
        xs = [i/2 for i in range(-100, -12)] + [i/10 for i in range(-60, 10)] + [i/2 for i in range(2, 101)]
        zs = [i/4 for i in range(4*NORTH, 4*SOUTH+1)]
        vertices, faces, indices = [], [], {}

        def index(i, j):
            key = i, j
            if key not in indices:
                x, z = xs[i], zs[j]
                dx = (self.height(x+.05, z) - self.height(x-.05, z)) * 10
                dz = (self.height(x, z+.05) - self.height(x, z-.05)) * 10
                point = (-z*100, x*100, self.height(x, z)*100)
                indices[key] = len(vertices)
                vertices.append((point, unit((dz, -dx, 1)), (x, z+40)))
            return indices[key]

        for j, z in enumerate(zs[:-1]):
            for i, x in enumerate(xs[:-1]):
                if inside(COURT, x, z) or inside(GATE, x, z):
                    continue
                a, b = index(i, j), index(i+1, j)
                c, d = index(i, j+1), index(i+1, j+1)
                faces.extend(((a, c, b), (b, c, d)))
        part = Mesh()
        part.sections["Ground"] = vertices, faces
        return part
