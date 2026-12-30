"""Source and scale checks for the kit. Runs in CI without Unreal or a GPU."""

import json
import math
import unittest
from collections import Counter
from pathlib import Path
from tempfile import TemporaryDirectory

from waystation import court, layout
from waystation.geometry import cross, sub

PROJECT = Path(__file__).resolve().parents[1]


def placed_bounds(part, placement):
    x, y, z = placement.xyz

    def transform(p):
        a, b, c = p
        for _ in range(placement.yaw // 90):
            a, b = -b, a
        return a + x, b + y, c + z

    # Only the small moss tufts trail beyond the footing's stone footprint.
    axes = list(zip(*map(transform, part.bounds(exclude="Moss"))))
    return tuple(map(min, axes)), tuple(map(max, axes))


class WaystationTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.parts = layout.components()
        cls.fit = layout.assembly()
        cls.bounds = {p: placed_bounds(cls.parts[p.part], p) for p in cls.fit}
        draft = json.loads((PROJECT.parent / "worldbuilding/north_gate.json").read_text())
        cls.draft = {}
        for brush in draft["brushes"]:
            x, y, z = brush["min"]
            u, v, w = brush["max"]
            cls.draft[brush["name"].split(" · ")[-1]] = (
                ((-w - 31) * 100, (x - 8) * 100, y * 100), ((-z - 31) * 100, (u - 8) * 100, v * 100))

    def test_inventory(self):
        self.assertEqual(set(self.parts), {p.part for p in self.fit + layout.rest()})
        self.assertEqual(len(self.fit), len(self.bounds), "duplicate placement")
        for p in self.fit:
            self.assertIn(p.yaw, (0, 90, 180, 270))
        for name in self.parts:
            self.assertTrue((PROJECT / f"Content/Waystation/SM_SW_{name}.uasset").is_file(), name)
        surfaces = PROJECT / "Content/Surfaces/Saltwind"
        for material in {s for part in self.parts.values() for s in part.sections}:
            local = PROJECT / f"Content/Waystation/M_SW_{material}.uasset"
            self.assertTrue(local.is_file() or (surfaces / f"MI_SW_{material}.uasset").is_file(), material)

    def test_fit_by_socket(self):
        for key in self.parts:
            self.assertTrue(layout.sockets(key), key)
        # A rotated assembly built away from the origin. Mate both ends
        # of the long beam by name, starting at an arbitrary footing.
        for yaw, direction in [(0, (1, 0)), (90, (0, 1)), (180, (-1, 0)), (270, (0, -1))]:
            base = layout.Placement("FootingA", (310, 520, 20), yaw)
            post = base.fit("Post", "PostA")
            tie = post.fit("Head", "Tie", "EndA")
            self.assertEqual(tie.point("EndB"), (310+700*direction[0], 520+700*direction[1], 370))
            self.assertEqual(tie.yaw, yaw)
            self.assertEqual(tie.fit("Boss", "Sun").xyz, tie.point("Boss"))
            with self.assertRaises(KeyError):
                tie.fit("Typo", "PostA")
            with self.assertRaises(ValueError):
                tie.fit("Boss", "Sun", yaw=30)

    def test_open_rest(self):
        pieces = layout.rest()
        other = {p.part for p in pieces} - {p.part for p in self.fit}
        self.assertEqual(other, {"ShortKing", "ShortRafter", "ShortDeck", "ShortVerge"})
        self.assertEqual(len(set(pieces)), len(pieces))
        # All eight metres of the through aisle are clear. The view west
        # from the middle of the bench passes between the road-side posts.
        posts, seats, floor = set(), set(), set()
        for piece in pieces:
            low, high = placed_bounds(self.parts[piece.part], piece)
            for x in range(-350, 400, 100):
                for y in range(-200, 201, 100):
                    if low[0] < x < high[0] and low[1] < y < high[1]:
                        if low[2] <= 0 <= high[2] and high[2] < 1:
                            floor.add((x, y))
                        if low[2] < 200 and high[2] > 20:
                            self.assertTrue(abs(x) == 350 and abs(y) == 200 or abs(x) < 200 and y == 200)
                            (seats if abs(x) < 200 else posts).add((x, y))
        self.assertEqual(len(floor), 40)
        self.assertEqual(posts, {(x, y) for x in (-350, 350) for y in (-200, 200)})
        self.assertEqual(seats, {(x, 200) for x in range(-150, 200, 100)})
        # The slopes meet exactly at the ridge. The copper runs over all
        # five metres either side of the centre and rests on both slopes.
        ridge = {p.xyz[2] for p in pieces if p.part.startswith("Ridge")}
        self.assertEqual(len(ridge), 1)
        for p in pieces:
            if p.part in {"ShortDeck", "ShortRafter", "ShortVerge"}:
                self.assertAlmostEqual(p.point("Peak")[1], 0)
                self.assertAlmostEqual(p.point("Peak")[2], next(iter(ridge)))

    def test_isolate_shelter_for_the_silhouette(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "sample.vxw"
            path.write_text(json.dumps({
                "materials": ["stone", "limestone", "cobble"],
                "boxes": [[0, 4, 0, -35, 5, 4, -34], [0, 4, 0, -41, 5, 4, -40],
                          [1, 3, -1, -35, 11, 0, -34], [2, 3, -1, -27, 11, 0, -26]],
            }))
            self.assertEqual(layout.blockout(path), [
                self.draft["left post"], ((300, -500, -14), (400, 300, 0))])

    def test_closed_surfaces_with_uvs(self):
        for name, part in self.parts.items():
            edges = Counter()
            for material, (vertices, triangles) in part.sections.items():
                with self.subTest(name=name, material=material):
                    for point, normal, uv in vertices:
                        self.assertTrue(all(map(math.isfinite, (*point, *normal, *uv))))
                        self.assertAlmostEqual(math.hypot(*normal), 1)
                    for i, j, k in triangles:
                        a, n, s = vertices[i]
                        b, _, t = vertices[j]
                        c, _, u = vertices[k]
                        for edge in [(a, b), (b, c), (c, a)]:
                            edges[edge] += 1
                        area = cross(sub(b, a), sub(c, a))
                        self.assertGreater(math.hypot(*area), 0.002)
                        # UE front faces wind clockwise from outside.
                        self.assertLess(sum(x * y for x, y in zip(n, area)), 0)
                        x, y = sub(t, s)
                        v, w = sub(u, s)
                        self.assertGreater(abs(x * w - y * v), 1e-10)
            # Include edges across material boundaries (notably oak end grain).
            self.assertTrue(all(n == 1 and edges[b, a] == 1 for (a, b), n in edges.items()), name)

    def test_grain_and_scale(self):
        # UV0 follows the grain at 1 unit per metre, even across a bevel.
        for key, axis in [("PostA", 2), ("Tie", 0), ("Plate", 1)]:
            vertices, triangles = self.parts[key].sections["Oak"]
            for i, j, k in triangles:
                for start, end in [(i, j), (j, k), (k, i)]:
                    a, _, uv = vertices[start]
                    b, _, st = vertices[end]
                    self.assertAlmostEqual(a[axis] - b[axis], 100 * (uv[0] - st[0]))

    def one(self, key):
        (box,) = [bounds for p, bounds in self.bounds.items() if p.part == key]
        return box

    def test_supports_and_opening(self):
        for variant, side in [("A", "right post"), ("B", "left post")]:
            low, high = self.one("Footing" + variant)
            a, b = self.draft[side]
            self.assertEqual((low[:2], high[:2]), (a[:2], b[:2]))
            self.assertLessEqual(low[2], 0)
            base, top = self.one("Post" + variant)
            self.assertEqual(base[2], high[2])
            self.assertEqual(top[2], self.one("Tie")[0][2])
            self.assertAlmostEqual(self.one("Tie")[1][2], b[2], delta=2)
        for p, (bottom, _) in self.bounds.items():
            if p.part == "Plate":
                self.assertEqual(bottom[2], self.one("Tie")[1][2])
        low, high = self.draft["window"]
        self.assertAlmostEqual(self.one("JambA")[1][0], low[0], delta=0.5)
        self.assertAlmostEqual(self.one("JambB")[0][0], high[0], delta=0.5)
        self.assertEqual(self.one("Sill")[1][2], low[2])
        self.assertEqual(self.one("Lintel")[0][2], high[2])
        seat, top = self.one("Bench")
        a, b = self.draft["bench"]
        self.assertEqual((seat[0], top[0], seat[1]), (a[0], b[0], a[1]))
        self.assertLessEqual(top[1], b[1])
        for p, (foot, rest) in self.bounds.items():
            if p.part == "Trestle":
                self.assertEqual((foot[2], rest[2]), (0, seat[2]))

    def test_window_reveals(self):
        def limits(name, role):
            heights = [p[2] for p, _, _ in self.parts[name].sections[role][0]]
            return min(heights), max(heights)

        # The core must not cover the top of the sill or fight the timber below the lintel.
        self.assertEqual(limits("Sill", "Limestone")[1], 100)
        self.assertLessEqual(limits("Sill", "Mortar")[1], 98)
        self.assertEqual(limits("Lintel", "Oak")[0], 0)
        self.assertGreaterEqual(limits("Lintel", "Mortar")[0], 2)

    def test_roof(self):
        # The gable faces the entrance. The copper runs into the scene along +Y.
        low, high = self.draft["ridge"]
        spans = sorted((a[1], b[1]) for p, (a, b) in self.bounds.items() if p.part.startswith("Ridge"))
        self.assertEqual(spans, [(y, y + 200) for y in range(low[1], high[1], 200)])
        for p, (a, b) in self.bounds.items():
            if p.part.startswith("Ridge"):
                self.assertTrue(all(x <= y <= z for x, y, z in zip(low, a, high)))
                self.assertTrue(all(x <= y <= z for x, y, z in zip(low, b, high)))
        slopes = [box for p, box in self.bounds.items() if p.part.startswith("Slate")]
        a, b = self.draft["eaves"]
        self.assertAlmostEqual(min(lo[0] for lo, _ in slopes), a[0], delta=1.1)
        self.assertAlmostEqual(max(hi[0] for _, hi in slopes), b[0], delta=1.1)
        self.assertAlmostEqual(min(lo[2] for lo, _ in slopes), a[2], delta=9)

    def test_floor(self):
        def cells(box):
            a, b = box
            for value in (*a[:2], *b[:2]):
                self.assertEqual(value % 100, 0)
            return [(x, y) for x in range(int(a[0]), int(b[0]), 100)
                    for y in range(int(a[1]), int(b[1]), 100)]

        ground = Counter()
        boards = Counter()
        for p, box in self.bounds.items():
            if p.part.startswith(("Floor", "Threshold")):
                ground.update(cells(box))
                self.assertAlmostEqual(box[1][2], 0, delta=0.1)
                if p.part.startswith("Floor"):
                    boards.update(cells(box))
        self.assertEqual(ground, Counter(cells(self.draft["threshold"])))
        self.assertEqual(boards, Counter(cells(self.draft["floor"])))

    def test_paving(self):
        xz = set()
        heights = bytes([0, 255]) * (court.SAMPLES ** 2 // 2)
        for key, (x0, y0, x1, y1) in court.STRIPS.items():
            mesh = court.paving(key, heights)
            vertices, _ = mesh.sections["Cobbles"]
            for (x, y, z), _, _ in vertices:
                if z == -14:
                    continue
                self.assertLessEqual(abs(z), 1.31)
                if x in (x0, x1) or y in (y0, y1):
                    self.assertEqual(z, 0)
            for x in range(x0, x1, 100):
                for y in range(y0, y1, 100):
                    self.assertNotIn((x, y), xz)
                    xz.add((x, y))
        low, high = self.draft["forecourt"]
        a, b = self.draft["threshold"]
        self.assertEqual(xz, {
            (x, y) for x in range(low[0], high[0], 100) for y in range(low[1], high[1], 100)
            if not (a[0] <= x < b[0] and a[1] <= y < b[1])})


if __name__ == "__main__":
    unittest.main()
