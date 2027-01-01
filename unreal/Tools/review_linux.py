#!/usr/bin/env python3
"""Measure a packaged North Gate build on one physical Linux PC."""

import argparse
import json
import re
import tempfile
from pathlib import Path

from measure_linux import launch

TESTS = [(route, scene) for route in ("forecourt", "forest") for scene in ("day", "day-rain", "night-rain")]


def hardware(log):
    """Report the Vulkan device actually selected, without the user's command line."""
    def value(pattern):
        found = re.findall(pattern, log)
        if len(set(found)) != 1:
            raise ValueError(f"Missing or ambiguous hardware field {pattern}. Check game.log")
        return found[0].strip()

    if "Vulkan RHI ShaderPlatform for SM6: VULKAN_SM6." not in log:
        raise ValueError("This test needs Vulkan SM6")
    if value(r"Selected VkPresentModeKHR mode (\w+)") != "VK_PRESENT_MODE_IMMEDIATE_KHR":
        raise ValueError("The display did not allow immediate presentation")
    return {
        "engine": value(r"LogInit: Engine Version: (\d+\.\d+\.\d+)"),
        "gpu": value(r"LogVulkanRHI: Display: - DeviceName: (.+)"),
        "driver": value(r"LogVulkanRHI: Display: - driverInfo: (.+)"),
        "vendor": value(r"LogVulkanRHI: Display: - API=.+ VendorId=0x([a-fA-F0-9]+)").lower().zfill(4),
        "device": value(r"DeviceID=0x([a-fA-F0-9]+) Type=VK_PHYSICAL_DEVICE_TYPE_DISCRETE_GPU").lower().zfill(4),
    }


def limits(row, machine):
    """Only grade measured limits. Device qualification is a separate review."""
    low = row["quality"] == "Low"
    p95, p99, ram, vram = (33.3, 66.7, 6, 5) if low else (16.7, 33.3, 8, 12)
    issues = []
    if not row["runs"][0].get("first_lap_worst"):
        issues.append("Missing first lap sample")
    for minute in (1, 2, 3):
        _, a, b = row["runs"][minute]["p50_p95_p99_ms"]
        for name, actual, target in (("p95", a, p95), ("p99", b, p99)):
            if actual > target:
                issues.append(f"Minute {minute} {name} exceeded {target} ms")
    if not row["peak_rss_kib"]:
        issues.append("Missing process memory")
    elif row["peak_rss_kib"] > ram * 1024**2:
        issues.append(f"Process RAM exceeded {ram} GiB")
    monitor = row["monitor"]
    if not monitor or any(monitor[k] != machine[k] for k in ("vendor", "device")):
        issues.append("Missing VRAM meter or wrong GPU")
    elif (row["idle_vram_mib"] is None or not row["peak_vram_mib"]
          or row["vram_samples"] < row["sample_seconds"] * 9
          or not 0 <= row["idle_vram_mib"] <= monitor["total_mib"]
          or not 0 < row["peak_vram_mib"] <= monitor["total_mib"]):
        issues.append("Incomplete VRAM sampling")
    elif row["peak_vram_mib"] > vram * 1024:
        issues.append(f"Device VRAM exceeded {vram} GiB")
    return issues


