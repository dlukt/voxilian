"""Check frame accounting without running Unreal or requiring an NVIDIA card."""

import csv
import tempfile
import unittest
from pathlib import Path

from measure_linux import summarize


class MeasurementTests(unittest.TestCase):
    def setUp(self):
        output = tempfile.TemporaryDirectory()
        self.addCleanup(output.cleanup)
        self.path = Path(output.name) / "sample.csv"
        self.header = [
            "EVENTS", "GateRun", "FrameTime", "GameThreadTime", "RenderThreadTime",
            "GPUTime", "GateStep", "GateX", "GateZ",
        ]
        self.rows = [["Start", 0, 1300, 0, 0, 0, 0, 0, 0]]
        for run in (1, 2, 3):
            for frame in range(600):
                self.rows.append(["", run, 100, 1, 2, 3, 2 * frame % 400, 0.5, -25.5])

    def read_report(self):
        with self.path.open("w", newline="") as stream:
            writer = csv.writer(stream)
            writer.writerow(self.header)
            writer.writerows(self.rows)
            writer.writerow([*self.header, "ExtraCounter"])
            writer.writerow(["[HasHeaderRowAtEnd]", 1])
        return summarize(self.path)

    def test_keep_hitch_and_separate_boot(self):
        self.rows[600][2] = 170
        self.rows[570][2] = 110
        self.rows.append(["", 0, 1, 1, 1, 1, 0, 0, 0])
        report = self.read_report()
        self.assertEqual(report[0]["frames"], 1)
        self.assertEqual(report[1]["frames"], 600)
        self.assertEqual(report[1]["worst"]["FrameTime"], 170)
        self.assertEqual(report[1]["game_render_gpu_p95_ms"], [1, 2, 3])
        self.assertEqual(report[2]["seconds"], 60)

    def test_nearest_rank(self):
        for i in range(570, 600):
            self.rows[i + 1][2] = 150
        self.assertEqual(self.read_report()[1]["p50_p95_p99_ms"], [100, 100, 150])

    def test_reject_short_run(self):
        self.rows.pop()
        self.rows.pop()
        with self.assertRaisesRegex(ValueError, "Run 3 has incomplete"):
            self.read_report()

    def test_reject_missing_gpu_sample(self):
        self.rows[625][5] = 0
        with self.assertRaisesRegex(ValueError, "Run 2 lacks"):
            self.read_report()
