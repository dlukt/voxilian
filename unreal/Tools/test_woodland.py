"""Offline checks for the North Gate forest. Build the runtime snapshot first."""

import hashlib
import json
import math
import struct
import sys
import unittest

from woodland import land, layout, library, street, trees, verge
from woodland import scatter
from test_scatter import preview

DRAFT = json.loads((library.ROOT / "worldbuilding/north_gate.json").read_text())
WORLD = json.loads((library.ROOT / "unreal/Content/WorldData/NorthGate.vxw").read_text())
RELIEF = land.Relief(DRAFT)
STEMS, ROCK = layout.ground_truth(WORLD)
TREES = {*layout.KINDS.values(), "Spruce"}
BLOCKED = scatter.reservations(preview())


def validate(groups):
    trees_at = set()
    for key, group in groups.items():
        for p in group:
            if key in ("Ground", "GateEdge"):
                continue
            if (not land.inside(layout.BOUNDS, p.x, p.z) or not all(map(math.isfinite, p))
                    or min(p.width, p.depth, p.tall) <= 0):
                raise ValueError(f"{key} outside the patch or invalid transform")
            if p.cell in BLOCKED:
                raise ValueError(f"{key} in a protected cell at {p.cell}")
            if key in TREES:
                trees_at.add((math.floor(p.x), math.floor(p.z)))
            elif key == "Hazel" and land.clear(p.x, p.z, 1.65):
                raise ValueError("Tall shrub in the road or entrance")
            if land.inside((0, 1, -36, -24), p.x, p.z) or land.inside((0, 11, -34, -28), p.x, p.z):
                raise ValueError(f"{key} on the walk")
            if land.inside(land.CLEARING, p.x, p.z, .5):
                raise ValueError(f"{key} in the rest")
    if trees_at != STEMS.keys() or sum(len(groups[k]) for k in TREES) != len(STEMS):
        raise ValueError("Missing or repeated tree")


def digest(seed):
    groups = layout.forest(RELIEF, WORLD, BLOCKED, seed)
    validate(groups)
    checksum = hashlib.sha256()
    for name in sorted(groups):
        checksum.update(name.encode())
        for pose in groups[name]:
            checksum.update(struct.pack("<9d", *pose))
    return checksum.hexdigest()


