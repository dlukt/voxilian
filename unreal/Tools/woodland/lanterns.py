"""Recessed lights on the east wall of each Saltwind inn."""

import math
from typing import NamedTuple


class Lantern(NamedTuple):
    x: int
    z: float
    height: float
    lumens: int
    radius: int  # centimetres

    @property
    def location(self):
        # Put the light just outside the reveal, facing west. The glass,
        # ironwork and copper hood stay entirely inside the timber wall.
        return -100*self.z, 100*self.x-9, 100*self.height


LAMPS = (
    Lantern(17, -13.1, 1.90, 66, 630), Lantern(17, -7.8, 1.90, 66, 630),
    Lantern(17, 8.3, 1.90, 66, 630), Lantern(17, 12.9, 1.90, 66, 630),
    Lantern(-13, -14.4, 1.42, 38, 490), Lantern(-13, 14.4, 1.42, 38, 490),
)
DEPTH = 32
HALF_WIDTH, HALF_HEIGHT = 28, 39


def fitting(mesh, u, v, h):
    """Local axes run across the opening, into the wall and up."""
    def p(x, depth, z):
        return u+x, v+depth, h+z

    # A lined recess, with the lamp standing on a projecting stone sill.
    mesh.box(p(-28, 30, -39), p(28, 32, 39), "Iron", .4)
    mesh.box(p(-28, .4, -39), p(28, 30, -33), "Limestone", .8)
    for side in (-1, 1):
        x = side*26
        mesh.box(p(x-2, .5, -33), p(x+2, 30, 39), "Iron", .45)
        for z in (-26, 30):
            mesh.pin(p(x, .5, z), (0, -1, 0), 1.15, .37, "Copper")

    # Chamfered reservoir, iron rails, three panes and a diamond guard.
    mesh.box(p(-15, 5, -33), p(15, 26, -22), "Copper", 1.5)
    for z in (-23, 19):
        mesh.box(p(-18, 2, z), p(18, 29, z+4), "Iron", .65)
    profile = [(-17, 23), (-13, 5), (13, 5), (17, 23)]
    for x, depth in profile:
        mesh.bar(p(x, depth, -20), p(x, depth, 20), 2.1, 2.1, .32, "Iron")
    for (x, a), (y, b) in zip(profile, profile[1:]):
        mesh.face("LanternGlass", [p(x, a, -19), p(y, b, -19), p(y, b, 19), p(x, a, 19)],
                  [(0, 0), (100, 0), (100, 100), (0, 100)])
    for side in (-1, 1):
        for end in (-1, 1):
            mesh.bar(p(13*side, 4, 0), p(0, 4, 19*end), .95, .95, .14, "Iron")

    # Fold copper over the frame, leaving a short flue at the crown.
    def ring(w, d, z):
        return [p(-w, 15-d, z), p(w, 15-d, z), p(w, 15+d, z), p(-w, 15+d, z)]

    rim, neck = ring(19, 13, 23), ring(9, 6, 31)
    for i in range(4):
        mesh.face("Copper", [rim[i-1], rim[i], neck[i], neck[i-1]],
                  [(0, 0), (38, 0), (28, 12), (10, 12)])
    mesh.box(p(-9, 9, 30), p(9, 21, 36), "Iron", .8)
    mesh.box(p(-11, 8, 35), p(11, 22, 37), "Copper", .5)


def facing(mesh, lo, hi, lamps):
    """Lay oak courses around the openings in front of a continuous backing."""
    start, wall, floor = lo
    end, _, top = hi
    height = lamps[0].location[2]
    bottom, lintel = height-HALF_HEIGHT, height+HALF_HEIGHT

    def boards(a, b, low, high):
        rows = math.ceil((high-low)/26)
        step = (high-low)/rows
        for i in range(rows):
            mesh.box((a, wall, low+step*i), (b, wall+DEPTH, low+step*(i+1)), "Oak", .55, wear=.28)

    boards(start, end, floor, bottom)
    boards(start, end, lintel, top)
    for lamp in sorted(lamps, key=lambda item: item.location[0]):
        u, _, h = lamp.location
        if h != height or u-HALF_WIDTH <= start or u+HALF_WIDTH >= end:
            raise ValueError(f"Lantern does not fit the wall at {lo}")
        boards(start, u-HALF_WIDTH, bottom, lintel)
        fitting(mesh, u, wall, h)
        start = u+HALF_WIDTH
    boards(start, end, bottom, lintel)
