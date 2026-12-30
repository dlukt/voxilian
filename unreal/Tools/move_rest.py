"""Slide the eleven local rest brushes and the view pin together."""

import argparse
import json
from pathlib import Path
from tempfile import NamedTemporaryFile

from roadside import fit


def encode(data):
    # Keep World Builder's reviewable one-brush-per-line representation.
    def value(key):
        items = [json.dumps(i, ensure_ascii=False, separators=(",", ":")) for i in data[key]]
        return "[\n    " + ",\n    ".join(items) + "\n  ]"

    lines = [f'  "{k}": ' + (value(k) if k in ("brushes", "pins") else json.dumps(v))
             for k, v in data.items()]
    return "{\n" + ",\n".join(lines) + "\n}\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("north", type=int, choices=sorted(fit.APPROVED), help="new north edge, in world metres")
    parser.add_argument("--write", action="store_true", help="update only worldbuilding/north_gate.json")
    args = parser.parse_args()
    path = Path(__file__).resolve().parents[2] / "worldbuilding/north_gate.json"
    original = path.read_bytes()
    data = json.loads(original)
    old = fit.north(data)
    updated = fit.move(data, args.north)
    print(f"Rest north edge Z {old} → {args.north}. 11 brushes, 1 view pin.")
    if not args.write:
        print("Preview only. Add --write to change the local draft.")
    elif old != args.north:
        with NamedTemporaryFile(dir=path.parent, mode="w", encoding="utf-8", delete=False) as out:
            out.write(encode(updated))
        candidate = Path(out.name)
        try:
            if path.read_bytes() != original:
                raise RuntimeError("The draft changed. Reopen it before moving the rest.")
            candidate.chmod(path.stat().st_mode & 0o777)
            candidate.replace(path)
        finally:
            candidate.unlink(missing_ok=True)
        print("Review with bash tools/world_editor.sh site --plan")


if __name__ == "__main__":
    main()
