#!/usr/bin/env python3
"""Profile a packaged North Gate walkthrough on Linux using Unreal's CSV profiler."""

import argparse
import csv
import datetime
import json
import math
import os
import re
import shutil
import subprocess
import tempfile
import time
from pathlib import Path


def percentile(values, p):
    return sorted(values)[math.ceil(p * len(values)) - 1]


def summarize(path):
    # UE writes a second header and free-form metadata at the end of the file.
    # Project only the columns we need. Leave every warm frame in the sample.
    csv.field_size_limit(16 << 20)
    runs = {i: [] for i in range(4)}
    fields = ("FrameTime", "GameThreadTime", "RenderThreadTime", "GPUTime", "GateStep", "GateX", "GateZ")
    with path.open(encoding="utf-8-sig", newline="") as stream:
        rows = csv.reader(stream)
        header = next(rows)
        group = header.index("GateRun")
        # UE omits counters which never fire, e.g. on a cached launch.
        hitches = ("PSO/GraphicsPSOHitch", "PSO/ComputePSOHitch")
        mips = "TextureStreaming/WantedMips"
        optional = (*hitches, "PSO/GraphicsPSOHitchTime", "PSO/ComputePSOHitchTime", mips)
        fields += tuple(name for name in optional if name in header)
        columns = [header.index(name) for name in fields]
        previous = 0
        for row in rows:
            # Late profiler counters can extend the repeated header.
            if row and row[0] == "EVENTS" and row[: len(header)] == header:
                break
            if len(row) <= max(group, *columns):
                raise ValueError(f"Incomplete profiler row {rows.line_num}")
            run = int(float(row[group] or 0))
            if run == 0 and previous == 3:
                # The profiler can flush one last untagged frame after EndCapture.
                continue
            if run not in runs or not previous <= run <= previous + 1:
                raise ValueError(f"Unexpected run {run} at row {rows.line_num}")
            previous = run
            runs[run].append([float(row[i] or 0) for i in columns])

    summary = {}
    for run, samples in runs.items():
        if not samples:
            raise ValueError(f"No data for run {run}")
        durations = [s[0] for s in samples]
        elapsed = sum(durations) / 1000
        if run and (elapsed < 59.9 or not all(math.isfinite(x) and x > 0 for x in durations)):
            raise ValueError(f"Run {run} has incomplete timing data ({elapsed:.3f} s)")
        if run and any(not math.isfinite(x) or x <= 0 for s in samples for x in s[1:4]):
            raise ValueError(f"Run {run} lacks CPU or GPU timing")
        worst = max(range(len(samples)), key=lambda i: durations[i])
        summary[run] = {
            "frames": len(samples),
            "seconds": round(elapsed, 4),
            "p50_p95_p99_ms": [percentile(durations, p) for p in (0.5, 0.95, 0.99)],
            "game_render_gpu_p95_ms": [percentile([s[i] for s in samples], 0.95) for i in (1, 2, 3)],
            "worst_frame": worst,
            "worst": dict(zip(fields, samples[worst])),
        }
        if not run:
            # Loading frames precede the first tagged view. Both routes
            # stay entirely north of Z = 0, even while turning at A.
            lap = [s for s in samples if s[fields.index("GateZ")] < 0]
            if lap:
                summary[run]["first_lap_worst"] = dict(zip(fields, max(lap, key=lambda s: s[0])))
        counts = [fields.index(name) for name in hitches if name in fields]
        if counts:
            summary[run]["pso_hitches"] = sum(s[i] for s in samples for i in counts)
        if mips in fields:
            summary[run]["peak_wanted_mips_mib"] = max(s[fields.index(mips)] for s in samples)
    return summary


def check_presentation(log, greybox, sky="AfterRain"):
    """Keep automatic fallback out of both sides of the comparison."""
    starts = re.findall(
        r"LogNorthGate: Display: North Gate presentation: (.+?) \((\d+) placed pieces\)\. Snapshot ([0-9a-fA-F]{40})\.",
        log,
    )
    expected = "forced greybox" if greybox else "matched site"
    if len(starts) != 1 or starts[0][0] != expected:
        raise ValueError(f"Expected a single {expected} launch. Check the package and game.log")
    presentation, count, snapshot = starts[0]
    if (int(count) == 0) != greybox:
        raise ValueError("Unexpected piece count for " + presentation)
    skies = re.findall(r"LogNorthGateDaylight: Display: North Gate sky: (\w+)", log)
    if skies != [sky]:
        raise ValueError(f"Expected fixed {sky} lighting throughout the run")
    return {"presentation": presentation, "pieces": int(count), "snapshot": snapshot.lower(), "sky": skies[0]}


