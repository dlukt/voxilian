"""Check an isolated TestCapacityPG log or a saved JSON Lines archive.

Exit 0 for passing evidence, 1 for reported failures, 2 for invalid data.
The SHA-256 covers the exact Go JSON bytes. It detects accidental edits
and truncation. It cannot prove who ran a test or where it ran.
"""

import argparse
import hashlib
import json
import math
import re
import sys
from datetime import datetime
from pathlib import Path


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def envelope(raw):
    digest = hashlib.sha256(raw).hexdigest().encode()
    return b'{"sha256":"' + digest + b'","report":' + raw + b"}\n"


def unique(fields):
    result = dict(fields)
    require(len(fields) == len(result), "duplicate JSON field")
    return result


def decode(raw):
    doc = json.loads(raw, object_pairs_hook=unique)
    require(isinstance(doc, dict) and isinstance(doc.get("Problems"), list), "report structure")
    return doc


def records(path):
    if path.suffix == ".jsonl":
        with path.open("rb") as f:
            found = False
            for line in f:
                found = True
                raw = line.partition(b'","report":')[2][:-2]
                require(envelope(raw) == line, "invalid archive checksum or framing")
                yield raw, decode(raw)
            require(found, "empty archive")
        return
    results, endings, footers = [], [], []
    with path.open("rb") as f:
        for line in f:
            if line.startswith(b"VOXILIAN_RESULT "):
                _, checksum, raw = line.rstrip(b"\n").split(b" ", 2)
                require(hashlib.sha256(raw).hexdigest().encode() == checksum, "invalid log checksum")
                results.append(raw)
            if re.match(rb"^--- (PASS|FAIL): TestCapacityPG \(", line):
                endings.append(line.startswith(b"--- PASS"))
            if line in (b"PASS\n", b"FAIL\n"):
                footers.append(line == b"PASS\n")
    # The go command adds a second FAIL after the package summary.
    if footers == [False, False]:
        footers.pop()
    require(len(results) == len(endings) == len(footers) == 1, "incomplete or repeated trial")
    doc = decode(results[0])
    require(endings == footers == [not doc["Problems"]], "test status and evidence disagree")
    yield results[0], doc


def count(v):
    return type(v) is int and 0 <= v < 2**53


def finite(v):
    return type(v) in (float, int) and math.isfinite(v) and v >= 0


def percentile(histogram, p):
    n = histogram["Count"]
    if n:
        rank = (n * p + 99) // 100
        for upper, freq in zip(histogram["Upper"], histogram["Cumulative"]):
            if freq >= rank:
                return upper
    return None


TICK = "voxilian_tick_work_seconds"
OVERRUN = "voxilian_tick_overruns_total"
SAVE = "vox_saver_lag_seconds/character"
AGGREGATES = ("character", "item", "bank")
ACK = "vox_outbound_ack_lag_messages"
INGRESS = "voxilian_sim_ingress_depth"
CHECKPOINT = "voxilian_persistence_total/checkpoint/ok"
FRAMES = "voxilian_ws_frames_total/"
BYTES = "voxilian_ws_frame_bytes_total/"
CODES = {"in": ["unknown", *range(100, 128)], "out": ["unknown", *range(200, 222)]}


def powers(start, n):
    return [start * 2**i for i in range(n)]


CEILINGS = {ACK: 1024, INGRESS: 256}
BUCKETS = {
    TICK: [
        0.00005,
        0.0001,
        0.00025,
        0.0005,
        0.001,
        0.002,
        0.005,
        0.01,
        0.015,
        0.02,
        0.025,
        0.03,
        0.035,
        0.04,
        0.045,
        0.05,
        0.06,
        0.075,
        0.1,
        0.25,
        0.5,
        1,
    ],
    ACK: powers(1, 21),
    INGRESS: [0, 1, 2, 4, 8, 16, 32, 64, 128, 192, 240, 256],
    **{"vox_saver_lag_seconds/" + k: powers(0.25, 12) for k in AGGREGATES},
}
for lane in ("critical", "state"):
    for unit, base, cap in [("bytes", 1024, 262144), ("messages", 1, 1024)]:
        key = f"vox_outbound_queue_depth_{unit}/{lane}"
        BUCKETS[key] = powers(base, 17)
        CEILINGS[key] = cap