def save_results(out, revision, machine, rows):
    """Update both reports after each trip. Keep logs, paths and caches local."""
    if ([(r["route"], r["scene"]) for r in rows] != TESTS[:len(rows)]
            or len({(r["quality"], r["snapshot"], r["pieces"], r["window"]) for r in rows}) != 1):
        raise ValueError("Inconsistent route, scene, snapshot, quality or window mode")
    results = []

    def reading(value):
        return "?" if value is None else value

    capacity = (rows[0]["monitor"] or {}).get("total_mib", "?")
    lines = [
        f"North Gate {rows[0]['quality']}   |   {len(rows)}/{len(TESTS)} trips   |   1920 x 1080 {rows[0]['window']}",
        f"Voxilian {revision}   UE {machine['engine']}",
        f"{machine['cpu']}   RAM visible to Linux {machine['system_ram_kib']} KiB",
        f"{machine['gpu']}   Driver {machine['driver']}   Meter capacity {capacity} MiB",
        "Check the physical PC and visibility separately. These limits apply only to this run.",
        "", "Warm minutes 1 / 2 / 3      p95 ms                     p99 ms",
    ]
    for row in rows:
        issues = limits(row, machine)
        entry = row.copy()
        entry.pop("profile")
        entry["issues"] = issues
        results.append(entry)
        times = [row["runs"][i]["p50_p95_p99_ms"] for i in (1, 2, 3)]
        values = [" / ".join(f"{t[i]:5.2f}" for t in times) for i in (1, 2)]
        lines.append(f"{row['route']:10} {row['scene']:12}   {values[0]}    {values[1]}")
        first = row["runs"][0].get("first_lap_worst")
        first_ms = f"{first['FrameTime']:.1f}" if first else "?"
        warm_ms = max(row["runs"][i]["worst"]["FrameTime"] for i in (1, 2, 3))
        lines.append(f"  Start {row['launch_seconds']:.2f} s   Longest frame on first lap / warm "
                     f"{first_ms} / {warm_ms:.1f} ms")
        ram = f"{row['peak_rss_kib'] / 1024**2:.2f}" if row["peak_rss_kib"] else "?"
        lines.append(f"  Game RAM {ram} GiB   Device VRAM idle / peak "
                     f"{reading(row['idle_vram_mib'])} / {reading(row['peak_vram_mib'])} MiB")
        lines.extend(f"  * {issue}" for issue in issues)
    data = {
        "revision": revision, "machine": machine, "complete": len(rows) == len(TESTS),
        "measurements": results,
    }
    (out / "results.json").write_text(json.dumps(data, indent=2, allow_nan=False) + "\n")
    (out / "results.txt").write_text("\n".join(lines) + "\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("quality", choices=["Epic", "Low"])
    parser.add_argument("--fullscreen", action="store_true", help="use a 1920 x 1080 desktop without window borders")
    parser.add_argument("--gpu", type=int, default=0, help="NVIDIA index for sampling VRAM")
    parser.add_argument("--out", type=Path, help="new directory for measurements")
    args = parser.parse_args()
    kit = Path(__file__).resolve().parent
    binary = kit.parent / "Voxilian/Binaries/Linux/Voxilian"
    if not binary.is_file():
        parser.error(f"Cannot find {binary}")
    revision = (kit / "revision.txt").read_text().strip()
    if args.out:
        out = args.out.resolve()
        if out.exists():
            parser.error("--out must be a new directory")
        out.mkdir(parents=True)
    else:
        results = kit.parent / "Results"
        results.mkdir(exist_ok=True)
        out = Path(tempfile.mkdtemp(prefix=args.quality + "-", dir=results))

    print(f"Saving measurements in {out}", flush=True)
    rows = []
    computer = {
        "cpu": re.search(r"^model name\s*:\s*(.+)", Path("/proc/cpuinfo").read_text(), re.M)[1].strip(),
        "system_ram_kib": int(re.search(r"^MemTotal:\s+(\d+)", Path("/proc/meminfo").read_text(), re.M)[1]),
    }
    gpu = None
    for i, (route, scene) in enumerate(TESTS, 1):
        print(f"[{i}/{len(TESTS)}] {args.quality} {route} {scene} (about 4 min)", flush=True)
        directory = out / f"{route}-{scene}"
        try:
            row = launch(binary, directory, args.quality == "Low", args.gpu, False, route == "forest",
                         scene=scene, fullscreen=args.fullscreen)
            (directory / "summary.json").write_text(json.dumps(row, indent=2) + "\n")
            device = hardware((directory / "game.log").read_text(errors="replace"))
            if gpu is not None and device != gpu:
                raise ValueError("The rendering device or driver changed between launches")
            gpu = device
            rows.append(row)
            save_results(out, revision, {**computer, **gpu}, rows)
            for issue in limits(row, gpu):
                print("  *", issue, flush=True)
        except (OSError, ValueError, RuntimeError) as error:
            parser.error(f"{directory.name} stopped. {error}")
    print((out / "results.txt").read_text())
    print(f"Review or share {out / 'results.json'}")


if __name__ == "__main__":
    main()
