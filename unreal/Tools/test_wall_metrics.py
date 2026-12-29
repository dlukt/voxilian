"""Exercise edge accounting without ImageMagick or GPU access."""

import unittest
from unittest.mock import patch

from wall_metrics import difference, rgb, seam


class WallTests(unittest.TestCase):
    def test_compare_wrap_to_interior(self):
        # Interior jumps of 1, 2 and 9 against a wrap jump of 12.
        self.assertEqual(seam([bytes([n] * 6) for n in (10, 11, 13, 22)]),
                         {"border": 12, "interior_median": 2, "ratio": 6})
        self.assertEqual(difference(bytes([3, 10, 1]), bytes([13, 6, 2])), 5)

    def test_reject_flat_samples(self):
        with self.assertRaisesRegex(ValueError, "Flat sample"):
            seam([bytes(6)] * 4)

    @patch("wall_metrics.subprocess.check_output", return_value=b"2x1\n" + bytes(6))
    def test_reject_swapped_dimensions(self, _command):
        with self.assertRaisesRegex(ValueError, "Unexpected image size"):
            rgb("view.png", 1, 2)
