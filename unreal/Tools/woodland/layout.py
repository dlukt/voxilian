"""Plant the approved trunks and stone edges. Small plants never drive collision."""

import math
import random
from collections import defaultdict
from typing import NamedTuple

from .land import CLEARING, COURT, EAST, GATE, NORTH, SOUTH, WEST, clear, inside
from .library import MODELS

SEED = 45171
KINDS = {2: "Sapling", 3: "Oak", 4: "Beech", 5: "Fir"}
TREES = {*KINDS.values(), "Spruce"}
BOUNDS = (WEST, EAST, NORTH, SOUTH)
RIM = ((0, 1), (0, -1), (-1, 0), (1, 0))
# Select high crowns beside the eaves. Keep each trunk on its draft cell.
REST_TREES = {
    (7, -55): ("Oak", .9, 205, 1.15),
    (2, -47): ("Oak", .94, 295, 1.33),
    (3, -60): ("Beech", 1., 210, 1.16),
}


class Pose(NamedTuple):
    x: float
    z: float
    height: float
    yaw: float
    width: float
    depth: float
    tall: float
    pitch: float = 0.
    roll: float = 0.

    def rounded(self):
        # ISMs store transforms as floats relative to the anchor. Round
        # before baking, then use the same precision when reading them back.
        def angle(value):
            return (round(value*1000) + 180000) % 360000 / 1000 - 180

        # UE can return either sign of zero when converting back from cm.
        return Pose(*(round(t, 4) or 0. for t in self[:3]), angle(self.yaw),
                    *(round(t, 5) for t in self[4:7]), angle(self.pitch), angle(self.roll))

    @property
    def cell(self):
        return math.floor(self.x), math.floor(self.z)

    @property
    def location(self):
        return (-100*self.z, 100*self.x, 100*self.height)


def ground_truth(snapshot):
    """Read the actual v1 boxes, including trees inherited from the classic world."""
    trunks, stone = {}, set()
    for material, x, y, z, end_x, end_y, end_z in snapshot["boxes"]:
        if y != 0:
            continue
        for i in range(max(x, WEST), min(end_x, EAST)):
            for j in range(max(z, NORTH), min(end_z, GATE[2])):
                if inside(COURT, i, j) or inside(CLEARING, i, j):
                    continue
                key = snapshot["materials"][material]
                if key == "timber" and end_y in KINDS:
                    trunks[i, j] = end_y
                elif key == "stone":
                    stone.add((i, j))
                else:
                    raise ValueError(f"No visual counterpart for {key} at {(i, j)}")
    return trunks, stone


def forest(relief, snapshot, blocked, seed=SEED):
    trunks, stone = ground_truth(snapshot)
    slopes = relief.slopes
    if not trunks or stone != slopes.difference(trunks):
        raise ValueError("Check the draft footprint against the relief")
    groups = defaultdict(list)
    groups["Ground"].append(Pose(0, 0, 0, 0, 1, 1, 1))
    groups["GateEdge"].append(Pose(0, 0, 0, 0, 1, 1, 1))

    def put(name, x, z, width, yaw, *, depth=None, tall=None, delta=0):
        # Cull after drawing the candidate to leave the rest of the
        # forest's seed sequence intact. Never omit a collision trunk.
        if name not in TREES and inside(CLEARING, x, z, 1.65 if name == "Hazel" else .62):
            return
        height = relief.height(x, z) + delta
        pose = Pose(x, z, height, yaw, width, depth or width, tall or width).rounded()
        if pose.cell in blocked:
            if name in TREES:
                raise ValueError(f"Move the draft trunk out of the protected cell {pose.cell}")
            return
        groups[name].append(pose)

    def model(rng, name):
        return name + str(rng.choice(MODELS[name]))

    rng = random.Random(seed)
    offsets = random.Random(seed+7)
    for (i, j), n in sorted(trunks.items()):
        role = "Spruce" if n == 5 and rng.random() < .5 else KINDS[n]
        variant = role, rng.uniform(.86, 1.18), rng.uniform(-180, 180), rng.uniform(.85, 1.21)
        role, width, yaw, tall = REST_TREES.get((i, j), variant)
        # A roll may vary the root inside its one-metre obstacle. Preserve
        # the three high crowns fitted to the copper roof.
        x, z = i+.5, j+.5
        if (i, j) not in REST_TREES:
            x += offsets.uniform(-.08, .08)
            z += offsets.uniform(-.08, .08)
        put(role, x, z, width, yaw, tall=tall,
            delta=-.18 if (i, j) in slopes else -.025)

    rng = random.Random(seed+1)
    for i, j in sorted(slopes):
        border = [(a, b) for a, b in RIM if (i+a, j+b) not in slopes]
        if border:
            # Orient the long axis along the bank, with occasional taller
            # outcrops and low rocks disappearing under bracken.
            a, b = rng.choice(border)
            yaw = math.degrees(math.atan2(a, -b)) + rng.uniform(-27, 27)
            w = rng.uniform(.34, .57)
            put(model(rng, "Boulder"), i+.5, j+.5, w, yaw, depth=rng.uniform(.49, 1.06),
                tall=rng.uniform(.44, 1.17), delta=-.065)
            for _ in range(rng.randint(0, 7)):
                x, z = i+.5+rng.uniform(-.89, .89), j+.5+rng.uniform(-.89, .89)
                if inside(BOUNDS, x, z, -.35) and not clear(x, z, .45):
                    put(model(rng, "Fern"), x, z, rng.uniform(.75, 1.8), rng.uniform(-180, 180), delta=-.05)
        elif rng.random() < .053:
            w = rng.uniform(.63, 1.92)
            put(model(rng, "Boulder"), i+.5, j+.5, w, rng.uniform(-180, 180),
                tall=w*rng.uniform(1, 1.6), delta=-.19)

    # Uneven banks at the hollow, opposite the window and beside the fork.
    # The canopy is high at the first approach. Keep the entrance free.
    rng = random.Random(seed+2)
    for _ in range(600):
        x, z = rng.uniform(WEST+1, EAST-1), rng.uniform(NORTH+1, GATE[2]-1)
        if clear(x, z, 1.7) or abs(x) < 14 and z > -41 or (math.floor(x), math.floor(z)) in trunks:
            continue
        if rng.random() < .36:
            w = rng.uniform(.42, .95)
            put("Hazel", x, z, w, rng.uniform(-180, 180), tall=w*rng.uniform(.53, .88), delta=-.053)

    undergrowth(put, model, seed)
    margins(put, model, trunks, seed)
    return dict(groups)


