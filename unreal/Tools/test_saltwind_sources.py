"""Verify the reference board and cache behaviour without downloading textures."""

import hashlib
import io
import tempfile
import unittest
import zipfile
from pathlib import Path
from unittest.mock import patch

import saltwind_sources as board


class SaltwindTests(unittest.TestCase):
    def test_native_samples_and_packages_cover_the_same_roles(self):
        assets = board.ROOT / "unreal/Content/Surfaces/Saltwind"
        self.assertTrue((assets / "M_SW_Surface.uasset").is_file())
        for role, recipe in board.FINISHES.items():
            self.assertIn(recipe["size"], board.SIZES)
            self.assertGreater(min(recipe["views_cm"]), 0)
            self.assertTrue((assets / f"MI_SW_{role.title()}.uasset").is_file())
            for kind in ("BC", "N", "ORM"):
                self.assertTrue((assets / f"Textures/T_SW_{role.title()}_{kind}.uasset").is_file())
        for size in ("2k", "4k"):
            records = board.sources_at(size)
            self.assertEqual(records.keys(), board.FINISHES.keys())
            for role, spec in records.items():
                with self.subTest(role=role, size=size):
                    channels = set(board.SOURCES[role]["sha256"]) - {"Displacement", "disp"}
                    self.assertEqual(spec["sha256"].keys(), channels)
                    asset, archive, files = board.source_files(spec, size)
                    if archive:
                        self.assertTrue(archive.endswith(f"{asset}_{size.upper()}-JPG.zip"))
                        self.assertTrue(all(f"_{size.upper()}-JPG_" in name for name in files))
                    else:
                        self.assertTrue(all(name.endswith(f"_{size}.jpg") for name in files))

    @patch.object(board, "fetch")
    def test_high_resolution_cache_uses_the_matching_download(self, fetch):
        content = b"2K only"
        spec = {"source": "https://polyhaven.com/a/rock", "sha256": {"diff": hashlib.sha256(content).hexdigest()}}
        fetch.return_value = content
        with tempfile.TemporaryDirectory() as folder:
            board.receive(spec, Path(folder), check=False, size="2k")
            fetch.assert_called_once_with(f"{board.POLY}/2k/rock/rock_diff_2k.jpg", 16 << 20)
            board.receive(spec, Path(folder), check=True, size="2k")
            with self.assertRaisesRegex(ValueError, "rock_diff_4k"):
                board.receive(spec, Path(folder), check=True, size="4k")

    def test_reference_set(self):
        self.assertEqual(board.check_references(), 2)
        roles = {"limestone", "oak", "wear", "slate", "copper", "cobbles", "soil", "moss"}
        self.assertEqual(board.SOURCES.keys(), roles)
        for role, spec in board.SOURCES.items():
            with self.subTest(role=role):
                self.assertTrue((board.ROOT / f"docs/media/saltwind/{role}.webp").is_file())
                self.assertGreater(spec["tile_cm"], 0)
                self.assertTrue(spec["author"])
                _, archive, _ = board.source_files(spec)
                channels = {"diff", "nor_dx", "arm", "disp"}
                if archive:
                    mask = "Metalness" if role == "copper" else "AmbientOcclusion"
                    channels = {"Color", "NormalDX", "Roughness", "Displacement", mask}
                self.assertEqual(spec["sha256"].keys(), channels)

    @patch("sys.argv", ["saltwind_sources.py"])
    @patch("builtins.print")
    def test_fresh_download_stays_out_of_godot(self, _output):
        with tempfile.TemporaryDirectory() as folder:
            cache = Path(folder) / "saltwind/1k"
            with patch.object(board, "CACHE", cache), patch.object(board, "receive", return_value=0):
                board.main()
            self.assertTrue((cache.parent / ".gdignore").is_file())

    @patch.object(board, "fetch")
    def test_offline_and_corrupt_map(self, fetch):
        with tempfile.TemporaryDirectory() as folder:
            cache = Path(folder)
            spec = board.SOURCES["limestone"]
            with self.assertRaisesRegex(ValueError, "Missing or modified"):
                board.receive(spec, cache, check=True)
            fetch.assert_not_called()
            fetch.return_value = b"wrong version"
            with self.assertRaisesRegex(ValueError, "Unexpected data"):
                board.receive(spec, cache, check=False)
            self.assertFalse(list(cache.iterdir()))

    @patch.object(board, "fetch")
    def test_zip_uses_only_pinned_entries(self, fetch):
        data = b"sample"
        digest = hashlib.sha256(data).hexdigest()
        spec = {"source": "https://ambientcg.com/a/Test", "sha256": {"Color": digest}}
        buffer = io.BytesIO()
        with zipfile.ZipFile(buffer, "w") as archive:
            archive.writestr("Test_1K-JPG_Color.jpg", data)
            archive.writestr("unrelated.blend", b"skip")
        fetch.return_value = buffer.getvalue()
        with tempfile.TemporaryDirectory() as folder:
            cache = Path(folder)
            board.receive(spec, cache, check=False)
            self.assertEqual([p.name for p in cache.iterdir()], ["Test_1K-JPG_Color.jpg"])
            board.receive(spec, cache, check=True)
            board.receive(spec, cache, check=False)
            fetch.assert_called_once()
