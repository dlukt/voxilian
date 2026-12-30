"""Joinery in local centimetres. X across the front, Y into the shelter, Z up."""

import math

from .geometry import UP, Mesh, add, cross, scale

FRONT = (0, -1, 0)
HALF = 500
EAVE = 394
RISE = 268


def checks(mesh, origin, along, across, length, width, count):
    """Thin tapered drying checks on the show face, following the fibres."""
    rng = mesh.rng
    axis = cross(along, across)
    for _ in range(count):
        u, v = rng.uniform(0, length * 0.72), rng.uniform(-0.41, 0.41) * width
        span = length * rng.uniform(0.048, 0.26)
        width_at_split = rng.uniform(0.08, 0.17)
        previous = None
        for t, size in [(0, 0.25), (0.23, 0.7), (0.32, 1), (0.81, 0.56), (1, 0.25)]:
            v += rng.uniform(-0.22, 0.22)
            p = add(add(origin, scale(along, u + t * span)), scale(across, v))
            r = width_at_split * size
            uv = [(r, 0), (0, 0.06), (-r, 0), (0, -0.06)]
            ring = [add(add(p, scale(across, a)), scale(axis, b)) for a, b in uv]
            if previous is None:
                mesh.face("Split", ring[::-1], uv[::-1])
            else:
                for j in range(4):
                    k = (j + 1) % 4
                    mesh.face("Split", [previous[j], previous[k], ring[k], ring[j]],
                              [(0, 0), (0, 1), (span, 1), (span, 0)])
            previous = ring
        mesh.face("Split", ring, uv)


def post(seed):
    m = Mesh(seed)
    m.bar((0, 0, 0), (0, 0, 288), 46, 46, 2.4, wear=0.93)
    for k in (-1, 1):
        m.bolt((0, 23 * k, 238), (0, k, 0))
        m.bolt((23 * k, 0, 257), (k, 0, 0))
        checks(m, (0, 23 * k, 1), UP, (1, 0, 0), 285, 46, 8)
        checks(m, (23 * k, 0, 1), UP, (0, 1, 0), 285, 46, 8)
    return m


def tie():
    m = Mesh(71)
    m.bar((-410, 0, 24), (410, 0, 24), 48, 48, 2.1, wear=0.86)
    for k in (-1, 1):
        for x in (-350, -211, 211, 350):
            m.bolt((x, 24 * k, 24), (0, k, 0), 4.7)
        checks(m, (-405, k * 24, 24), (1, 0, 0), UP, 810, 48, 14)
    return m


def sun_mark():
    """Dark iron sun with a small copper boss on the centre of the gable."""
    m = Mesh(17)
    m.pin((0, 0, 0), FRONT, 6.8, 0.6, "Iron", 24)
    m.pin((0, -0.5, 0), FRONT, 5.55, 1.15, "Copper", 20)
    m.pin((0, -1.6, 0), FRONT, 1.1, 0.6)
    for i in range(8):
        ray = (math.cos(math.tau * i / 8), 0, math.sin(math.tau * i / 8))
        m.bar(scale(ray, 7.7), scale(ray, 15.8 if i % 2 == 0 else 12), 1.3, 1.25, 0.26, "Iron")
    return m


def knee():
    # The pivot is the post face below the tie. Both bevelled ends run into the joint.
    m = Mesh(72)
    m.bar((-7, 0, -7), (123, 0, 123), 26, 24, 1.55, wear=0.8)
    for sign in (-1, 1):
        for u in (24, 95):
            m.pin((u, sign * 13, u), (0, sign, 0), 2.6, 1.65, "EndGrain", 9)
    return m


def runner():
    m = Mesh(73)
    m.bar((0, -495, 20.5), (0, 462, 20.5), 35, 41, 1.9, wear=0.9)
    for y in (-350, 350):
        for sign in (-1, 1):
            m.bolt((sign * 17.5, y, 19), (sign, 0, 0))
    return m


def king():
    m = Mesh(74)
    m.bar((0, 0, 0), (0, 0, 203), 29, 29, 1.3, wear=0.8)
    m.bolt((0, -14.5, 24), FRONT, 3.6)
    checks(m, (0, -14.5, 0), UP, (1, 0, 0), 203, 29, 5)
    return m


def bench_top():
    m = Mesh(87)
    for i in range(4):
        y = 11.6 + i * 23.8
        m.bar((-200, y, 5), (200, y, 5), 23.2, 10, 0.92, wear=0.83)
        for x in (-171, 0, 171):
            m.pin((x, y, 10), UP, 1.18, 0.09, "Iron", 8)
        checks(m, (-195, y, 10), (1, 0, 0), (0, 1, 0), 390, 23, 4)
    return m


def trestle():
    m = Mesh(88)
    m.bar((0, -43, 38), (0, 43, 38), 21, 8, 0.86, wear=0.4)
    m.bar((0, -44, 4), (0, 44, 4), 22, 8, 1.2, wear=0.66)
    for sign in (-1, 1):
        m.bar((0, sign * 32, 6), (0, sign * 26, 36), 17, 15, 0.87, wear=0.8)
        m.bolt((0, sign * 36.5, 21), (0, sign, 0), 2.6)
    m.bar((0, -27, 21), (0, 27, 21), 15, 11, 0.7)
    return m


def floor(seed):
    m = Mesh(seed)
    m.box((-50, -300, -8), (50, 300, -4.5), "Split", 0.1)
    for i in range(5):
        x = i * 20 - 40
        join = m.rng.randint(-159, 159)
        for start, end in [(-300, join - 0.23), (join + 0.23, 300)]:
            m.bar((x, start, -2.5), (x, end, -2.5), 19.55, 5, 0.36, wear=0.7)
            for y in (start + 5, end - 5):
                m.pin((x + 4, y, 0), UP, 0.52, 0.07, "Iron", 8)
    return m


def beam(a, b, width, depth, seed):
    m = Mesh(seed)
    m.bar(a, b, width, depth, 1.2, wear=0.72)
    return m