# Preserve the original damp daylight run for historical comparisons.
# Hold the sun angle, sky, fog and exposure fixed for each control.
SCENES = {
    "after-rain": ("Afternoon", "AfterRain", "AfterRain"),
    "day": ("Afternoon", "AfterRain", "Dry"),
    "day-rain": ("Afternoon", "Overcast", "Rain"),
    "night-rain": ("Night", "Overcast", "Rain"),
}
OMIT_FLAGS = {
    "foliage": "-NorthGateNoFoliage",
    "streaks": "-NorthGateNoStreaks",
    "streaming": "-NoTextureStreaming",
}
OMIT_COMMANDS = {"gi": "r.Lumen.DiffuseIndirect.Allow 0", "shadows": "r.ShadowQuality 0"}


def scene_arguments(scene, without, low, greybox, *, diagnostics=False):
    clock, sky, weather = SCENES[scene]
    if without in ("rain", "streaks") and weather != "Rain":
        raise ValueError("Select day-rain or night-rain for a rain control")
    if without == "gi" and low:
        raise ValueError("Low already disables Lumen diffuse GI")
    omitted = (without or "").split("+")
    if "foliage" in omitted and greybox:
        raise ValueError("The greybox has no forest instances")
    if without == "rain":
        weather = "Dry"
    flags = [f"-NorthGateTime={clock}", f"-NorthGateSky={sky}", f"-NorthGateWeather={weather}"]
    flags.extend(OMIT_FLAGS[name] for name in omitted if name in OMIT_FLAGS)
    commands = [OMIT_COMMANDS[name] for name in omitted if name in OMIT_COMMANDS]
    if diagnostics:
        # Keep extra timing queries and verbose logging out of budget runs.
        flags.append("-LogCmds=LogPSOHitching Verbose")
        commands.extend([
            "r.GPUCsvStatsEnabled 1", "r.GPUCsvStatsEnabled", "r.PSO.RuntimeCreationHitchThreshold",
            "r.PSOPrecaching", "r.PSOPrecache.GlobalShaders", "r.ShaderPipelineCache.Enabled",
        ])
    return flags, commands


def check_conditions(log, scene, without, low, greybox):
    clock, sky, weather = SCENES[scene]
    if without == "rain":
        weather = "Dry"
    site = check_presentation(log, greybox, sky)
    times = re.findall(r"LogNorthGateDaylight: Display: North Gate time: (.+)", log)
    states = re.findall(r"LogNorthGateWeather: Display: (?:North Gate weather|Weather change): (\w+)", log)
    if times != [f"{clock}, haze x1.00, exposure offset +0.00."] or states != [weather]:
        raise ValueError(f"Expected fixed {clock}, {sky}, {weather} at the default fog and exposure")
    plants = re.findall(r"LogNorthGateWeather: Display: Hidden plant instances: (\d+)\.", log)
    streaks = log.count("LogNorthGateWeather: Display: Hidden rain streaks.")
    omitted = (without or "").split("+")
    if (len(plants) != int("foliage" in omitted) or (plants and not int(plants[0]))
            or streaks != int(without == "streaks")):
        raise ValueError("Unexpected plant or rain visibility. Check game.log")
    streaming = "Disabled" if without == "streaming" else "Enabled"
    if re.findall(r"LogInit: Texture streaming: (\w+)", log) != [streaming]:
        raise ValueError(f"Expected texture streaming {streaming} at startup")
    settings = {
        "r.TextureStreaming": int(without != "streaming"),
        "r.ShadowQuality": 0 if "shadows" in omitted else (2 if low else 5),
        "r.Lumen.DiffuseIndirect.Allow": int(not low and without != "gi"),
        "r.Lumen.Reflections.Allow": int(not low),
    }
    check_values(log, settings)
    return {
        **site, "time": clock, "weather": weather, "scene": scene, "without": without,
        "hidden_plants": int(plants[0]) if plants else 0, "renderer": settings,
    }


