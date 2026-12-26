"""Exercise the independent checker with an actual isolated test record."""

import tempfile
import unittest
from copy import deepcopy
from hashlib import sha256
from pathlib import Path

import capacity

EXAMPLE = Path(__file__).with_name("testdata") / "mixed.jsonl"


class CapacityTests(unittest.TestCase):
    def setUp(self):
        self.raw, self.sample = next(capacity.records(EXAMPLE))
        self.w = self.sample["Measured"]["Server"]

    def test_round_trip(self):
        self.assertEqual(capacity.validate(self.sample), [])
        with tempfile.TemporaryDirectory() as d:
            log = Path(d) / "trial.log"
            record = b"VOXILIAN_RESULT " + sha256(self.raw).hexdigest().encode() + b" " + self.raw
            log.write_bytes(b"fixture start\n" + record + b"\n--- PASS: TestCapacityPG (20s)\nPASS\n")
            self.assertEqual(list(capacity.records(log)), [(self.raw, self.sample)])
            self.assertEqual(capacity.envelope(self.raw), EXAMPLE.read_bytes())
            for bad in [
                record,
                record + b"\n--- FAIL: TestCapacityPG (20s)\nFAIL\n",
                log.read_bytes().replace(b"mixed", b"fixed"),
                log.read_bytes() * 2,
            ]:
                log.write_bytes(bad)
                with self.assertRaises(ValueError):
                    list(capacity.records(log))

    def test_failed_go_log(self):
        raw = self.raw.replace(b'"Phase":"complete"', b'"Phase":"measured"')
        raw = raw.replace(b'"Problems":[]', b'"Problems":["measured interrupted"]')
        with tempfile.TemporaryDirectory() as d:
            log = Path(d) / "failed.log"
            log.write_bytes(
                b"VOXILIAN_RESULT "
                + sha256(raw).hexdigest().encode()
                + b" "
                + raw
                + b"\n--- FAIL: TestCapacityPG (20s)\nFAIL\nFAIL\tpackage\t20s\nFAIL\n"
            )
            rows = list(capacity.records(log))
            self.assertEqual(len(rows), 1)
            self.assertEqual(capacity.validate(rows[0][1]), ["measured interrupted"])
            self.assertIn("INCOMPLETE", capacity.summary(rows[0][1]))

    def test_input_hashes(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            for name in ("seed/a", "seed/b", "migrations/1.sql", "world.toml"):
                path = root / name
                path.parent.mkdir(exist_ok=True)
                path.write_bytes(b"abc")

            def expected(names):
                line = sha256(b"abc").hexdigest()
                return sha256("".join(f"{line}  {name}\n" for name in names).encode()).hexdigest()

            hashes = {
                "WorldSHA256": sha256(b"abc").hexdigest(),
                "SeedSHA256": expected(["seed/a", "seed/b"]),
                "MigrationsSHA256": expected(["migrations/1.sql"]),
            }
            capacity.check_inputs(root, hashes)
            (root / "seed/a").write_bytes(b"xyz")
            with self.assertRaises(ValueError):
                capacity.check_inputs(root, hashes)

    def test_revision(self):
        for version in ["abc", "A" * 40, "0" * 40]:
            doc = deepcopy(self.sample)
            doc["Build"]["Revision"] = version
            with self.assertRaises(ValueError):
                capacity.validate(doc)
        with self.assertRaises(ValueError):
            capacity.validate(self.sample, "a" * 40)
        self.sample["Build"]["Modified"] = True
        with self.assertRaises(ValueError):
            capacity.validate(self.sample)

    def test_driver_and_postgres(self):
        doc = self.sample
        doc["Version"] = 2
        with self.assertRaises((ValueError, KeyError)):
            capacity.validate(doc)
        doc["Host"].update(DriverCPUs="0-1,6-31", OnlineCPUs="0-31", LogicalCPUs=28, DriverProcs=28)
        for stage in ("Admission", "Warmup", "Measured"):
            for name in ("Driver", "Postgres"):
                u = deepcopy(doc[stage]["Usage"])
                doc[stage][name] = {k: u[k] for k in ("Seconds", "CPUSeconds", "Cores", "MemoryPeak")}
        self.assertEqual(capacity.validate(doc), [])
        self.assertIn("driver", capacity.summary(doc))
        self.assertIn("PG", capacity.summary(doc))
        for stage, name, value in [
            ("Host", "DriverCPUs", "0-31"),
            ("Host", "DriverCPUs", "0-1,6-31,0"),
            ("Host", "DriverCPUs", "1-0,6-31"),
            ("Host", "OnlineCPUs", "0-1,6-31"),
            ("Host", "OnlineCPUs", "0-29"),
            ("Admission", "Driver", {}),
            ("Warmup", "Postgres", {}),
            ("Measured", "Postgres", {"CPUSeconds": 0}),
            ("Measured", "Postgres", {"Cores": 2.5}),
            ("Measured", "Driver", {"Seconds": 0.1}),
            ("Measured", "Driver", {"MemoryPeak": 1}),
            ("Measured", "Driver", {"Cores": float("inf")}),
        ]:
            with self.subTest(stage=stage, name=name, value=value):
                bad = deepcopy(doc)
                if value and isinstance(value, dict):
                    bad[stage][name].update(value)
                else:
                    bad[stage][name] = value
                with self.assertRaises((ValueError, KeyError)):
                    capacity.validate(bad)
        doc["Version"] = 1
        with self.assertRaises(ValueError):
            capacity.validate(doc)

    def test_bad_windows(self):
        for path, value in [
            ("Plan.Players", 0),
            ("Phase", "warmup"),
            ("Database.Fsync", "off"),
            ("Limits.MemoryBytes", 1),
            ("Host.DriverProcs", 0),
            ("Measured.ScrapeEnd", 0),
            ("Admission.Latency", []),
            ("Warmup.Server.Seconds", 0),
            ("Measured.Server.TickHz", 20.5),
            ("Measured.Server.TickP99OK", False),
            ("Measured.Server.Missed", 200),
            ("Measured.Server.Counters.voxilian_ws_frames_total/in/102", 55),
            ("Measured.Server.Counters.voxilian_ws_frame_bytes_total/out/205", 10),
            ("Measured.Server.Counters.voxilian_fanout_movement_drops_total", 1),
            ("Measured.Server.Counters.voxilian_persistence_total/checkpoint/ok", 0),
            ("Measured.Server.Counters.voxilian_tick_overruns_total", 500),
            ("Measured.Server.Start.Sessions", 1),
            ("Measured.Server.Out.Entities", 1),
            ("Measured.Server.Histograms.voxilian_tick_work_seconds.Count", 1),
            ("Measured.Server.Histograms.voxilian_tick_work_seconds.Upper", []),
            ("Measured.Server.Histograms.vox_saver_lag_seconds/character.Cumulative", [0]),
            ("Measured.Usage.Cores", 3),
            ("Measured.Usage.MemoryPeak", 1),
            ("Measured.Activity.Balances", 0),
            ("Measured.Activity.Movement.Attempted", 0),
            ("Measured.Activity.Steps", 0),
            ("Audit.Banked", 999999),
            ("Audit.Live", 1),
            ("Audit.Ledger", 0),
            ("Audit.Withdrawals", -1),
            ("Drain", 0),
            ("Measured.Server.Histograms.voxilian_tick_work_seconds.Sum", float("nan")),
        ]:
            with self.subTest(path=path):
                bad = deepcopy(self.sample)
                owner = bad
                *parents, field = path.split(".")
                for name in parents:
                    owner = owner[name]
                owner[field] = value
                with self.assertRaises(ValueError):
                    capacity.validate(bad)

    def test_missing_unused_counter(self):
        del self.w["Counters"]["voxilian_ws_frames_total/out/unknown"]
        with self.assertRaises(ValueError):
            capacity.validate(self.sample)

    def test_retain_expected_failure(self):
        key = "voxilian_fanout_movement_drops_total"
        self.w["Counters"][key] = 2
        self.sample["Problems"] = [f"measured {key} increased by 2"]
        self.assertEqual(capacity.validate(self.sample), self.sample["Problems"])

    def test_rank(self):
        h = {"Count": 101, "Upper": [1, 2], "Cumulative": [99, 100]}
        self.assertEqual(capacity.percentile(h, 99), 2)
        self.assertIsNone(capacity.percentile(h, 100))
        self.assertIsNone(capacity.percentile({"Count": 0}, 99))


if __name__ == "__main__":
    unittest.main()
