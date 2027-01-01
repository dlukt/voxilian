"""Check the offline North Gate kit with packaged log and result formats."""

import json
import tempfile
import unittest
from pathlib import Path

from review_linux import hardware, limits, save_results, TESTS


VULKAN = """LogInit: Engine Version: 5.9.0-0+UE5
LogVulkanRHI: Display: Vulkan RHI ShaderPlatform for SM6: VULKAN_SM6.
LogVulkanRHI: Display: - DeviceName: NVIDIA GeForce RTX 5080
LogVulkanRHI: Display: - API=1.4.357 (0x404165) Driver=0x9b154080 VendorId=0x10de
LogVulkanRHI: Display: - DeviceID=0x2c02 Type=VK_PHYSICAL_DEVICE_TYPE_DISCRETE_GPU
LogVulkanRHI: Display: - driverInfo: 620.85.02
LogVulkanRHI: Display: Selected VkPresentModeKHR mode VK_PRESENT_MODE_IMMEDIATE_KHR
"""


def low():
    return {
        "quality": "Low", "snapshot": "aa" * 20, "pieces": 215,
        "route": "forecourt", "scene": "day", "window": "fullscreen", "profile": "/private/profile.csv",
        "launch_seconds": 4.875,
        "runs": {
            0: {"p50_p95_p99_ms": [19, 1700, 2450], "first_lap_worst": {"FrameTime": 1390.1}},
            **{i: {"p50_p95_p99_ms": [17, 33.3, 66.7], "worst": {"FrameTime": 68 + i}}
               for i in (1, 2, 3)},
        },
        "peak_rss_kib": 6 * 1024**2,
        "idle_vram_mib": 1200,
        "peak_vram_mib": 5120,
        "vram_samples": 2430,
        "sample_seconds": 244,
        "monitor": {"vendor": "10de", "device": "2c02", "total_mib": 6144},
    }


class ResultsTests(unittest.TestCase):
    def test_check_physical_device_and_ignore_paths(self):
        machine = hardware(VULKAN + "\nLogInit: Command Line: -UserDir=/home/player/stuff\n")
        self.assertEqual(machine["gpu"], "NVIDIA GeForce RTX 5080")
        self.assertEqual(machine["engine"], "5.9.0")
        self.assertEqual(machine["vendor"], "10de")
        self.assertEqual(machine["device"], "2c02")
        self.assertEqual(machine["driver"], "620.85.02")
        self.assertNotIn("/home", str(machine))

    def test_count_all_three_warm_minutes_and_total_memory(self):
        machine = hardware(VULKAN)
        row = low()
        self.assertEqual(limits(row, machine), [])
        row["runs"][3]["p50_p95_p99_ms"][1] = 33.31
        row["runs"][2]["p50_p95_p99_ms"][2] = 66.71
        row["peak_rss_kib"] += 1
        row["peak_vram_mib"] += 1
        self.assertEqual(len(limits(row, machine)), 4)
        row["quality"] = "Epic"
        self.assertEqual(len(limits(row, machine)), 6)

    def test_complete_portable_report_requires_both_routes_in_all_three_scenes(self):
        machine = hardware(VULKAN)
        machine.update(cpu="CPU model", system_ram_kib=16000000)
        rows = [{**low(), "route": route, "scene": scene} for route, scene in TESTS]
        self.assertEqual(len(rows), 6)
        with tempfile.TemporaryDirectory() as output:
            dest = Path(output)
            save_results(dest, "0" * 40, machine, rows[:-1])
            report = dest / "results.json"
            self.assertFalse(json.loads(report.read_text())["complete"])
            rows[1]["peak_vram_mib"] += 1
            save_results(dest, "0" * 40, machine, rows)
            data = json.loads(report.read_text())
            self.assertTrue(data["complete"])
            self.assertEqual(len(data["measurements"]), 6)
            self.assertTrue(data["measurements"][1]["issues"])
            self.assertNotIn("/private", report.read_text())
            text = (dest / "results.txt").read_text()
            for item in ("fullscreen", "Device VRAM", "6144 MiB", "CPU model", "16000000 KiB", "5121 MiB",
                         "4.88 s", "1390.1 / 71.0 ms", "6.00 GiB"):
                self.assertIn(item, text)
            for wrong in ({"snapshot": "bb" * 20}, {"pieces": 0}, {"quality": "Epic"}, {"window": "windowed"},
                          {"route": "forecourt", "scene": "day"}):
                with self.assertRaises(ValueError):
                    save_results(dest, "0" * 40, machine, [*rows[:-1], {**rows[-1], **wrong}])

    def test_absent_meter_keeps_a_partial_report_usable(self):
        machine = dict(hardware(VULKAN), cpu="CPU", system_ram_kib=16000000)
        row = dict(low(), monitor=None, idle_vram_mib=None, peak_vram_mib=None)
        with tempfile.TemporaryDirectory() as output:
            save_results(Path(output), "test", machine, [row])
            text = (Path(output) / "results.txt").read_text()
            self.assertIn("Missing VRAM meter", text)
            self.assertIn("? / ? MiB", text)

    def test_incomplete_measurement_cannot_clear_limits(self):
        for changed in (
            {"monitor": None}, {"vram_samples": 20}, {"peak_rss_kib": None},
            {"runs": {**low()["runs"], 0: {}}},
            {"peak_vram_mib": None}, {"idle_vram_mib": None}, {"peak_vram_mib": 0},
            {"monitor": {"vendor": "10de", "device": "2c02", "total_mib": 0}},
            {"monitor": {"vendor": "10de", "device": "1111", "total_mib": 6144}},
        ):
            with self.subTest(changed=changed):
                self.assertTrue(limits({**low(), **changed}, hardware(VULKAN)))
        for text in ("", VULKAN.replace("IMMEDIATE", "FIFO"), VULKAN.replace("DISCRETE", "INTEGRATED")):
            with self.assertRaises(ValueError):
                hardware(text)


if __name__ == "__main__":
    unittest.main()
