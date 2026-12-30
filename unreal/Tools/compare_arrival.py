"""Compare Go recording boundaries with Godot and (when built) Unreal observations."""

import argparse
from pathlib import Path
import re

TRACE = Path(__file__).resolve().parents[2] / "testdata/replay/saltwind.hex"
LABELS = ([f"F{i}" for i in range(1, 304)] + ["partial", "stopped", "visit"]
          + [f"T{i}" for i in range(145)] + ["left"])


def read_log(path, marker):
    records = {}
    for line in path.read_text().splitlines():
        if re.match(r"\s*(SCRIPT ERROR|ERROR|Parse Error):", line):
            raise SystemExit(f"Engine error in {path} — {line}")
        _, found, data = line.partition(marker)
        if not found:
            continue
        label, _, record = data.partition(" ")
        index = len(records)
        if index >= len(LABELS) or label != LABELS[index] or not record:
            raise SystemExit(f"Unexpected Saltwind record {label!r} at observation {index + 1} in {path}")
        records[label] = record
    if len(records) != len(LABELS):
        raise SystemExit(f"Incomplete Saltwind report in {path} — missing {LABELS[len(records)]}")
    return records


def compare(label, expected, actual):
    if actual != expected:
        raise SystemExit(f"Saltwind differs at {label}\nExpected {expected}\nReceived {actual}")


def check_recording(records):
    # A displayed tick ends at the last packet for that tick. Empty ticks
    # preserve the state, including the last received server timestamp.
    ticks = [int.from_bytes(bytes.fromhex(line)[8:12], "little") for line in TRACE.read_text().splitlines()]
    if len(ticks) != 303 or ticks != sorted(ticks) or (ticks[0], ticks[-1]) != (4200, 4344):
        raise SystemExit("Unexpected Saltwind recording schedule")
    packet = 0
    for step in range(145):
        while packet < len(ticks) and ticks[packet] <= ticks[0] + step:
            packet += 1
        compare(f"tick {step} after frame {packet}", records[f"F{packet}"], records[f"T{step}"])
    compare("partial load", "4220 hidden 49 80", records["partial"])
    compare("interruption", "0 hidden 0 0", records["stopped"])
    compare("restart during the visit", records["T95"], records["visit"])
    compare("departure", "0 hidden 0 0", records["left"])
    compare("before ready", "4249 hidden 49 196", records["F251"])
    for frame in range(252, 304):
        parts = records[f"F{frame}"].split()
        compare(f"world at F{frame}", ["visible", "49", "196"], parts[1:4])
        actors = [field.split(",")[0] for field in parts if field.startswith("actor=")]
        visitor = ["actor=3"] if 254 <= frame < 303 else []
        compare(f"actors at F{frame}", ["actor=1", "actor=2"] + visitor, actors)
        inventory = [field for field in parts if field.startswith("item=")]
        expected = ["item=4,1,1,200,0,0,hand", "item=5,2,500,0,0,0,pack"] if frame >= 255 else []
        compare(f"inventory at F{frame}", expected, inventory)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("godot", type=Path)
    parser.add_argument("unreal", type=Path, nargs="?")
    args = parser.parse_args()
    godot = read_log(args.godot, "SALTWIND ")
    check_recording(godot)
    if args.unreal:
        unreal = read_log(args.unreal, "LogArrivalAudit: Display: SALTWIND ")
        for label in LABELS:
            compare(label, godot[label], unreal[label])
    engines = "Godot and Unreal" if args.unreal else "Godot"
    print(f"Saltwind {engines} matched 303 frames, 145 ticks and 4 recovery checks")


if __name__ == "__main__":
    main()
