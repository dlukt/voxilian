"""Run after tools/world_editor.sh runtime, against the editor export and game boxes."""

import json
import math
import subprocess
import unittest

from woodland import land, layout, library, scatter

ROOT = library.ROOT


def preview():
    return json.loads(subprocess.check_output([
        ROOT / "build/world-editor/worldbuild", "-backend", ROOT / "backend/voxilian",
        "-draft", ROOT / "worldbuilding/north_gate.json", "-mode", "preview"]))


class Reservations(unittest.TestCase):
    def test_protect_gameplay_on_both_sides_of_the_fork(self):
        data = preview()
        blocked = scatter.reservations(data)
        for rect in (*land.ROADS, land.CLEARING, land.COURT):
            a, b, c, d = rect
            self.assertTrue({(x, z) for x in range(a, b) for z in range(c, d)} <= blocked)
        self.assertIn((48, -55), blocked)  # inclusive spawn radius
        self.assertNotIn((48, -54), blocked)
        self.assertIn((-50, -46), blocked)  # spawn centre outside the art
        self.assertTrue(all(land.inside(layout.BOUNDS, *p) for p in blocked))

        # In this build the town services and portals are outside the patch.
        data["markers"] += [dict(kind=k, position=[x, 0, -72]) for x, k in
                            enumerate(("arrival", "site", "banker", "node", "vendor", "priest",
                                       "trainer", "portal"), 8)]
        data["regions"].append(dict(kind="portal", min=[13, 0, -50], max=[18, 5, -47],
                                    destination=[15, 0, -60]))
        data["boxes"].append([data["materials"].index("soil"), 12, -1, -56, 16, 0, -55])
        blocked = scatter.reservations(data)
        self.assertTrue({(x, z) for x in range(7, 17) for z in range(-73, -70)} <= blocked)
        self.assertTrue({(x, z) for x in range(13, 18) for z in range(-50, -47)} <= blocked)
        self.assertIn((14, -60), blocked)
        self.assertIn((15, -56), blocked)
        self.assertNotIn((18, -50), blocked)
        self.assertNotIn((15, -47), blocked)

    def test_trees_leave_every_spawn_and_road_cell_open(self):
        data = preview()
        trees, _ = layout.ground_truth(data)
        conflicts = set()
        for x, z in trees:
            for marker in data["markers"]:
                u, _, v = marker["position"]
                if (x-u)**2 + (z-v)**2 <= marker.get("radius", 0)**2:
                    conflicts.add((x, z))
            if land.clear(x+.5, z+.5):
                conflicts.add((x, z))
        self.assertFalse(conflicts)


class Replant(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        data = preview()
        cls.relief = land.Relief(data["draft"])
        cls.args = (cls.relief, data, scatter.reservations(data))
        cls.first = scatter.plan(*cls.args)

    def test_reorder_and_reseed(self):
        first = self.first
        saved = {k: list(reversed(v)) for k, v in reversed(first.groups.items())}
        repeated = scatter.plan(*self.args, history=first.recipe, saved=saved)
        self.assertEqual(first.recipe, repeated.recipe)
        self.assertEqual(repeated.manual, 0)
        self.assertFalse(any(scatter.changes(saved, repeated.groups)))
        second = scatter.plan(*self.args, 0, history=first.recipe, saved=saved)
        for key in ("Oak", "Hazel", "Tuft0", "Boulder2"):
            self.assertNotEqual(first.groups[key], second.groups[key])
        self.assertEqual(second.recipe, scatter.plan(*self.args, 0).recipe)
        for group in second.groups.values():
            for p in group:
                self.assertNotIn((math.floor(p.x), math.floor(p.z)), self.args[2])

    def test_round_trip_on_patch_axes(self):
        a = layout.Pose(0, -0., -.00001, 180., 1., 1., 1.)
        b = layout.Pose(-0., 0, 0, -180., 1., 1., 1.)
        self.assertEqual(scatter.stamp({"GateEdge": [a.rounded()]}),
                         scatter.stamp({"GateEdge": [b.rounded()]}))

    def test_keep_moved_shrub_added_fern_and_deleted_grass(self):
        first = self.first
        saved = {k: v[:] for k, v in first.groups.items()}
        moved = saved["Hazel"][0]._replace(x=11.2, z=-65.42, pitch=14.1, roll=-5.8)
        saved["Hazel"][0] = moved
        added = saved["Fern0"][0]._replace(x=12.8, z=-67.)
        saved["Fern0"].append(added)
        removed = saved["Tuft0"].pop(4)
        edited = scatter.plan(*self.args, history=first.recipe, saved=saved)
        self.assertEqual(edited.manual, 2)
        self.assertFalse(any(scatter.changes(saved, edited.groups)))
        for seed in (992, layout.SEED, None):
            edited = scatter.plan(*self.args, seed, history=edited.recipe, saved=edited.groups)
            self.assertEqual(edited.groups["Hazel"].count(moved), 1)
            self.assertEqual(edited.groups["Fern0"].count(added), 1)
            self.assertNotIn(removed, edited.groups["Tuft0"])
            self.assertNotIn(first.groups["Hazel"][0], edited.groups["Hazel"])
        again = scatter.plan(*self.args, history=edited.recipe, saved=edited.groups)
        self.assertEqual(edited.recipe, again.recipe)

    def test_new_reservation_clears_generated_but_reports_a_hand_edit(self):
        first = self.first
        saved = {k: v[:] for k, v in first.groups.items()}
        trees, _ = layout.ground_truth(self.args[1])
        shrub = next(p for p in saved["Hazel"] if (math.floor(p.x), math.floor(p.z)) not in trees)
        cell = math.floor(shrub.x), math.floor(shrub.z)
        args = (*self.args[:2], self.args[2] | {cell})
        updated = scatter.plan(*args, history=first.recipe, saved=saved)
        self.assertNotIn(shrub, updated.groups["Hazel"])
        self.assertEqual(updated.manual, 0)
        saved["Hazel"].append(shrub._replace(yaw=20.))
        with self.assertRaisesRegex(ValueError, "Hazel"):
            scatter.plan(*args, history=first.recipe, saved=saved)

    def test_no_drift_or_disappearing_blockers(self):
        first = self.first
        saved = {k: v[:] for k, v in first.groups.items()}
        history = json.loads(first.recipe)
        history["seed"] += 1
        with self.assertRaisesRegex(ValueError, "recipe"):
            scatter.plan(*self.args, history=json.dumps(history), saved=saved)
        saved["Oak"].pop()
        with self.assertRaisesRegex(ValueError, "trunk"):
            scatter.plan(*self.args, history=first.recipe, saved=saved)

    def test_keep_both_rocks_if_an_artist_adds_a_second_at_an_anchor(self):
        first = self.first
        saved = {k: v[:] for k, v in first.groups.items()}
        pair = saved["Boulder0"]
        pair.append(pair[0]._replace(pitch=16., height=pair[0].height+.45))
        plan = scatter.plan(*self.args, history=first.recipe, saved=saved)
        self.assertFalse(any(scatter.changes(saved, plan.groups)))
        rolled = scatter.plan(*self.args, 33, history=plan.recipe, saved=plan.groups)
        self.assertIn(pair[0], rolled.groups["Boulder0"])
        self.assertIn(pair[-1], rolled.groups["Boulder0"])
        saved["Oak"].append(saved["Oak"][0]._replace(yaw=-51.))
        with self.assertRaisesRegex(ValueError, "trunk"):
            scatter.plan(*self.args, history=first.recipe, saved=saved)


if __name__ == "__main__":
    unittest.main()
