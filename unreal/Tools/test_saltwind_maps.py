"""Exercise the Saltwind map maths and render checks offline, without Unreal."""

import unittest
from importlib.util import find_spec

AVAILABLE = find_spec("numpy") and find_spec("PIL")
if AVAILABLE:
    import numpy as np
    from saltwind_check import compare, probe
    from saltwind_maps import FINISHES, SOURCES, calibration, finish, normal_dx


@unittest.skipUnless(AVAILABLE, "install NumPy and Pillow to run the Saltwind art tests")
class SurfaceTests(unittest.TestCase):
    def test_only_copper_uses_blue(self):
        self.assertEqual(set(FINISHES), set(SOURCES) - {"wear"})
        colour = np.full((2, 2, 3), 0.6)
        ao = np.eye(2)
        rough = np.full_like(ao, 0.5)
        metal = np.array([[0, 1], [1, 0]])
        for role in FINISHES:
            maps = finish(role, colour, colour, ao, rough, metal)
            self.assertEqual(set(maps), {"BC", "N", "ORM"})
            np.testing.assert_array_equal(maps["ORM"][:, :, 0], ao * 255)
            np.testing.assert_array_equal(maps["ORM"][:, :, 2], metal * (255 if role == "copper" else 0))
            if role == "copper":
                self.assertEqual(maps["ORM"][0, 0].tolist(), [255, 168, 0])
                self.assertEqual(maps["ORM"][0, 1].tolist(), [0, 128, 255])
                self.assertGreater(maps["BC"][0, 1, 0], maps["BC"][0, 0, 0])

    def test_keep_directx_sign_and_unit_normals(self):
        source = calibration()["N"].astype(np.float32) / 255
        adjusted = normal_dx(source, 0.6).astype(np.float32) / 127.5 - 1
        self.assertLess(adjusted[0, 0, 0], 0)
        self.assertGreater(adjusted[0, -1, 0], 0)
        self.assertLess(adjusted[-1, 0, 1], 0)
        self.assertGreater(adjusted[-1, -1, 1], 0)
        self.assertTrue(np.all(adjusted[:, :, 2] > 0.8))
        np.testing.assert_allclose(np.linalg.norm(adjusted, axis=2), 1, atol=0.007)
        flat = normal_dx(np.full((2, 2, 3), [0.61, 0.42, 0.97]), 1.0)
        self.assertEqual(flat[0, 0].tolist(), [128, 128, 255])

    def test_reject_inverted_green(self):
        pixels = np.full((768, 768), 80)
        pixels[384:, :384] = 170
        pixels[384:, 384:] = 0
        self.assertEqual(probe(pixels, "top"), [80, 80, 170, 0])
        with self.assertRaisesRegex(ValueError, "orientation"):
            probe(pixels, "bottom")

    def test_reject_flat_missing_or_reversed_response(self):
        dry = np.tile([[120.], [100.]], (100, 8))
        wet = dry / 2
        wet[0:3, :] = 250
        compare(dry, wet, "stone")
        for a, b in [(wet, dry), (dry, dry), (dry, dry / 2), (dry, np.zeros_like(wet))]:
            with self.assertRaises(ValueError):
                compare(a, b, "stone")


if __name__ == "__main__":
    unittest.main()