QUALITY_GROUPS = (
    "ViewDistance", "AntiAliasing", "Shadow", "GlobalIllumination", "Reflection",
    "PostProcess", "Texture", "Effects", "Foliage", "Shading", "Landscape",
)


def prepare_preset(out, quality):
    # ExecCmds runs after graphics initialization. A first Low launch would
    # otherwise allocate Epic resources first, inflating the VRAM peak.
    config = out / "Saved" / "Config" / "Linux" / "GameUserSettings.ini"
    config.parent.mkdir(parents=True)
    with config.open("x", encoding="utf-8") as file:
        file.write("[ScalabilityGroups]\nsg.ResolutionQuality=100\n")
        for group in QUALITY_GROUPS:
            file.write(f"sg.{group}Quality={quality}\n")
        file.write("\n[/Script/Engine.GameUserSettings]\nVersion=5\n")


def profile_settings(quality):
    """Settings to query in the game. Do not repair a misconfigured build at runtime."""
    low = quality == 0
    return {
        "r.ShaderPipelineCache.Enabled": 1,
        "r.PSOPrecache.GlobalShaders": 0,
        "r.LightGridInjection.UseSpecializationConstants": 0,
        "r.AntiAliasingMethod": 4,
        "r.RayTracing": 0,
        "r.Shadow.Virtual.Enable": 1,
        "r.Shadow.Virtual.ResolutionLodBiasDirectional": 0.5,
        "r.Shadow.Virtual.ResolutionLodBiasDirectionalMoving": 0.5,
        "r.DistanceFieldAO": 1,
        "r.AOQuality": 1 if low else 2,
        "r.SkylightIntensityMultiplier": 0.45 if low else 1,
        "r.MaxAnisotropy": 4 if low else 8,
        "r.Streaming.Boost": 1,
        "r.Streaming.MaxNumTexturesToStreamPerFrame": 4 if low else 0,
        "r.Streaming.PoolSize": 400 if low else 1000,
    }


def check_preset(log, quality):
    before, marker, _ = log.partition("LogVulkanRHI:")
    groups = dict(re.findall(r"LogConfig: Applying CVar settings from Section \[(\w+)Quality@(\w+)\]", before))
    if not marker or any(groups.get(name) != str(quality) for name in QUALITY_GROUPS):
        raise ValueError(f"Expected preset {quality} before Vulkan startup. Check game.log")
    expected = {"r.ScreenPercentage": 100, "r.DynamicRes.OperationMode": 0, "r.VSync": 0, "t.MaxFPS": 0}
    expected.update({f"sg.{name}Quality": quality for name in QUALITY_GROUPS})
    expected.update(profile_settings(quality))
    check_values(log, expected)
    jobs = re.findall(
        r"FShaderPipelineCache starting pipeline cache 'Voxilian' and enqueued (\d+) tasks for precompile\. "
        r"\(cache contains (\d+), \d+ eligible, (\d+) had missing shaders", log,
    )
    if len(jobs) != 1:
        raise ValueError("Expected one packaged Voxilian pipeline list. Check game.log")
    enqueued, entries, missing = map(int, jobs[0])
    if not entries or missing or enqueued > entries:
        raise ValueError("Empty or incomplete pipeline list. Check the Linux cook")
    return {"entries": entries, "enqueued": enqueued}


def check_values(log, expected):
    values = dict(re.findall(r'\]([\w.]+) = "([^"]+)"', log))
    for key, value in expected.items():
        if key not in values or float(values[key]) != value:
            raise ValueError(f"Expected {key} = {value}. Check game.log")


def check_route(log, forest):
    expected = ("Forest route complete. Back at A after 4800 ticks." if forest
                else "Route complete. Back at A after 4000 ticks.")
    if expected not in log:
        raise ValueError(f"Missing completed route. Expected {expected}")


def nvidia_meter(table, gpu):
    """Match the PCI vendor and model with Unreal. Leave identical cards ungraded."""
    rows = list(csv.reader(table.splitlines(), skipinitialspace=True))
    if any(len(row) != 4 for row in rows):
        raise ValueError("Incomplete GPU data")
    (index, pci, total, used), = [row for row in rows if row[0] == str(gpu)]
    if not re.fullmatch(r"0x[\da-fA-F]{8}", pci) or sum(row[1].lower() == pci.lower() for row in rows) != 1:
        raise ValueError("Ambiguous GPU")
    return {
        "source": "nvidia-smi", "index": int(index), "total_mib": int(total),
        "vendor": pci[6:].lower(), "device": pci[2:6].lower(),
    }, int(used)


