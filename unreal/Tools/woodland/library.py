"""Inputs for the North Gate forest. Only a rebuild needs the CC0 originals."""

import hashlib
import json
import struct
from pathlib import Path

from waystation.geometry import Mesh

MANIFEST = json.loads(Path(__file__).with_name("sources.json").read_text())
BASE = "https://dl.polyhaven.org/file/ph-assets/"
ROOT = Path(__file__).resolve().parents[3]
CACHE = ROOT / "build/saltwind/forest"
MODELS = {"Boulder": (0, 1, 2, 5), "Fern": (0, 1, 2, 3), "Tuft": (0, 2, 3, 6, 8, 11)}


def files(role, download=False):
    """Only read pinned paths. Never follow a glTF URI."""
    result = {}
    for kind, (source, expected) in MANIFEST[role]["maps"].items():
        target = CACHE / Path(source).name
        if not target.is_file() and download:
            from saltwind_sources import fetch
            data = fetch(BASE + source, 8 << 20)
        else:
            data = target.read_bytes()
        if hashlib.sha256(data).hexdigest() != expected:
            raise ValueError(f"Unexpected data for {target.name}")
        if not target.exists():
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(data)
        result[kind] = target
    return result


def models(role):
    """Read only the tightly packed streams in these three verified glTF files."""
    source = files(role)
    doc = json.loads(source["mesh"].read_text())
    data = source["buffer"].read_bytes()

    def stream(index, fmt, kind):
        accessor = doc["accessors"][index]
        view = doc["bufferViews"][accessor["bufferView"]]
        start = view.get("byteOffset", 0) + accessor.get("byteOffset", 0)
        size = struct.calcsize(fmt)
        if (accessor["componentType"] != (5123 if fmt == "<H" else 5126) or accessor["type"] != kind
                or view["buffer"] != 0 or view.get("byteStride", size) != size or "sparse" in accessor):
            raise ValueError(f"Unsupported layout for {role}")
        return struct.iter_unpack(fmt, data[start:start + size * accessor["count"]])

    for index in MODELS[role]:
        node = doc["nodes"][index]
        # Omit translation. It only spreads the variants over the sample floor.
        if set(node) - {"name", "mesh", "translation"}:
            raise ValueError(f"Unexpected transform on {node['name']}")
        primitive, = doc["meshes"][node["mesh"]]["primitives"]
        attrib = primitive["attributes"]
        xyz = stream(attrib["POSITION"], "<fff", "VEC3")
        normals = stream(attrib["NORMAL"], "<fff", "VEC3")
        coords = stream(attrib["TEXCOORD_0"], "<ff", "VEC2")
        indices = (i for i, in stream(primitive["indices"], "<H", "SCALAR"))
        # glTF Y up to UE Z up. Swapping Y and Z also flips the winding.
        points = [((100*x, 100*z, 100*y), (nx, nz, ny), uv)
                  for (x, y, z), (nx, ny, nz), uv in zip(xyz, normals, coords, strict=True)]
        triangles = list(zip(indices, indices, indices, strict=True))
        part = Mesh()
        part.sections[role] = (points, triangles)
        yield f"{role}{index}", part