def expected_counters():
    keys = {
        OVERRUN,
        "voxilian_tick_held_total",
        "voxilian_fanout_movement_drops_total",
        "vox_outbound_state_coalesced_total",
    }
    for family, labels in {
        "voxilian_sim_ingress": "accepted stopped full canceled",
        "vox_session_drops": "critical_queue_saturated reliable_enqueue_timeout write_timeout ack_lag",
        "vox_outbound_state_drops": "evicted saturated closed",
        "voxilian_movement_anomalies": "non_finite_candidate excess_displacement invalid_candidate",
        "voxilian_store_stale_revision": " ".join(AGGREGATES),
    }.items():
        keys.update(f"{family}_total/{label}" for label in labels.split())
    keys.update(f"voxilian_ws_errors_total/{i}" for i in ["unknown", *range(1, 14)])
    for op in [
        "checkpoint",
        "save_now",
        "retirement",
        "change",
        "transfer",
        "trade",
        "death",
        "penalty",
        "portal",
        "mob_kill",
        "release",
    ]:
        keys.update(f"voxilian_persistence_total/{op}/{result}" for result in ("ok", "failed"))
    for d, codes in CODES.items():
        keys.update(f"{k}{d}/{i}" for k in (FRAMES, BYTES) for i in codes)
    return keys


EXPECTED = expected_counters()


def check_histogram(name, h):
    n, total, freq = h["Count"], h["Sum"], h["Cumulative"]
    bounds = BUCKETS[name]
    require(h["Upper"] == bounds and len(freq) == len(bounds), name + " buckets")
    require(count(n) and finite(total) and (n > 0 or total == 0), name + " observations")
    require(all(count(x) and x <= n for x in freq) and sorted(freq) == freq, name + " frequency")
    low = high = 0
    prev, seen = 0, 0
    for limit, current in zip(bounds, freq):
        low += prev * (current - seen)
        high += limit * (current - seen)
        prev, seen = limit, current
    low += prev * (n - seen)
    # Sums result from subtracting successive float64 counters.
    require(total + 1e-6 >= low and (n > seen or total <= high + 1e-6), name + " inconsistent sum")


def check_frames(c, out, seconds):
    values = {}
    for d, codes in CODES.items():
        for op in codes:
            key = f"{d}/{op}"
            size, n = c[BYTES + key], c[FRAMES + key]
            require(12 * n <= size <= 65536 * n, key + " byte count")
            if d == "out":
                values[op] = size
    total = sum(values.values())
    entities = sum(values[op] for op in range(203, 207))
    for k, expected in {
        "Total": total,
        "Entities": entities,
        "Terrain": values[218],
        "Ready": values[219],
        "Listings": values[220],
    }.items():
        require(count(out[k]) and out[k] == expected, "egress " + k)
    for k, amount in [("BytesPerSecond", total), ("EntityBytesPerSecond", entities)]:
        require(finite(out[k]) and math.isclose(out[k], amount / seconds), k)


def check_usage(u, seconds):
    for k in ("CPUSeconds", "Cores", "QuotaPercent", "Seconds"):
        require(finite(u[k]) and u[k] > 0, "missing " + k)
    require(u["Seconds"] >= seconds, "resources measured for shorter interval")
    require(math.isclose(u["Cores"], u["CPUSeconds"] / u["Seconds"]), "CPU rate")
    require(math.isclose(u["QuotaPercent"], u["Cores"] * 50), "quota usage")
    for k in (
        "Periods",
        "ThrottledPeriods",
        "ThrottledUS",
        "MemoryStart",
        "MemoryEnd",
        "MemoryPeak",
        "MaxEvents",
        "OOM",
        "Killed",
    ):
        require(count(u[k]), k)
    require(u["ThrottledPeriods"] <= u["Periods"], "throttling periods")
    require(0 < max(u["MemoryStart"], u["MemoryEnd"]) <= u["MemoryPeak"], "memory peak")
    return u["MaxEvents"] + u["OOM"] + u["Killed"]


