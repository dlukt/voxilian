"""Centimetre tree skeletons for the gate. Keep a separate stream per species."""

import math
from math import cos, sin, tau

from waystation.geometry import UP, Mesh, add, cross, scale, sub, unit

# Source atlas rectangles (left, top, right, base), with the stem pointing down.
LEAVES = (.513, .023, .849, .611)
NEEDLES = ((.179, .041, .443, .317), (.648, .032, .951, .368),
           (.299, .398, .635, .779), (.644, .441, .943, .829))


def direction(angle, rise):
    return unit((cos(angle), sin(angle), rise))


def limb(tree, path, radii, sides):
    """Sweep tapering rings along the branch, carrying the seam around bends."""
    vertices, faces = tree.sections.setdefault("Bark", ([], []))
    start = len(vertices)
    side = (1, 0, 0) if abs(unit(sub(path[1], path[0]))[0]) < .9 else (0, 1, 0)
    distance = 0
    repeats = max(1, round(tau * radii[0] / 100))
    for j, (p, r) in enumerate(zip(path, radii, strict=True)):
        if j:
            distance += math.dist(p, path[j-1])
        axis = unit(sub(path[min(len(path)-1, j + 1)], path[max(j-1, 0)]))
        across = unit(cross(axis, side))
        side = cross(across, axis)
        for i in range(sides+1):
            a = tau * i / sides
            radial = add(scale(side, cos(a)), scale(across, sin(a)))
            width = r * (1 + .071 * sin(5*a + .23*j) + .038 * sin(3*a - .4*j))
            vertices.append((add(p, scale(radial, width)), radial, (i/sides * repeats, -distance/200)))
            if i < sides and j > 0:
                t = start + (j-1) * (sides+1) + i
                faces.extend(((t, t+sides+1, t+1), (t+1, t+sides+1, t+sides+2)))


def spray(tree, role, p, axis, length, roll, rect):
    """Two bent panels share a vein. Pitch each pair separately for a full crown."""
    left, top, right, base = rect
    h = length * (right-left) / (base-top) / 2
    tangent = unit(cross(UP if abs(axis[2]) < .96 else (0, 1, 0), axis))
    wing = add(scale(tangent, cos(roll)), scale(cross(axis, tangent), sin(roll)))
    normal = cross(axis, wing)
    vertices, indices = tree.sections.setdefault(role, ([], []))
    start = len(vertices)
    for k in (-1, 0, 1):
        offset = add(scale(wing, h*k), scale(normal, abs(k)*h*.29))
        n = unit(sub(normal, scale(wing, k*.28)))
        u = left + (k+1)/2 * (right-left)
        vertices.append((add(p, offset), n, (u, base)))
        vertices.append((add(add(p, offset), scale(axis, length)), n, (u, top)))
    for i in (start, start+2):
        indices.extend(((i, i+2, i+1), (i+2, i+3, i+1)))


def roots(tree, radius):
    rnd = tree.rng.uniform
    for i in range(7):
        a = i*tau/7 + rnd(-.35, .35)
        side = direction(a, 0)
        limb(tree, [(0, 0, radius*1.6), add(scale(side, radius*.8), (0, 0, radius*.42)),
                    scale(direction(a + rnd(-.18, .18), -.13), radius*2.15)],
             [radius*.36, radius*.5, radius*.12], 9)


