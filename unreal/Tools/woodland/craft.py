"""Translate the forest sources into project-owned UE assets."""

import math
from itertools import pairwise

from waystation import assets
from waystation.geometry import Mesh

import unreal as ue

from . import library, street, surfaces, trees, verge


def grit():
    """A small cluster of chipped stones, UVs in metres on the limestone scan."""
    part = Mesh(511)
    rnd = part.rng.uniform
    for _ in range(7):
        x, y = rnd(-16, 16), rnd(-14, 14)
        w, d, h = rnd(.7, 4), rnd(.6, 2.4), rnd(.6, 1.65)
        u, v = rnd(6, 183), rnd(5, 194)
        rings = []
        for f, z in ((1, -2.), (.86, h*.61), (.55, h)):
            points = []
            for j in range(6):
                a = (j+rnd(-.19, .19))*math.tau/6
                points.append((x+w*f*math.cos(a), y+d*f*math.sin(a), z))
            rings.append(points)

        def face(*points, u=u, v=v):
            part.face("Limestone", points, [(u+a, v+b+.5*c) for a, b, c in points])

        face(*rings[-1])
        for lo, hi in pairwise(rings):
            for j in range(6):
                face(lo[j-1], lo[j], hi[j])
                face(lo[j-1], hi[j], hi[j-1])
    return part


def litter():
    part = Mesh(109)
    trees.spray(part, "Litter", (0, 0, .35), (1, 0, 0), 24, .04, trees.LEAVES)
    return part


def all_parts(relief, snapshot):
    yield "Ground", relief.surface()
    yield "GateEdge", verge.approach()
    yield "Street", street.build(snapshot)
    yield from trees.specimens()
    for role in library.MODELS:
        yield from library.models(role)
    yield "Grit", grit()
    yield "Litter", litter()


def mesh(name, part, mats):
    # Fronds, blades and ground have open boundaries. Do not weld over UV seams.
    dynamic = assets.buffers(part)
    if dynamic.get_triangle_count() != sum(len(f) for v, f in part.sections.values()):
        raise ValueError(f"{name} lost triangles during conversion")
    options = ue.GeometryScriptCreateNewStaticMeshAssetOptions()
    options.enable_nanite = name not in ("Litter", "Grit", "Ground") and not name.startswith(("Tuft", "Fern"))
    if options.enable_nanite:
        settings = options.nanite_settings
        settings.enabled = True
        # A single view in the editor can be captured before the streamer
        # ticks. Keep the first MiB of each shared tree and rock resident.
        settings.set_editor_property("target_minimum_residency_in_kb", 1024)
        settings.fallback_target = ue.NaniteFallbackTarget.PERCENT_TRIANGLES
        settings.fallback_percent_triangles = 1.0
        settings.fallback_relative_error = 0.0
        if "Bark" in part.sections:
            settings.shape_preservation = ue.NaniteShapePreservation.PRESERVE_AREA
        options.nanite_settings = settings
    return assets.create_asset(f"{surfaces.DEST}/SM_NG_{name}", dynamic, part, mats, options)


def build(world, relief, snapshot):
    materials, packages = surfaces.build(world)
    for role in ("Limestone", "Cobbles", "Oak", "Slate", "Moss", "Copper", "Soil"):
        materials[role] = assets.load(f"{assets.SURFACES}/MI_SW_{role}")
    materials["Stonework"] = materials["Limestone"]
    for key in ("EndGrain", "Split", "Iron"):
        materials[key] = assets.load(f"{assets.DEST}/M_SW_{key}")
    result = {}
    for key, part in all_parts(relief, snapshot):
        result[key] = mesh(key, part, materials)
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    return result, [*packages, *result.values()]