class WoodlandTest(unittest.TestCase):
    def test_pinned_inputs(self):
        names = set()
        for spec in library.MANIFEST.values():
            self.assertEqual(spec["license"], "CC0-1.0")
            self.assertTrue(spec["credits"])
            for path, digest in spec["maps"].values():
                self.assertRegex(path, r"^(Models|Textures)/[a-z0-9]+/[18]k/[a-z_0-9]+/[a-z_0-9]+\.(jpg|png|bin|gltf)$")
                self.assertRegex(digest, r"^[a-f0-9]{64}$")
                self.assertIn("/" + spec["source"].rsplit("/", 1)[1] + "/", path)
                names.add(path.rsplit("/", 1)[1])
        self.assertEqual(len(names), 34)

    def test_walk_and_fork(self):
        occupied = set()
        for _, x, y, z, end_x, end_y, end_z in WORLD["boxes"]:
            if y == 0:
                occupied.update((i, j) for i in range(max(x, land.WEST), min(end_x, land.EAST))
                                for j in range(max(z, land.NORTH), min(end_z, land.SOUTH)))
        self.assertEqual(len(STEMS), 172)
        self.assertEqual(ROCK, RELIEF.slopes - STEMS.keys())
        free = {(x, z) for x in range(land.WEST, land.EAST) for z in range(land.NORTH, land.SOUTH)} - occupied
        self.assertTrue({(x, z) for x in range(-5, 0) for z in range(-84, -24)} <= free)
        self.assertTrue({(x, z) for x in range(-50, 0) for z in range(-84, -79)} <= free)
        self.assertIn((0, -26), free)
        queue = [(0, -26)]
        seen = set(queue)
        for x, z in queue:
            for a, b in layout.RIM:
                step = x+a, z+b
                if step not in seen and step in free:
                    seen.add(step)
                    queue.append(step)
        self.assertEqual(seen, free)

    def test_height_and_fit(self):
        self.assertGreater(RELIEF.hill(-30.5, -52.5), 7)
        self.assertLess(RELIEF.hill(-16.5, -38.5), -1)
        self.assertAlmostEqual(RELIEF.hill(21.5, -88.5), 9)
        for i in range(51):
            self.assertEqual(RELIEF.height(.5, -25.5-i*.1), 0)
        points, tris = RELIEF.surface().sections["Ground"]
        area = 0
        for a, b, c in tris:
            x, y, _ = points[a][0]
            r, s, _ = points[b][0]
            u, v, _ = points[c][0]
            twice = (u-x)*(s-y)-(v-y)*(r-x)
            if twice <= 0 or land.inside(land.COURT, (y+s+v)/300, -(x+r+u)/300):
                self.fail(f"Ground overlap or wrong winding at {a}")
            area += twice / 20000
        self.assertAlmostEqual(area, 7700-140-30, places=5)
        for (x, y, h), _, _ in points:
            if 4800 <= x <= 5800 and 100 <= y <= 600:
                # The ground stays intact and just under every possible pad.
                self.assertAlmostEqual(h, -2.)
            if abs(y) == 5000 or x in (1900, 9600) or (0 <= y <= 1400 and 2600 <= x <= 3600):
                self.assertAlmostEqual(h, 0)

    def test_rest_clearance(self):
        # A triangle may cut an eave even when all three vertices miss it.
        # Require a separating plane for each face against both volumes.
        groups = layout.forest(RELIEF, WORLD, BLOCKED)
        for name, mesh in trees.specimens():
            for p in groups[name]:
                if not land.inside(land.CLEARING, p.x, p.z, 7):
                    continue
                angle = math.radians(p.yaw)
                c, s = math.cos(angle), math.sin(angle)
                for vertices, faces in mesh.sections.values():
                    pad, eaves = [], []
                    for (u, v, h), _, _ in vertices:
                        x = u*p.width*c - v*p.depth*s + p.location[0] - 5300
                        y = u*p.width*s + v*p.depth*c + p.location[1] - 350
                        z = h*p.tall + p.location[2]
                        above = (z > 559 - .536*y, z > 559 + .536*y)
                        pad.append((x > 505, x < -505, y > 255, y < -255, *above))
                        eaves.append((x > 610, x < -610, y > 340, y < -340, z < 300, *above))
                    for a, b, d in faces:
                        for outside in (pad, eaves):
                            if not any(map(all, zip(outside[a], outside[b], outside[d]))):
                                self.fail(f"{name} at {(p.x, p.z)} reaches into the rest")

    def test_return_to_town(self):
        bases = set()
        for material, x, y, z, end_x, end_y, end_z in WORLD["boxes"]:
            if y == 0:
                bases.update((i, j) for i in range(max(x, land.WEST), min(end_x, land.EAST))
                             for j in range(max(z, -24), min(end_z, land.SOUTH)))
        self.assertEqual(bases, {(i, j) for i in range(-23, 23) for j in range(-24, -19)
                                 if (abs(i+.5) > 18 and j >= -23) or
                                 (3 < abs(i+.5) < 18 and -22 <= j < -20)})
        for material, (points, faces) in verge.approach().sections.items():
            if material == "Cobbles":
                self.assertEqual(len(faces), 2*6*5)
                self.assertEqual({p[2] for p, _, _ in points}, {0})
            else:
                for face in faces:
                    vertices = [points[index][0] for index in face]
                    side = [v[1] for v in vertices]
                    if min(side) < 300 and max(side) > -300 and min(v[2] for v in vertices) < 399.99:
                        self.fail(f"{material} in the opening of the north gate")

    def test_market_corners(self):
        # Inspect the exported volumes before the art boundary can clip a roof.
        stalls = []
        cells = {}
        for material, x, y, z, end_x, end_y, end_z in WORLD["boxes"]:
            name = WORLD["materials"][material]
            if name == "canvas" and -19 <= x < 19 and -19 <= z < 19:
                stalls.append((x, z, end_x, end_z))
            if end_z <= -19 or z >= 19:
                continue
            for i in range(max(-19, x), min(19, end_x)):
                for j in range(max(-19, z), min(19, end_z)):
                    for h in range(max(0, y), end_y):
                        cells[i, h, j] = name
        self.assertEqual(len(stalls), 7)
        roofs = [(rect, 3, "timber", "canvas") for rect in stalls]
        roofs += [((-7, -6, 0, 0), 3, "slate", "slate"),  # bank
                  ((-7, 3, 1, 11), 5, "limestone", "copper")]  # temple
        for (x, z, end_x, end_z), height, base, roof in roofs:
            with self.subTest(roof=roof, origin=(x, z)):
                for i in (x, end_x-1):
                    for j in (z, end_z-1):
                        self.assertEqual([cells.get((i, h, j)) for h in range(height+1)],
                                         [base]*height + [roof], (i, j))
                self.assertLessEqual(end_z, land.HIGH[2])
        # The armorer and the adjacent aisle must remain under the same awning.
        for i in (7, 8):
            self.assertIsNone(cells.get((i, 0, -6)))
            self.assertEqual(cells[i, 3, -6], "canvas")
        # Walk the east aisle from the gate past both inn entrances.
        for i in (10, 11):
            for j in range(-17, 17):
                self.assertIsNone(cells.get((i, 0, j)), (i, j))

    def test_inn_lanterns(self):
        # Check the luminous panels in the actual mesh. Keep them inside
        # the timber, including in the two rooms with two-metre ceilings.
        mesh = street.build(WORLD)
        self.assertIn("LanternGlass", list(mesh.sections))
        panes = {p for p, _, _ in mesh.sections["LanternGlass"][0]}
        for wall, start, end, ceiling, count in ((17, -16, -5, 3, 2), (17, 6, 16, 3, 2),
                                                (-13, -17, -11, 2, 1), (-13, 11, 17, 2, 1)):
            lamps = [lamp for lamp in street.LAMPS if lamp.x == wall and start < lamp.z < end]
            self.assertEqual(len(lamps), count)
            for lamp in lamps:
                u, v, h = lamp.location
                glass = {p for p in panes if abs(p[0]-u) < 30 and abs(p[1]-v) < 40}
                self.assertTrue(glass)
                self.assertTrue(all(y > 100*wall and 0 < height < 100*ceiling for _, y, height in glass))
                self.assertLess(min(p[2] for p in glass), h)
                self.assertGreater(max(p[2] for p in glass), h)
                panes -= glass
        self.assertFalse(panes)
        # Inside the plaza, keep growth rings on individual timbers.
        # Lighting the back of an inn must not reveal a room-sized log.
        vertices, faces = mesh.sections["EndGrain"]
        for face in faces:
            if abs(vertices[face[0]][0][1]) > 1900:
                continue
            heights = [vertices[i][0][2] for i in face]
            self.assertLess(max(heights)-min(heights), 100)

    def test_street_at_the_gate(self):
        mesh = street.build(WORLD)
        def join(part):
            return {(p, uv) for p, _, uv in part.sections["Cobbles"][0]
                    if p[0] == 1900 and -300 <= p[1] <= 300}

        edge = join(verge.approach())
        self.assertEqual(len(edge), 7)
        self.assertEqual(edge, join(mesh))
        floor = {}
        edges = []
        for material, (points, faces) in mesh.sections.items():
            for face in faces:
                tri = [points[index][0] for index in face]
                if material == "Canvas":
                    self.assertGreaterEqual(min(p[2] for p in tri), 300)
                if all(p[2] == 0 for p in tri) and points[face[0]][1][2] > .99:
                    square = tuple(math.floor(sum(p[j] for p in tri)*sign/300) for j, sign in ((1, 1), (0, -1)))
                    floor[square] = floor.get(square, 0) + 1
                # Slice the actual triangles at shin height. Intersect each
                # row of cell centres with the resulting closed contours.
                ends = []
                for a, b in zip(tri, tri[1:] + tri[:1]):
                    if (a[2] > 20) != (b[2] > 20):
                        t = (20-a[2]) / (b[2]-a[2])
                        ends.append(tuple(a[j]+t*(b[j]-a[j]) for j in (0, 1)))
                if ends:
                    edges.append(ends)
        self.assertEqual(floor, {(x, z): 2 for x in range(-50, 50) for z in range(-19, 24)})
        expected = {(x, z) for _, i, y, j, u, v, w in WORLD["boxes"] if y == 0
                    for x in range(max(-50, i), min(50, u)) for z in range(max(-19, j), min(24, w))}
        visible = set()
        for x in range(-50, 50):
            y = x*100 + 50
            crossings = [u+(y-a)*(v-u)/(b-a) for (u, a), (v, b) in edges if (a > y) != (b > y)]
            self.assertEqual(len(crossings) % 2, 0)
            for z in range(-19, 24):
                if sum(d > -100*z-50 for d in crossings) % 2:
                    visible.add((x, z))
        self.assertEqual(visible, expected)

    def test_repeatable(self):
        self.assertEqual(digest(layout.SEED), digest(layout.SEED))
        self.assertNotEqual(digest(layout.SEED), digest(1984))
        for name, part in trees.specimens():
            low, high = part.bounds()
            self.assertLess(low[2], 0, name)
            self.assertGreater(high[2], 180, name)
            for vertices, faces in part.sections.values():
                self.assertEqual(max(max(tri) for tri in faces), len(vertices)-1)
                self.assertTrue(all(abs(math.hypot(*n)-1) < 1e-6 for _, n, uv in vertices))


if __name__ == "__main__":
    if sys.argv[1:] == ["--sweep"]:
        hashes = [digest(i) for i in range(200)]
        if len(set(hashes)) != 200:
            raise RuntimeError("Two seeds produced the same plants")
        print("200 distinct valid layouts", hashlib.sha256("".join(hashes).encode()).hexdigest())
    else:
        unittest.main()