def read_mib(path):
    return math.ceil(int(path.read_text()) / 1024**2)


def drm_meter(root):
    # Discrete AMD cards expose the entire device's VRAM via Linux DRM.
    source, = root.glob("card[0-9]*/device/mem_info_vram_used")
    device = source.parent
    return {
        "source": "DRM", "total_mib": read_mib(device / "mem_info_vram_total"),
        "vendor": f"{int((device / 'vendor').read_text(), 16):04x}",
        "device": f"{int((device / 'device').read_text(), 16):04x}",
    }, read_mib(source), source


def memory_source(gpu):
    if shutil.which("nvidia-smi"):
        try:
            table = subprocess.check_output([
                "nvidia-smi", "--query-gpu=index,pci.device_id,memory.total,memory.used",
                "--format=csv,noheader,nounits",
            ], text=True, timeout=10)
            meter, idle = nvidia_meter(table, gpu)
            return meter, idle, None
        except (OSError, subprocess.SubprocessError, ValueError):
            pass
    try:
        return drm_meter(Path("/sys/class/drm"))
    except (OSError, ValueError):
        return None, None, None


def launch(binary, out, low, gpu, greybox, forest=False, *, scene="after-rain", without=None,
           cache_from=None, diagnostics=False, fullscreen=False):
    flags, controls = scene_arguments(scene, without, low, greybox, diagnostics=diagnostics)
    quality = 0 if low else 3
    prepare_preset(out, quality)
    commands = [f"sg.{name}Quality" for name in QUALITY_GROUPS]
    commands.extend(
        [
            "r.VSync 0",
            "t.MaxFPS 0",
            "r.DynamicRes.OperationMode 0",
            "r.ScreenPercentage 100",
            *controls,
            "r.TextureStreaming",
            *profile_settings(quality),
            "r.DynamicGlobalIlluminationMethod",
            "r.ReflectionMethod",
            "r.ShadowQuality",
            "r.Lumen.DiffuseIndirect.Allow",
            "r.Lumen.Reflections.Allow",
        ]
    )
    args = [
        str(binary),
        "Voxilian",
        f"-UserDir={out}",
        "-unattended",
        "-NoAnalytics",
        "-nosound",
        "-nosplash",
        "-fullscreen" if fullscreen else "-windowed",
        "-ForceRes",
        "-ResX=1920",
        "-ResY=1080",
        "-NoVSync",
        "-stdout",
        "-FullStdOutLogOutput",
        "-csvCaptureFrames=-1",
        "-NorthGateRun=Profile",
        *flags,
        "-ExecCmds=" + ",".join(commands),
    ]
    if greybox:
        args.append("-NorthGateGreybox")
    if forest:
        args.append("-NorthGateForest")

    # Keep the user's existing shader cache intact. The first run in this
    # directory can still benefit from OS file caches.
    env = dict(os.environ, XDG_CACHE_HOME=str(out / "cache"), __GL_SHADER_DISK_CACHE_PATH=str(out / "cache"))
    if cache_from:
        previous = cache_from.resolve() / "cache"
        if previous in out.parents or not (previous.parent / "summary.json").is_file():
            raise ValueError("Use a separate, completed measurement directory for --cache-from")
        shutil.copytree(previous, out / "cache")
    else:
        (out / "cache").mkdir()
    query = ["nvidia-smi", f"--id={gpu}", "--query-gpu=memory.used", "--format=csv,noheader,nounits"]
    meter, idle, drm = memory_source(gpu)
    peak = 0
    with (out / "gpu-mib.txt").open("w") as memory, (out / "game.log").open("w") as log:
        sampler = None
        if meter and not drm:
            sampler = subprocess.Popen(query + ["--loop-ms=100"], stdout=memory)
        try:
            start = time.time()
            begin = time.monotonic()
            deadline = begin + 420
            with subprocess.Popen(
                args, cwd=binary.parents[3], env=env, stdout=log, stderr=subprocess.STDOUT
            ) as game:
                status = Path(f"/proc/{game.pid}/status")
                try:
                    while game.poll() is None:
                        try:
                            high = re.search(r"VmHWM:\s+(\d+)", status.read_text())
                            if high:
                                peak = max(peak, int(high[1]))
                        except (FileNotFoundError, ProcessLookupError):
                            pass
                        if drm:
                            try:
                                print(read_mib(drm), file=memory)
                            except (OSError, ValueError):
                                meter = drm = None
                        if time.monotonic() > deadline:
                            raise TimeoutError("Walkthrough timed out")
                        time.sleep(0.1)
                finally:
                    if game.poll() is None:
                        game.kill()
                elapsed = time.monotonic() - begin
                if game.returncode:
                    raise RuntimeError(f"Game exited with {game.returncode}. See {out / 'game.log'}")
        finally:
            if sampler:
                if sampler.poll() is not None:
                    # Even a late failure could miss a memory spike on the return.
                    meter = None
                sampler.terminate()
                sampler.wait()

    log = (out / "game.log").read_text(errors="replace")
    pipelines = check_preset(log, quality)
    if diagnostics:
        check_values(log, {"r.GPUCsvStatsEnabled": 1})
    first = re.search(
        r"^\[([\d.\-:]+)\].*LogNorthGateRun: Display: First view at A, 1920 x 1080\.", log, re.MULTILINE
    )
    if not first:
        raise ValueError(f"Missing 1080p start. See {out / 'game.log'}")
    check_route(log, forest)
    stamp = datetime.datetime.strptime(first[1] + "+0000", "%Y.%m.%d-%H.%M.%S:%f%z")
    readings = [int(x) for x in (out / "gpu-mib.txt").read_text().splitlines() if x.isdecimal()]
    (profile,) = (out / "Saved/Profiling/CSV").glob("*.csv")
    return {
        **check_conditions(log, scene, without, low, greybox),
        "preset": profile_settings(quality),
        "pipelines": pipelines,
        "window": "fullscreen" if fullscreen else "windowed",
        "driver_cache": "copied" if cache_from else "fresh",
        "diagnostics": diagnostics,
        "route": "forest" if forest else "forecourt",
        "quality": "Low" if low else "Epic",
        "launch_seconds": round(stamp.timestamp() - start, 3),
        "peak_rss_kib": peak or None,
        "monitor": meter,
        "sample_seconds": round(elapsed, 3),
        "vram_samples": len(readings),
        "idle_vram_mib": idle,
        "peak_vram_mib": max(readings, default=None),
        "profile": profile.name,
        "runs": summarize(profile),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("package", type=Path, help="directory containing Voxilian.sh")
    parser.add_argument("--low", action="store_true", help="use Low instead of Epic")
    parser.add_argument("--greybox", action="store_true", help="show all snapshot boxes with the same lighting")
    parser.add_argument("--forest", action="store_true", help="walk through the forest rest to the fork and back")
    parser.add_argument("--scene", choices=SCENES, default="after-rain", help="fixed time, sky and weather")
    parser.add_argument("--without", choices=[*OMIT_FLAGS, *OMIT_COMMANDS, "rain", "foliage+shadows"],
                        help="isolate one feature or check the overlap between plants and shadows")
    parser.add_argument("--cache-from", type=Path, help="copy only the driver cache from a previous output")
    parser.add_argument("--diagnostics", action="store_true", help="trace GPU passes and PSO hitches separately")
    parser.add_argument("--fullscreen", action="store_true", help="use a 1920 x 1080 desktop without window borders")
    parser.add_argument("--gpu", type=int, default=0, help="NVIDIA device number for sampling VRAM")
    parser.add_argument("--out", type=Path, help="new directory for logs and measurements")
    args = parser.parse_args()
    binary = args.package.resolve() / "Voxilian/Binaries/Linux/Voxilian"
    if not binary.is_file():
        parser.error(f"Cannot find {binary}")
    if args.out:
        out = args.out.resolve()
        out.mkdir(parents=True)
    else:
        out = Path(tempfile.mkdtemp(prefix="north-gate-", dir=args.package.resolve().parent))
    print(f"Saving measurements in {out}", flush=True)
    try:
        run = launch(binary, out, args.low, args.gpu, args.greybox, args.forest,
                     scene=args.scene, without=args.without,
                     cache_from=args.cache_from, diagnostics=args.diagnostics, fullscreen=args.fullscreen)
    except ValueError as error:
        parser.error(str(error))
    result = json.dumps(run, indent=2)
    (out / "summary.json").write_text(result + "\n")
    print(result)


if __name__ == "__main__":
    main()
