"""Exercise the same placement plans that the Unreal commandlet consumes."""

import json
from pathlib import Path
import unittest

from roadside import fit
from move_rest import encode
from waystation import layout

ROOT = Path(__file__).resolve().parents[2]
DRAFT = (ROOT / "worldbuilding/north_gate.json").read_bytes()
WORLD = (ROOT / "unreal/Content/WorldData/NorthGate.vxw").read_bytes()


class PlacementTest(unittest.TestCase):
    def test_move_all_parts_without_rekeying(self):
        plan = fit.placements(-57)
        moved = fit.placements(-58)
        self.assertEqual(len(plan), 215)
        self.assertEqual(plan.keys(), moved.keys())
        self.assertEqual(plan, fit.placements(-57, reversed(layout.assembly()), reversed(layout.rest())))
        changes = {key for key, part in plan.items() if moved[key] != part}
        self.assertEqual(len(changes), 102)
        for key in changes:
            self.assertTrue(key.startswith("rest."))
            item = plan[key]
            x, y, z = item.xyz
            self.assertEqual(moved[key], item._replace(xyz=(x+100, y, z)))
        with self.assertRaisesRegex(ValueError, "Duplicate"):
            fit.placements(-57, rest=[*layout.rest(), layout.rest()[0]])

    def test_move_draft_by_shape(self):
        renamed = fit.move(json.loads(DRAFT), -57)
        renamed["brushes"].reverse()
        renamed["pins"].reverse()
        for i, brush in enumerate(renamed["brushes"]):
            brush["name"] = f"Block {i}"
        pin = next(i for i, p in enumerate(renamed["pins"]) if p["position"] == [4, 0, -53])
        renamed["pins"][pin]["name"] = "Rest stop"
        shifted = fit.move(renamed, -58)
        self.assertEqual(fit.north(shifted), -58)
        self.assertEqual(fit.move(json.loads(encode(shifted)), -57), renamed)
        self.assertEqual(sum(a != b for a, b in zip(renamed["brushes"], shifted["brushes"])), 11)
        self.assertEqual(shifted["pins"][pin]["position"], [4, 0, -54])
        self.assertEqual(renamed["pins"][pin]["position"], [4, 0, -53])
        with self.assertRaisesRegex(ValueError, "clearing"):
            fit.move(renamed, -60)
        renamed["brushes"].remove(fit.match(renamed, -57)[0])
        with self.assertRaises(ValueError):
            fit.move(renamed, -58)

    def test_revision_and_unrelated_edits(self):
        result = fit.read(DRAFT, WORLD)
        world = json.loads(WORLD)
        self.assertEqual(result.draft, world["draft_hash"])
        self.assertEqual(result.north, fit.north(json.loads(DRAFT)))
        with self.assertRaisesRegex(ValueError, "export"):
            fit.read(DRAFT+b" ", WORLD)
        world["boxes"].pop()
        with self.assertRaisesRegex(ValueError, "fit"):
            fit.read(DRAFT, json.dumps(world).encode())


if __name__ == "__main__":
    unittest.main()