def undergrowth(put, model, seed):
    rng = random.Random(seed+3)
    rnd = rng.uniform
    # Short runs of fern and grass share a damp pocket. Leave gaps where
    # the path cuts a bank and vary the density towards the camera stops.
    for i in range(3100):
        if i < 1650:
            x, z = rnd(-22, 32), rnd(-57, GATE[2])
        elif i < 2400:
            x, z = rng.choice((-5, 0)) + rng.choice((-1, 1))*rnd(.2, 2.8), rnd(-74, GATE[2])
        else:
            x, z = rnd(WEST, EAST), rnd(NORTH, GATE[2])
        fern = rng.random() < .32
        if clear(x, z, .18):
            continue
        for _ in range(4 if fern else 9):
            u, v = x+rnd(-.8, .8), z+rnd(-.8, .8)
            if (clear(u, v, .26 if fern else .03) or not inside(BOUNDS, u, v, -.22)
                    or inside((0, 1, -36, -24), u, v, .62 if fern else .24)):
                continue
            name = model(rng, "Fern" if fern else "Tuft")
            w = rnd(.64, 1.33) if fern else rnd(.8, 2.25)
            put(name, u, v, w, rnd(-180, 180), tall=w*rnd(.65, 1.05), delta=-.038 if fern else -.012)

    # Dry stems collect on both shoulders. The final cell mask keeps
    # grit and leaf litter off the road and the paving.
    rng = random.Random(seed+4)
    rnd = rng.uniform
    for _ in range(2400):
        z = rnd(-59, -24.4)
        edge = rng.choice((-5, 0))
        x = edge + rnd(-1.32, 1.32) if rng.random() < .8 else rnd(-5, 0)
        if inside(COURT, x, z, .3) or inside((0, 1, -36, -24), x, z, .26):
            continue
        if rng.random() < .58:
            put("Grit", x, z, rnd(.4, 1.2), rnd(-180, 180), delta=-.003)
        else:
            put("Litter", x, z, rnd(.43, .95), rnd(-180, 180))

    # Small tufts creep over the edge of the limestone. Nothing crosses
    # the six-metre opening, the threshold, or the A–D walk.
    rng = random.Random(seed+5)
    for x, z in [(3.72, -34.66), (4.39, -35.06), (3.85, -27.37), (11.94, -35.01),
                 (12.07, -27.04), (12.05, -31.3), (2.76, -34.94), (9.74, -26.96)]:
        for i in range(14):
            name = model(rng, "Tuft" if i < 12 else "Fern")
            w = rng.uniform(.42, .93) if i < 12 else rng.uniform(.32, .56)
            put(name, x+rng.uniform(-.27, .27), z+rng.uniform(-.12, .12), w, rng.uniform(-180, 180))


def margins(put, model, trunks, seed):
    rng = random.Random(seed+6)
    rnd = rng.uniform
    # A broken understorey beyond the fork and through the window. Keep
    # the outer roads and the six-metre entrance free of tall plants.
    for left, right, north, south, count in [
        (-15, 11, -95, -86, 62), (27, 38, -48, -25, 55),
        (46, 49, -55, -25, 32), (-33, -14, -34, -25, 38), (21, 33, -27, -24, 28),
        (23, 38, -24, -20.5, 32),
    ]:
        for _ in range(count):
            x, z = rnd(left, right), rnd(north, south)
            if not clear(x, z, 1.8):
                put("Hazel", x, z, rnd(.85, 1.55), rnd(-180, 180), tall=rnd(.89, 1.58), delta=-.13)

    # Bracken around roots and under the existing wall, separated from
    # the dry timber and the sill. The trunk origins remain the draft's.
    for i, j in sorted(trunks):
        if not (-28 < i < 36 and j > -57):
            continue
        for _ in range(24):
            x, z = i+.5+rnd(-1.73, 1.73), j+.5+rnd(-1.73, 1.73)
            if clear(x, z, .45) or z > -24:
                continue
            put(model(rng, "Fern"), x, z, rnd(.85, 1.81), rnd(-180, 180), delta=-.055)
    for _ in range(600):
        x = rng.choice((-1, 1))*rnd(5.4, 17.5)
        name = "Fern" if rng.random() < .32 else "Tuft"
        put(model(rng, name), x, rnd(-23.7, -22.3), rnd(.75, 1.74), rnd(-180, 180), delta=-.02)
    for _ in range(260):
        x = rnd(1.62, 13.95)
        z = rng.choice((-36, -26)) + rnd(-.42, .42)
        name = "Fern" if rng.random() < .15 else "Tuft"
        put(model(rng, name), x, z, rnd(.47, 1.16), rnd(-180, 180), delta=-.008)
