"""Sample native 1K, 2K and 4K source sets at the North Gate camera clearances."""

import json
import math
import os
import sys
from pathlib import Path

import unreal as ue

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).parent))
from saltwind_section import Section
from saltwind_shader import check_tile, import_tile, instance, master
from saltwind_sources import FINISHES, SIZES
from saltwind_studio import frames, new_stage, scene


def plate(actors, material):
    mesh, sun, camera = actors
    mesh.set_visibility(False, True)
    target = Section()
    # Face the camera squarely for the highest possible texel demand.
    target.face([(0, y, z, y + 60, 360 - z) for y, z in
                 [(-500, 800), (-500, -200), (500, -200), (500, 800)]], (-1, 0, 0))
    plane = target.spawn(material)
    capture = camera.capture_component2d
    capture.override_custom_near_clipping_plane = True
    capture.custom_near_clipping_plane = 1.0
    sun.set_actor_rotation(ue.Rotator(yaw=46, pitch=-17), False)
    sun.light_component.set_intensity(math.pi / math.cos(math.radians(46)))
    return plane, camera


def prepare(world, directory, dest):
    specs = json.loads((directory / "tiles.json").read_text())
    textures = {role: import_tile(directory, dest, specs[role]) for role in FINISHES}
    for maps in textures.values():
        for image in maps.values():
            image.set_editor_property("never_stream", True)
    parent = master(dest, textures["limestone"])
    materials = {role: instance(dest, role.title(), parent, images,
                                specs[role]["tile_cm"], specs[role]["wetness"])
                 for role, images in textures.items()}
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    return textures, materials


def measure(textures, pixels):
    resident = {}
    for role, images in textures.items():
        check_tile(images, pixels)
        resident[role] = {}
        for kind, image in images.items():
            size = image.blueprint_get_built_texture_size()
            memory = image.blueprint_get_memory_size()
            if (size.x, size.y) != (pixels, pixels) or not image.get_editor_property("never_stream") or memory <= 0:
                raise RuntimeError(f"Incomplete {image.get_name()} at {pixels} px, {size}, {memory} bytes")
            resident[role][kind] = memory
    return resident


def sample(world, rig, materials, directory):
    plane, camera = rig
    with frames(world, camera, (1920, 1080), directory) as record:
        for role, recipe in FINISHES.items():
            plane.set_material(0, materials[role])
            for cm in recipe["views_cm"]:
                camera.set_actor_location(ue.Vector(-cm, 0, 300), False, False)
                record(f"{role}-{cm}cm.png")


def main():
    output = Path(os.environ["VOXILIAN_MATERIAL_OUTPUT"])
    level = new_stage()
    rig = None
    costs = {}
    for size in SIZES:
        directory = output / size
        dest = "/Game/__SaltwindStudy/" + output.name.replace(".", "_") + "/Sample_" + size
        textures, materials = prepare(level, directory, dest)
        if not rig:
            rig = plate(scene(level), materials["limestone"])
        sample(level, rig, materials, directory)
        costs[size] = measure(textures, int(size[0]) * 1024)
        ue.log(f"Saltwind {size} bytes per material: {costs[size]['limestone']}")
    (output / "resident.json").write_text(json.dumps(costs, indent=2) + "\n")
    ue.log("Saltwind resolution captures complete")


if __name__ == "__main__":
    main()
