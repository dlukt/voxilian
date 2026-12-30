"""Coursed wall, return blocks and stepped limestone footings."""

import math

from .geometry import Mesh


def moss(m, x, y, z, width, depth, height):
    # The clump sits across the damp joint. Break the contour and keep UVs
    # attached to the surface as the top curls up against the stone.
    previous, prev_uv = None, []
    count = 10
    for level, radius in [(-0.25, 0.65), (0.32, 1), (0.85, 0.53)]:
        ring, uv = [], []
        for i in range(count):
            angle = i * math.tau / count
            r = radius * m.rng.uniform(0.94, 1.06)
            u, v = width * r * math.cos(angle), depth * r * math.sin(angle)
            ring.append((x + u, y + v, z + height * (level + m.rng.uniform(-0.1, 0.1))))
            uv.append((x + u, y + v))
        for i in range(count):
            j = (i + 1) % count
            if previous is None:
                m.face("Moss", [ring[j], ring[i], (x, y, z - 0.32 * height)], [uv[j], uv[i], (x, y)])
            else:
                m.face("Moss", [previous[i], previous[j], ring[j]], [prev_uv[i], prev_uv[j], uv[j]])
                m.face("Moss", [previous[i], ring[j], ring[i]], [prev_uv[i], uv[j], uv[i]])
        previous, prev_uv = ring, uv
    for i in range(count):
        j = (i + 1) % count
        m.face("Moss", [ring[i], ring[j], (x, y, z + height)], [uv[i], uv[j], (x, y)])


def footing(seed):
    m = Mesh(seed)
    # Centre pivot on the ground. The bottom course fills the blocked square.
    for half, bottom, top, radius in [(50, -4, 22, 3.8), (46, 21, 29, 1.9),
                                      (41, 28, 46, 2.4), (37, 45, 54, 2.1), (32, 53, 62, 1.5)]:
        m.box((-half, -half, bottom), (half, half, top), "Limestone", radius, wear=0.85)
    for sign, start, end in [(-1, -32, -13), (1, 9, 22)]:
        for i in range(14):
            x = m.rng.uniform(start, end)
            y = m.rng.uniform(-47.5, -45)
            moss(m, x, y, 21.9, m.rng.uniform(1, 4.2), m.rng.uniform(1.6, 3.4), m.rng.uniform(1, 5))
            if i % 2:
                moss(m, sign * m.rng.uniform(44, 47), x, 21.9, 2.8, m.rng.uniform(1.1, 4), 2.7)
            if i % 4:
                moss(m, x, m.rng.uniform(-51, -49), -0.5, m.rng.uniform(1.2, 4.7), 2.9, m.rng.uniform(2, 6))
    return m


def wall(width, height, seed, *, lintel=False, sill=False):
    """The back wall uses two 2 m jambs, a 4 m sill and a 4 m head."""
    m = Mesh(seed)
    half = width / 2
    # Recess the core at the two exposed faces of the window opening.
    bottom, top = (2 if lintel else 0), (height - 2 if sill else height)
    m.box((-half + 2, 2.8, bottom), (half - 2, 97.2, top), "Mortar", 0.45)
    if not lintel:
        m.box((-half, 0.9, -14), (half, 99.1, 0.9), "Mortar", 0.9)
    else:
        # A pair of continuous beams carries the stonework across the opening.
        for y in (25, 75):
            m.bar((-half, y, 16.7), (half, y, 16.7), 49.5, 33.4, 1.0, wear=0.4)
    # Model both leaves. A vertical joint never runs through the whole wall.
    rows = round(height / 100) * 3
    for side in (-1, 1):
        for row in range(int(lintel), rows):
            cuts = [-half]
            offset = m.rng.uniform(22, 40) if row % 2 else m.rng.uniform(47, 68)
            while width - offset > 29:
                cuts.append(offset - half)
                offset += m.rng.uniform(44, 75)
            cuts.append(half)
            z0, z1 = row * height / rows, (row + 1) * height / rows
            for i in range(1, len(cuts)):
                x0, x1 = cuts[i - 1] + 0.33, cuts[i] - 0.33
                setback = m.rng.uniform(0.04, 1.28)
                front, back = (setback, 49.78) if side < 0 else (50.22, 100 - setback)
                surface = z1 if sill and row == rows - 1 else z1 - 0.31
                m.box((x0, front, z0 + 0.31), (x1, back, surface), "Limestone",
                      m.rng.uniform(0.62, 1.40), wear=0.88)
    return m


def threshold(seed):
    m = Mesh(seed)
    m.box((-50, -50, -14), (50, 50, -1.6), "Mortar", 0.3)
    for i in range(2):
        x = m.rng.uniform(-12, 12)
        y = -50 + i * 50
        for a, b in [(-50, x), (x, 50)]:
            m.box((a + 0.36, y + 0.35, -7), (b - 0.36, y + 49.65, 0), "Limestone",
                  m.rng.uniform(0.5, 1.2), wear=0.78)
    return m