def check_window(stage, plan, name):
    """Check internal consistency first. Then independently classify saturation."""
    w, u, players = stage["Server"], stage["Usage"], plan["Players"]
    c, h, seconds = w["Counters"], w["Histograms"], w["Seconds"]
    require(finite(seconds) and seconds > 0, "window duration")
    for k in ("ScrapeStart", "ScrapeEnd"):
        require(count(stage[k]) and 0 < stage[k] < seconds * 2e9, k)
    pressure = check_usage(u, seconds)
    for k in ["Start", "End"]:
        g = w[k]
        require(
            count(g["Sessions"])
            and count(g["FanoutDepth"])
            and g["FanoutDepth"] <= g["FanoutCapacity"] == 1024,
            "queue gauges",
        )
    require(c.keys() == EXPECTED and all(count(v) for v in c.values()), "counter schema")
    require(h.keys() == BUCKETS.keys(), "histogram schema")
    for k, row in h.items():
        check_histogram(k, row)
    n = h[TICK]["Count"]
    require(n and math.isclose(n / seconds, w["TickHz"]), "tick throughput")
    require(w["Missed"] == max(0, math.floor(20 * seconds + 0.5) - n), "missed ticks")
    require(w["CadenceOK"] is (n + 1 >= 0.99 * (20 * seconds)), "cadence result")
    require(w["TickP99OK"] is (c[OVERRUN] <= n // 100), "strict tick p99 result")
    check_frames(c, w["Out"], seconds)
    if plan["Mode"] == "procedural":
        require(not w["Out"]["Terrain"], "seeded world streamed terrain")

    bad = []
    for k, v in c.items():
        if not v:
            continue
        if (
            k in ("voxilian_fanout_movement_drops_total", "voxilian_tick_held_total")
            or k.startswith(
                (
                    "vox_session_drops_total/",
                    "vox_outbound_state_drops_total/",
                    "voxilian_ws_errors_total/",
                    "voxilian_movement_anomalies_total/",
                    "voxilian_store_stale_revision_total/",
                )
            )
            or (k.startswith("voxilian_sim_ingress_total/") and not k.endswith("/accepted"))
            or k.endswith(("/failed", "/unknown"))
        ):
            bad.append(f"{k} increased by {v}")

    if name == "admission":
        require(
            len(stage["Latency"]) == players
            and count(stage["Elapsed"])
            and 0 < stage["Elapsed"] <= seconds * 1e9
            and all(count(v) and 0 < v <= stage["Elapsed"] for v in stage["Latency"]),
            "login times",
        )
        if w["Start"]["Sessions"] != 0 or w["End"]["Sessions"] != players:
            bad.append("incorrect session count during entry")
        terrain = 196 if plan["Mode"] == "classic" else 0
        for key, each in [
            ("in/100", 1),
            ("out/200", 1),
            ("out/217", 1),
            ("out/203", 49),
            ("out/218", terrain),
            ("out/219", 1),
        ]:
            v = c[FRAMES + key]
            if v != each * players:
                bad.append(f"entry {key} got {v} expected {each * players}")
        if pressure:
            bad.append("memory pressure")
    else:
        if w["Start"]["Sessions"] != players or w["End"]["Sessions"] != players:
            bad.append("unexpected session count")
        if max(w["Start"]["FanoutDepth"], w["End"]["FanoutDepth"]) == 1024:
            bad.append("fanout queue full or wrong capacity")
        if pressure:
            bad.append("memory pressure or process kill")
        if not w["CadenceOK"]:
            bad.append("tick cadence below 99 percent")
        if not w["TickP99OK"]:
            bad.append("tick p99 reached 50 ms or was unavailable")
        if not c[FRAMES + "out/205"] or w["Out"]["Ready"] or not w["Out"]["Entities"]:
            bad.append("missing live AOI traffic or unexpected entry")
        if not c["voxilian_sim_ingress_total/accepted"]:
            bad.append("missing simulation inputs")
        if name == "measured":
            if not c[CHECKPOINT]:
                bad.append("missing checkpoint")
            if not h[SAVE]["Count"]:
                bad.append("missing saver acknowledgements")
        for k, ceiling in CEILINGS.items():
            maximum = percentile(h[k], 100)
            if maximum is None or maximum > ceiling:
                bad.append("missing or excessive queue sample " + k)
        bad.extend(activity(stage, plan, name))
    return [name + " " + s for s in bad]


def activity(stage, plan, name):
    seconds = plan["WarmupSeconds"] if name == "warmup" else plan["Seconds"]
    require(stage["Seed"] == (42 if name == "warmup" else 43), "walk seed")
    require(
        stage["ScheduledSeconds"] == seconds
        and stage["Server"]["Seconds"] >= seconds
        and count(stage["Settle"]),
        "scheduled duration",
    )
    n = plan["Players"]
    bankers = (n + 15) // 16
    walkers = n - 4 - bankers
    expected = {
        "Movement": 4 * seconds * walkers,
        "Sparring": (seconds + 1) // 3,
        "Gifts": seconds // 2,
        "Banking": (seconds * bankers + 3) // 4,
    }
    a = stage["Activity"]
    c = stage["Server"]["Counters"]
    require(all(count(v) for k, v in a.items() if k not in expected), "activity totals")
    failures = []
    for k, planned in expected.items():
        row = a[k]
        require(
            all(count(v) for v in row.values())
            and row["Planned"] == planned
            and row["Attempted"] + row["Skipped"] == planned
            and "MaxDelay" in row,
            k + " schedule",
        )
        if row["Skipped"]:
            failures.append("driver missed input slots")
    for k, v in {
        FRAMES + "in/101": a["Renewals"],
        FRAMES + "out/201": a["Renewed"],
        FRAMES + "in/102": a["Movement"]["Attempted"],
        FRAMES + "in/103": a["Swings"],
        FRAMES + "in/109": a["Transfers"],
        FRAMES + "in/117": a["ChatSent"] + a["Balances"],
        "voxilian_persistence_total/change/ok": a["Balances"],
        "voxilian_persistence_total/transfer/ok": a["Transfers"],
    }.items():
        require(c[k] == v, k + " disagrees with client")
    require(a["Walkers"] == walkers, "walker count")
    if min(a["InputEchoes"], a["Steps"]) < walkers or a["Moving"] != walkers:
        failures.append("incomplete movement responses")
    if not a["Movement"]["Skipped"]:
        chats = sum((4 * seconds + 59 - ((-((60 * i) // walkers)) % 60)) // 60 for i in range(walkers))
        require(a["ChatSent"] == chats, "staggered chat count")
    if not a["ChatSent"] or a["ChatSent"] != a["ChatEchoes"] or a["ChatReceived"] <= a["ChatSent"]:
        failures.append("speech missing from sender or peers")
    if (
        not a["Swings"]
        or a["Swings"] != a["Hits"] + a["Misses"]
        or a["Swings"] + a["Rested"] != a["Sparring"]["Attempted"]
    ):
        failures.append("missing combat feedback")
    require(
        a["Balances"] == a["Banking"]["Attempted"]
        and a["Transfers"] == a["Gifts"]["Attempted"]
        and a["Renewals"] == a["Renewed"],
        "unconfirmed operations",
    )
    if seconds >= 390:
        require(a["Renewed"] >= n, "incomplete renewal wave")
    return failures


def check_audit(doc, n):
    audit = doc["Audit"]
    require(all(count(v) for v in audit.values()), "invalid audit")
    gifts, balances = [
        sum(doc[k]["Activity"][operation] for k in ("Warmup", "Measured"))
        for operation in ("Transfers", "Balances")
    ]
    dep, wd = audit["Deposits"], audit["Withdrawals"]
    require(
        audit["Characters"] == n
        and audit["Gifts"] == gifts
        and dep + wd == balances
        and wd <= dep <= wd + (n + 15) // 16,
        "audit operations",
    )
    require(
        audit["Ledger"] == gifts + 2 * dep + wd
        and audit["Instances"] == 2 * n + wd
        and audit["Retired"] == dep
        and audit["Live"] + dep == 2 * n + wd,
        "audit identities",
    )
    require(
        audit["InitialCoins"] == audit["Packed"] + audit["Banked"] == 500 * n + n * (n - 1) // 2, "coin total"
    )
    require(count(doc["Drain"]) and doc["Drain"] > 0, "missing drain")


def stamp(s):
    require(s.endswith("Z"), "UTC timestamp required")
    return datetime.fromisoformat(s)


def check_inputs(root, build):
    def manifest(pattern):
        lines = []
        for f in root.glob(pattern):
            if f.is_file():
                relative = f.relative_to(root).as_posix()
                lines.append((relative, hashlib.sha256(f.read_bytes()).hexdigest()))
        require(lines, "empty input set")
        data = "".join(f"{digest}  {name}\n" for name, digest in sorted(lines))
        return hashlib.sha256(data.encode()).hexdigest()

    require(build["SeedSHA256"] == manifest("seed/**/*"), "seed inputs changed")
    require(build["MigrationsSHA256"] == manifest("migrations/**/*.sql"), "migration inputs changed")
    require(
        build["WorldSHA256"] == hashlib.sha256((root / "world.toml").read_bytes()).hexdigest(),
        "world inputs changed",
    )


def cpu_list(spec):
    ids = set()
    end = -1
    for part in spec.split(","):
        require(re.fullmatch(r"[0-9]{1,5}(?:-[0-9]{1,5})?", part), "CPU list")
        first, _, last = part.partition("-")
        lo, hi = int(first), int(last or first)
        require(end < lo <= hi, "overlapping or reversed CPU range")
        ids.update(range(lo, hi + 1))
        end = hi
    return ids


def check_cost(cost, seconds, previous_peak):
    for k in ("CPUSeconds", "Cores", "Seconds"):
        require(finite(cost[k]) and cost[k] > 0, "missing participant " + k)
    require(cost["Seconds"] >= seconds, "participant measurement too short")
    require(math.isclose(cost["Cores"], cost["CPUSeconds"] / cost["Seconds"]), "participant CPU rate")
    peak = cost["MemoryPeak"]
    require(count(peak) and peak > 0 and peak >= previous_peak, "participant peak reset")
    return peak


def check_identity(doc, revision):
    b = doc["Build"]
    require(
        re.fullmatch("[0-9a-f]{40}", b["Revision"])
        and int(b["Revision"], 16)
        and (revision is None or revision == b["Revision"])
        and b["Modified"] is False,
        "unverified game revision",
    )
    for k in ("BinarySHA256", "WorldSHA256", "SeedSHA256", "MigrationsSHA256"):
        require(re.fullmatch("[0-9a-f]{64}", b[k]) and int(b[k], 16), k)
    host = doc["Host"]
    require(
        b["Go"].startswith("go")
        and b["Arch"]
        and host["CPU"]
        and host["Kernel"]
        and host["RAMKiB"] > 0
        and host["LogicalCPUs"] >= 2
        and host["DriverProcs"] > 0,
        "build and host",
    )
    limits = doc["Limits"]
    cpus = limits["CPUs"]
    require(
        len(cpus) == 2
        and all(count(v) for v in cpus)
        and cpus[0] < cpus[1]
        and len(limits["Physical"]) == len(set(limits["Physical"])) == 2
        and limits["CPUQuotaUS"] == 2 * limits["CPUPeriodUS"] > 0
        and limits["MemoryBytes"] == 2**30
        and limits["SwapBytes"] == 0,
        "game limits",
    )
    if doc["Version"] >= 2:
        online = cpu_list(host["OnlineCPUs"])
        driver = cpu_list(host["DriverCPUs"])
        require(driver <= online and set(cpus) <= online, "offline CPU")
        require(len(driver) == host["LogicalCPUs"], "driver affinity size")
    else:
        require("OnlineCPUs" not in host and "DriverCPUs" not in host, "unexpected affinity on v1")
    db = doc["Database"]
    require(
        db["Version"].startswith("18.")
        and db["VersionNumber"] // 10000 == 18
        and all(db[k] == "on" for k in ["Fsync", "FullPageWrites", "SynchronousCommit"]),
        "database durability",
    )


def validate(doc, revision=None):
    """Distinguish a reported failed trial from damaged or contradictory data."""
    require(
        count(doc["Version"]) and doc["Version"] in (1, 2) and doc["Scenario"] == "mixed",
        "unknown report format",
    )
    p, problems = doc["Plan"], doc["Problems"]
    require(isinstance(problems, list) and all(type(s) is str and s for s in problems), "problem list")
    require(
        p["Mode"] in ("classic", "procedural")
        and doc["WorldVersion"] == 1
        and doc["WorldSeed"] == (257 if p["Mode"] == "procedural" else 0),
        "world",
    )
    for k, lo, hi in [
        ("Players", 8, 512),
        ("Seconds", 10, 86400),
        ("WarmupSeconds", 6, 300),
        ("SnapshotSeconds", 1, min(p["Seconds"], 3600)),
    ]:
        require(count(p[k]) and lo <= p[k] <= hi, k)
    start, finish = stamp(doc["StartedUTC"]), stamp(doc["FinishedUTC"])
    require(start < finish, "time order")
    check_identity(doc, revision)
    if doc["Phase"] != "complete":
        require(
            doc["Phase"] in ("setup", "admission", "warmup", "measured", "drain", "reconciliation")
            and problems,
            "incomplete trial without failure",
        )
        return problems
    expected = []
    previous_peak = 0
    outside_peaks = {"Driver": 0, "Postgres": 0}
    for name in ("Admission", "Warmup", "Measured"):
        stage = doc[name]
        expected.extend(check_window(stage, p, name.lower()))
        begin = stamp(stage["StartedUTC"])
        require(
            start < begin < finish and (finish - begin).total_seconds() + 0.001 >= stage["Server"]["Seconds"],
            "measurement outside trial",
        )
        start = begin
        require(stage["Usage"]["MemoryPeak"] >= previous_peak, "peak reset")
        previous_peak = stage["Usage"]["MemoryPeak"]
        enclosed = stage["Usage"]["Seconds"]
        for source, peak in outside_peaks.items():
            if doc["Version"] == 1:
                require(source not in stage, "unexpected participant on v1")
                continue
            cost = stage[source]
            outside_peaks[source] = check_cost(cost, enclosed, peak)
            enclosed = cost["Seconds"]
    check_audit(doc, p["Players"])
    require(sorted(problems) == sorted(expected), "health gates disagree with evidence")
    return problems


def summary(doc):
    p = doc["Plan"]
    prefix = f"{doc['Build']['Revision'][:9]} {p['Mode']:<10} {p['Players']:>3} players"
    if doc["Phase"] != "complete":
        return f"{prefix} INCOMPLETE during {doc['Phase']}"
    m = doc["Measured"]
    w, u = m["Server"], m["Usage"]
    latencies = sorted(doc["Admission"]["Latency"])
    entry = latencies[(99 * len(latencies) - 1) // 100] / 1e6
    ticks = w["Histograms"][TICK]
    bounds = [percentile(ticks, p) for p in (50, 95, 99)]
    ms = "/".join("overflow" if x is None else f"{1000 * x:g}" for x in bounds)
    save = percentile(w["Histograms"][SAVE], 99)
    lag = "unbounded" if save is None else f"<={save:g}s"
    outside = ""
    if doc["Version"] >= 2:
        outside = f"driver {m['Driver']['Cores']:.2f} cores PG {m['Postgres']['Cores']:.2f} cores "
    return (
        f"{prefix} {'FAIL' if doc['Problems'] else 'PASS'} {w['Seconds']:.2f}s "
        f"entry p99 {entry:.0f}ms {w['TickHz']:.3f}Hz ({ticks['Count']} steps, "
        f"{w['Counters'][OVERRUN]} >=50ms) p50/95/99 bounds {ms}ms "
        f"saver p99 {lag} game {u['Cores']:.2f} cores peak {u['MemoryPeak'] / 2**20:.1f}MiB {outside}"
        f"entity {w['Out']['EntityBytesPerSecond'] / 1e6:.2f}MB/s "
        f"{doc['Audit']['Ledger']} ledger rows {doc['Audit']['InitialCoins']} coins"
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--revision", help="require this exact clean Git revision")
    parser.add_argument(
        "--check-inputs",
        action="store_true",
        help="compare seed, migration and world hashes with this checkout",
    )
    parser.add_argument("--save", type=Path, help="write a new .jsonl archive, excluding unrelated log lines")
    parser.add_argument("inputs", nargs="+", type=Path)
    args = parser.parse_args()
    saved = []
    seen = set()
    failed = False
    try:
        for path in args.inputs:
            for raw, doc in records(path):
                require(doc["StartedUTC"] not in seen, "duplicate trial")
                seen.add(doc["StartedUTC"])
                problems = validate(doc, args.revision)
                if args.check_inputs:
                    check_inputs(Path(__file__).resolve().parents[1], doc["Build"])
                print(summary(doc))
                for issue in problems:
                    print("  " + issue)
                failed |= bool(problems)
                saved.append(envelope(raw))
        if args.save:
            require(args.save.suffix == ".jsonl", "expected .jsonl output")
            with args.save.open("xb") as out:
                out.writelines(saved)
    except (OSError, ValueError, TypeError, KeyError, AttributeError, IndexError, OverflowError) as err:
        print(f"Invalid evidence in {path} ({err})", file=sys.stderr)
        return 2
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
