"""Slates, deck and bent copper cap. Pivots sit on the nominal roof slope."""

import math
from itertools import pairwise

from .frame import HALF, RISE
from .geometry import Mesh

SLOPE = RISE / HALF
PITCH = math.hypot(1, SLOPE)
ROWS = 42
RUN = HALF / ROWS

# Course boundaries and vertical joints from the 150 cm Grey Roof Tiles 02 scan.
EDGES = [0.9, 14.6, 28.3, 41.5, 55.5, 69.1, 82.5, 95.9, 109.4, 123.3, 137.1, 150.9]
JOINTS = [
    [9, 25, 42, 58, 78, 94, 110, 126, 143],
    [2, 18, 34, 51, 67, 86, 102, 119, 135],
    [11, 27, 43, 60, 79, 95, 112, 128, 144],
    [13, 29, 44, 64, 81, 97, 114, 130, 146],
    [2, 18, 34, 51, 67, 87, 103, 119, 136],
    [11, 27, 43, 60, 79, 95, 112, 128, 144],
    [3, 19, 35, 51, 67, 86, 103, 119, 136],
    [11, 27, 43, 59, 79, 95, 112, 128, 144],
    [1, 18, 34, 50, 67, 86, 102, 119, 135],
    [10, 26, 42, 58, 78, 94, 110, 127, 144],
    [3, 19, 35, 51, 67, 86, 103, 119, 136],
]


def slate(m, row, left, right, u, v):
    rng = m.rng
    edge = row * RUN + rng.uniform(-1.04, 0.92)
    back = (row + 1) * RUN + 2.4
    a, b = left + rng.uniform(0.2, 1.65), right - rng.uniform(0.2, 1.65)
    polygon = [(edge, a), (edge + rng.uniform(0.4, 2.2), left),
               (back, left), (back, right), (edge + rng.uniform(0.4, 2.2), right), (edge, b)]
    # Let the head disappear under the next row. V increases downhill.
    rise = rng.uniform(-0.2, 0.4)
    tilt = rng.uniform(-0.035, 0.035)
    thickness = rng.uniform(0.78, 1.25)
    upper = [(x, y, x * SLOPE + rise + tilt * (y - (left + right) / 2)
              - 1.38 * (x - edge) / RUN) for x, y in polygon]
    lower = [(x, y, z - thickness) for x, y, z in upper]
    uv = [(u + y - left, v - (x - edge) * PITCH) for x, y in polygon]
    m.face("Slate", upper, uv)
    m.face("Slate", lower[::-1], uv[::-1])
    for i, p in enumerate(upper):
        j = (i + 1) % len(upper)
        end = u + math.dist(p, upper[j])
        m.face("Slate", [p, lower[i], lower[j], upper[j]],
               [(u, v), (u, v + thickness), (end, v + thickness), (end, v)])


def courses(index):
    m = Mesh(120 + index)
    for row in range(ROWS // 3):
        course = (9 - row - index * (ROWS // 3)) % len(JOINTS)
        shift = 0.06 + m.rng.uniform(-1.0, 1.0)
        cuts = [-500]
        for tile in range(-4, 5):
            for joint in JOINTS[course]:
                y = joint + 150 * tile - shift
                if -495 < y < 495:
                    cuts.append(y)
        cuts.append(500)
        for left, right in pairwise(cuts):
            slate(m, row, left + 0.085, right - 0.085, (left + shift) % 150, EDGES[course + 1])
    return m


def deck(boards=24):
    m = Mesh(130)
    for i in range(boards):
        x = HALF * (i + 0.5) / 24
        z = x * SLOPE - 5.2
        m.bar((x, -497, z), (x, 497, z), HALF * PITCH / 24 - 0.15, 4.7, 0.41,
              wear=0.36, side_axis=(-1, 0, -SLOPE))
    return m


def rafter(run=HALF):
    m = Mesh(131)
    m.bar((0, 0, -22), (run, 0, run*SLOPE - 22), 16, 26, 1.02, wear=0.84)
    m.pin((25, -8, 25 * SLOPE - 22), (0, -1, 0), 2, 0.7)
    return m


def rake(run=HALF):
    m = Mesh(132)
    m.bar((-3, 0, -11), (run + 2, 0, (run+2)*SLOPE - 11), 12, 24, 1.1, wear=0.81)
    for x in [a for a in (20, 145, 280, 415) if a < run-20] + [run-20]:
        for s in (-1, 1):
            m.pin((x, s * 6, x * SLOPE - 11), (0, s, 0), 1.25, 0.45, sides=8)
    return m


def fold(lift):
    profile = [(-27, -16), (-26, -11), (-11, -2.96), (-8, 2), (-4, 5.3),
               (0, 6), (4, 5.3), (8, 2), (11, -2.96), (26, -11), (27, -16)]
    return [(x * (1 + lift * 0.005), z + lift) for x, z in profile]


def cap(m, start, end, lift, offset):
    # A thin sheet with rolled lips and a raised central bend. Keep UV length
    # along the fold, including both returns, instead of projecting from above.
    profile = fold(lift)
    thickness = 1.38 if not lift else lift + 0.45
    v = offset
    for (x, z), (a, h) in pairwise(profile):
        top = [(x, start, z), (a, start, h), (a, end, h), (x, end, z)]
        low = [(s, y, t - thickness) for s, y, t in top]
        w = v + math.hypot(a - x, h - z)
        uv = [(start, v), (start, w), (end, w), (end, v)]
        m.face("Copper", top, uv)
        m.face("Copper", low[::-1], uv[::-1])
        for i, j in [(0, 1), (2, 3)]:
            m.face("Copper", [low[i], low[j], top[j], top[i]],
                   [(0, v), (0, w), (thickness, w), (thickness, v)])
        v = w
    for (x, z), side in [(profile[0], 1), (profile[-1], -1)]:
        rim = [(x, start, z), (x, end, z), (x, end, z - thickness), (x, start, z - thickness)]
        m.face("Copper", rim[::side], [(start, 0), (end, 0), (end, thickness), (start, thickness)][::side])


def ridge(seed):
    m = Mesh(seed)
    cap(m, 0, 200, 0, m.rng.uniform(0, 60))
    for i in range(4):
        cap(m, 50 * i + 0.13, 50 * i + 1.63, 1.3, i * 17)
    return m


def finial():
    """Fold the copper down over the open end between the two verges."""
    m = Mesh(148)
    cap(m, -8, 2.7, 1.9, 0)
    outline = [*fold(1.0), (26, -20), (0, -30), (-26, -20)]
    centre = (0, -13)
    for (x, z), (u, v) in pairwise([*outline, outline[0]]):
        a, b = (x, -7.9, z), (u, -7.9, v)
        c, d = (x, -6.9, z), (u, -6.9, v)
        m.face("Copper", [b, a, (0, -7.9, -13)], [(u, v), (x, z), centre])
        m.face("Copper", [c, d, (0, -6.9, -13)], [(x, z), (u, v), centre])
        length = math.hypot(u - x, v - z)
        m.face("Copper", [a, b, d, c], [(0, 0), (length, 0), (length, 1), (0, 1)])
    for x in (-17, 0, 17):
        m.pin((x, -7.9, -16), (0, -1, 0), 1.2, 0.56)
    return m


def gable():
    # Oak infill above the rear masonry. Seat the tops against the deck.
    m = Mesh(133)
    for i in range(40):
        x = -390 + 20 * i
        height = RISE - SLOPE * abs(x) - 13
        m.bar((x, 0, 0), (x, 0, height), 19.8, 8, 0.5, wear=0.62)
    return m