def broadleaf(seed, height, spread, radius, arms, canopy):
    tree = Mesh(seed)
    rnd = tree.rng.uniform
    roots(tree, radius)
    base = [(0, 0, -radius*.65), (0, 0, 0)]
    bend = rnd(0, tau)
    for i in range(1, 14):
        t = i/13
        lean = scale(direction(bend + sin(t*9)*.39, 0), t*.145*height)
        base.append(add(lean, (sin(t*12)*radius*.32, 0, height*t)))
    limb(tree, base, [radius*1.45, radius*1.32] + [radius*(1-(i/13)**1.15)*.96+1 for i in range(1, 14)], 17)
    for i in range(arms):
        t = i/arms
        az = i*2.39996 + rnd(-.31, .31)
        joint = round(13 * (canopy + (.93-canopy)*t)) + 1
        stem = base[joint]
        start_width = max(radius * .15, radius * (.61 - t*.43))
        reach = spread*rnd(.72, 1.14)*math.sqrt(1-t*t)
        rise = min(height*.45, height-stem[2]+height*.065) * rnd(.61, 1.07)
        limb_path = [stem]
        turn = rnd(-.7, .7)
        for j in range(1, 7):
            u = j/6
            lift = rise*(.78*u + .22*u*u + .08*sin(tau*u))
            limb_path.append(add(stem, add(scale(direction(az + turn*u + rnd(-.085, .085), 0), reach*u),
                                            (0, 0, lift))))
        limb(tree, limb_path, [start_width*k for k in (1, .9, .8, .64, .48, .24, .06)], 9)
        for k in range(9 if radius > 15 else 6):
            pos = limb_path[2 + k//2]
            angle = az + turn + (-1)**k * rnd(.6, 1.6)
            tip = pos
            fan = [pos]
            for j in range(4):
                tip = add(tip, scale(direction(angle + rnd(-.36, .36), rnd(-.24, 1.5)), spread*rnd(.066, .15)))
                fan.append(tip)
            limb(tree, fan, [start_width*f for f in (.35, .29, .17, .095, .03)], 6)
            for j in (1, 2, 3, 4):
                stem_angle = angle + (-1)**j*rnd(.73, 1.65)
                twig = scale(direction(stem_angle, rnd(-.67, 1.04)), spread*rnd(.12, .29))
                end = add(fan[j], twig)
                limb(tree, [fan[j], end], [max(.5, start_width*.067), .24], 4)
                for q in range(12 if radius > 15 else 8):
                    root = add(fan[j], scale(twig, q/12))
                    axis = direction(stem_angle + (-1)**q*rnd(.23, 1.9), rnd(-1.1, 1.2))
                    spray(tree, "Broadleaf", root, axis, rnd(28, 57), rnd(-1.25, 1.25), LEAVES)
    return tree


def fir(seed, height, reach):
    tree = Mesh(seed)
    rnd = tree.rng.uniform
    roots(tree, 34)
    base = [(0, 0, -30)] + [(6*sin(t*.71), 19*sin(t*.29), height*t/36) for t in range(37)]
    limb(tree, base, [56, 49]+[35*(1-i/37)**.85 for i in range(1, 37)], 14)
    for i in range(106):
        t = i/106
        az = i*2.39996 + rnd(-.18, .18)
        length = reach*rnd(.68, 1.24)*(1-.91*t**1.45)
        stem = base[1 + round((.234+.755*t)*36)]
        drape = rnd(-.44, .14) + t*.34
        arm = [add(stem, scale(direction(az, drape + .24*(j/7)**3), length*j/7)) for j in range(8)]
        limb(tree, arm, [(4.8-3.1*t)*(1-j/7.5) for j in range(8)], 6)
        for j in range(2, 8):
            for side in (-1, 1):
                a = az + side*rnd(.51, 1.3)*(1-j/12)
                twig = scale(direction(a, drape+rnd(-.42, .16)), length*(.61-j*.055))
                limb(tree, [arm[j], add(arm[j], twig)], [1.32, .21], 4)
                for q in range(7):
                    origin = add(arm[j], scale(twig, q/7))
                    axis = direction(a + (-1)**q*rnd(.3, 1.28), drape + rnd(-.66, .21))
                    spray(tree, "Fir", origin, axis, rnd(36, 76), rnd(-.77, .77), NEEDLES[q%4])
    return tree


def specimens():
    yield "Oak", broadleaf(27, 1050, 401, 38, 13, .22)
    yield "Beech", broadleaf(64, 1310, 458, 42, 15, .31)
    yield "Sapling", broadleaf(190, 363, 142, 11, 9, .11)
    yield "Hazel", broadleaf(4, 176, 113, 7, 7, .06)
    yield "Fir", fir(13, 1580, 277)
    yield "Spruce", fir(9, 1240, 305)
