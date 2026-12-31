"""Check frame accounting without running Unreal or requiring an NVIDIA card."""

import csv
import tempfile
import unittest
from pathlib import Path

from measure_linux import (
    QUALITY_GROUPS,
    check_conditions,
    check_presentation,
    check_preset,
    check_route,
    prepare_preset,
    scene_arguments,
    summarize,
)


class MeasurementTests(unittest.TestCase):
    def test_require_the_selected_round_trip(self):
        bench = "Route complete. Back at A after 4000 ticks."
        forest = "Forest route complete. Back at A after 4800 ticks."
        check_route(bench, False)
        check_route(forest, True)
        for log, route in ((bench, True), (forest, False), (forest.replace("4800", "1200"), True)):
            with self.assertRaisesRegex(ValueError, "route"):
                check_route(log, route)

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

    def test_separate_loading_first_lap_and_warm_pipeline_work(self):
        self.header.extend(["PSO/GraphicsPSOHitch", "PSO/ComputePSOHitch", "TextureStreaming/WantedMips"])
        self.rows[0].extend([6, 40, 0])
        for row in self.rows[1:]:
            row.extend([0, 0, 12.5])
        self.rows.insert(1, ["", 0, 580, 2, 1, 2, 722, -2.475, -80.975, 1, 2, 33])
        self.rows[2][-2] = 3
        report = self.read_report()
        self.assertEqual(report[0]["worst"]["FrameTime"], 1300)
        self.assertEqual(report[0]["first_lap_worst"]["GateStep"], 722)
        self.assertEqual(report[0]["first_lap_worst"]["PSO/ComputePSOHitch"], 2)
        self.assertEqual(report[0]["pso_hitches"], 49)
        self.assertEqual(report[1]["pso_hitches"], 3)
        self.assertEqual(report[1]["peak_wanted_mips_mib"], 12.5)
        self.assertEqual(report[2]["pso_hitches"], 0)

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


REVISION = "a0b1c2d3" * 5
SKY = "LogNorthGateDaylight: Display: North Gate sky: AfterRain\n"


def record(mode="matched site", pieces=113):
    return (
        f"[2026.12.30-03.21.15:533][  0]LogNorthGate: Display: North Gate presentation: "
        f"{mode} ({pieces} placed pieces). Snapshot {REVISION}.\n"
    )


class PresetTests(unittest.TestCase):
    def test_preset_in_private_user_directory(self):
        for quality in (0, 3):
            with self.subTest(quality=quality), tempfile.TemporaryDirectory() as tmp:
                out = Path(tmp)
                prepare_preset(out, quality)
                f = out / "Saved" / "Config" / "Linux" / "GameUserSettings.ini"
                data = f.read_text()
                self.assertIn("[ScalabilityGroups]\nsg.ResolutionQuality=100\n", data)
                self.assertIn("[/Script/Engine.GameUserSettings]\nVersion=5", data)
                for name in QUALITY_GROUPS:
                    self.assertIn(f"sg.{name}Quality={quality}\n", data)
                with self.assertRaises(FileExistsError):
                    prepare_preset(out, 3 - quality)
                self.assertEqual(f.read_text(), data)

    def test_verify_boot_and_run(self):
        for quality in (0, 3):
            boot = "".join(
                f"LogConfig: Applying CVar settings from Section [{name}Quality@{quality}] File [Scalability]\n"
                for name in QUALITY_GROUPS
            )
            renderer = "LogVulkanRHI: Starting Vulkan Profile check\n"
            values = {"r.ScreenPercentage": 100, "r.VSync": 0, "t.MaxFPS": 0, "r.DynamicRes.OperationMode": 0}
            values.update({f"sg.{name}Quality": quality for name in QUALITY_GROUPS})
            run = "".join(f'[  0]{key} = "{value}"\n' for key, value in values.items())
            check_preset(boot + renderer + run, quality)
            for log in (
                renderer + boot + run, boot + run, boot + renderer, boot + renderer + run.replace("100", "75"),
                boot.replace(f"ShadowQuality@{quality}", "ShadowQuality@1") + renderer + run,
                boot + renderer + run + '[  1]sg.TextureQuality = "2"\n',
            ):
                with self.assertRaises(ValueError):
                    check_preset(log, quality)


RAIN = (
    record(pieces=215) + SKY.replace("AfterRain", "Overcast")
    + "LogNorthGateDaylight: Display: North Gate time: Night, haze x1.00, exposure offset +0.00.\n"
    + "LogNorthGateWeather: Display: North Gate weather: Rain (25 animated, 13 surfaces, 1152 x 512 cover).\n"
    + 'LogInit: Texture streaming: Enabled\n[  0]r.TextureStreaming = "1"\n'
    + '[  0]r.ShadowQuality = "5"\n[  0]r.Lumen.DiffuseIndirect.Allow = "1"\n'
    + '[  0]r.Lumen.Reflections.Allow = "1"\n'
)


