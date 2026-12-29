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