class SceneTests(unittest.TestCase):
    def test_night_rain_holds_all_three_controls(self):
        config = check_conditions(RAIN, "night-rain", None, False, False)
        self.assertEqual((config["time"], config["sky"], config["weather"]), ("Night", "Overcast", "Rain"))
        for bad in (RAIN.replace("Night", "Dawn"), RAIN.replace("x1.00", "x1.20"),
                    RAIN.replace("+0.00", "+0.25"), RAIN.replace("Rain", "Dry"),
                    RAIN + "LogNorthGateWeather: Display: Weather change: Clearing.\n"):
            with self.assertRaises(ValueError):
                check_conditions(bad, "night-rain", None, False, False)

    def test_controls_require_evidence(self):
        for control, changed in (
            ("foliage", RAIN + "LogNorthGateWeather: Display: Hidden plant instances: 18518.\n"),
            ("streaks", RAIN + "LogNorthGateWeather: Display: Hidden rain streaks.\n"),
            ("rain", RAIN.replace("Rain", "Dry")),
            ("shadows", RAIN + '[  0]r.ShadowQuality = "0"\n'),
            ("gi", RAIN + '[  0]r.Lumen.DiffuseIndirect.Allow = "0"\n'),
            ("streaming", RAIN.replace("Enabled", "Disabled") + '[  0]r.TextureStreaming = "0"\n'),
        ):
            with self.subTest(control=control):
                data = check_conditions(changed, "night-rain", control, False, False)
                self.assertEqual(data["without"], control)
                with self.assertRaises(ValueError):
                    check_conditions(RAIN, "night-rain", control, False, False)
                with self.assertRaises(ValueError):
                    check_conditions(changed, "night-rain", None, False, False)

    def test_diagnostics_are_opt_in(self):
        for enabled in (False, True):
            flags, commands = scene_arguments("day", None, True, False, diagnostics=enabled)
            self.assertEqual("-LogCmds=LogPSOHitching Verbose" in flags, enabled)
            self.assertEqual("r.GPUCsvStatsEnabled 1" in commands, enabled)
            self.assertIn("-NorthGateWeather=Dry", flags)

    def test_distinguish_the_two_single_controls_from_their_overlap(self):
        both = "foliage+shadows"
        flags, commands = scene_arguments("night-rain", both, False, False)
        self.assertIn("-NorthGateNoFoliage", flags)
        self.assertEqual(commands, ["r.ShadowQuality 0"])
        plants = "LogNorthGateWeather: Display: Hidden plant instances: 18518.\n"
        shadows = '[  0]r.ShadowQuality = "0"\n'
        data = check_conditions(RAIN + plants + shadows, "night-rain", both, False, False)
        self.assertEqual(data["hidden_plants"], 18518)
        for incomplete in (RAIN, RAIN + plants, RAIN + shadows):
            with self.assertRaises(ValueError):
                check_conditions(incomplete, "night-rain", both, False, False)
        with self.assertRaises(ValueError):
            scene_arguments("night-rain", both, False, True)

    def test_do_not_profile_an_absent_feature(self):
        for scene, control, low, grey in (("day", "rain", False, False), ("after-rain", "streaks", True, False),
                                          ("night-rain", "gi", True, False), ("day", "foliage", False, True)):
            with self.assertRaises(ValueError):
                scene_arguments(scene, control, low, grey)
        flags, commands = scene_arguments("night-rain", "rain", True, False)
        self.assertIn("-NorthGateWeather=Dry", flags)
        self.assertIn("-NorthGateSky=Overcast", flags)
        self.assertEqual(commands, [])


class PresentationTests(unittest.TestCase):
    def test_explicit_control_and_site(self):
        for greybox, mode, count in [(False, "matched site", 113), (True, "forced greybox", 0)]:
            data = check_presentation(record(mode, count) + SKY, greybox)
            self.assertEqual(data, {"presentation": mode, "pieces": count, "snapshot": REVISION, "sky": "AfterRain"})

    def test_reject_fallback_or_wrong_mode(self):
        for greybox in (True, False):
            with self.assertRaises(ValueError):
                check_presentation(record("full greybox", 0) + SKY, greybox)
        for log, control in [(record(), True), (record("forced greybox", 0), False), (record(pieces=0), False)]:
            with self.assertRaises(ValueError):
                check_presentation(log + SKY, control)

    def test_require_one_valid_snapshot(self):
        for log in ("", record() * 2, record().replace(REVISION, "unknown")):
            with self.assertRaises(ValueError):
                check_presentation(log + SKY, False)

    def test_reject_missing_or_changed_sky(self):
        wrong = SKY.replace("AfterRain", "Overcast")
        for skies in ("", wrong, SKY + wrong + SKY):
            with self.assertRaises(ValueError):
                check_presentation(record() + skies, False)


if __name__ == "__main__":
    unittest.main()
