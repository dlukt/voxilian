"""Evaluate the seven Saltwind materials in an unsaved Unreal world."""

import json
import math
import os
import sys
from pathlib import Path

import unreal as ue

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).parent))
from saltwind_section import section
from saltwind_shader import EDIT, TOOLS, check_tile, import_tile, instance, master
from saltwind_studio import frames, new_stage, scene

OUTPUT = Path(os.environ["VOXILIAN_MATERIAL_OUTPUT"])
DEST = "/Game/__SaltwindStudy/" + OUTPUT.name.replace(".", "_")


def compile_tiles(world):
    specs = json.loads((OUTPUT / "tiles.json").read_text())
    tiles = {key: import_tile(OUTPUT, DEST, spec) for key, spec in specs.items()}
    # A commandlet has no player view driving streaming. Keep all mips for the test only.
    for maps in tiles.values():
        for texture in maps.values():
            texture.set_editor_property("never_stream", True)
    parent = master(DEST, tiles["limestone"])
    materials = {}
    for role, maps in tiles.items():
        spec = specs[role]
        for state, wetness in [("dry", 0.0), ("wet", 1.0), ("rain", spec["wetness"])]:
            if role == "probe" and state != "dry":
                continue
            materials[role, state] = instance(DEST, role.title() + state.title(), parent,
                                              maps, spec["tile_cm"], wetness)
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    for role, maps in tiles.items():
        check_tile(maps, specs[role]["resolution"])
    return materials


def measure(world, actors, materials):
    mesh, sun, camera = actors
    mesh.get_owner().set_actor_scale3d(ue.Vector(1, 1, 1))
    camera.set_actor_location(ue.Vector(-50, 0, 300), False, False)
    with frames(world, camera, (768, 768), OUTPUT) as record:
        mesh.set_material(0, materials["probe", "dry"])
        sun.light_component.set_intensity(math.pi)
        for side, yaw, pitch in [("left", 55, 0), ("right", -55, 0), ("top", 0, -55), ("bottom", 0, 55)]:
            sun.set_actor_rotation(ue.Rotator(yaw=yaw, pitch=pitch), False)
            record(f"probe-{side}.png")

        for (role, state), mat in materials.items():
            if role == "probe" or state == "rain":
                continue
            mesh.set_material(0, mat)
            for view, yaw in [("front", 0), ("side", 48)]:
                sun.set_actor_rotation(ue.Rotator(yaw=yaw), False)
                record(f"{role}-{state}-{view}.png")


def backdrop(actors, mesh):
    # Reuse the calibration plane as the back of a neutral, low-gloss studio.
    mat = TOOLS.create_asset("M_Stage", DEST, ue.Material, ue.MaterialFactoryNew())
    for i, (prop, colour) in enumerate([
        (ue.MaterialProperty.MP_BASE_COLOR, (0.025, 0.034, 0.045)),
        (ue.MaterialProperty.MP_ROUGHNESS, (0.96, 0.96, 0.96)),
        (ue.MaterialProperty.MP_EMISSIVE_COLOR, (0.009, 0.013, 0.018)),
    ]):
        node = EDIT.create_material_expression(mat, ue.MaterialExpressionConstant3Vector, -300, 240 * i)
        node.set_editor_property("constant", ue.LinearColor(*colour, 1))
        if not EDIT.connect_material_property(node, "", prop):
            raise RuntimeError(f"Cannot connect {prop}")
    EDIT.recompile_material(mat)
    mesh.set_material(0, mat)
    mesh.get_owner().set_actor_location(ue.Vector(530, 0, 180), False, False)
    mesh.get_owner().set_actor_scale3d(ue.Vector(50, 50, 50))
    base = actors.spawn_actor_from_class(ue.StaticMeshActor, ue.Vector(0, 0, -15.05))
    surface = base.static_mesh_component
    surface.set_mobility(ue.ComponentMobility.MOVABLE)
    surface.set_static_mesh(ue.load_asset("/Engine/BasicShapes/Plane"))
    base.set_actor_scale3d(ue.Vector(30, 30, 30))
    surface.set_material(0, mat)


def turn_light(world, rig, materials, movie):
    mesh, sun, camera = rig
    actors = ue.get_editor_subsystem(ue.EditorActorSubsystem)
    backdrop(actors, mesh)
    section(materials)
    for yaw, pitch, strength, colour in [
        (-52, -16, 1.25, (0.76, 0.88, 1)), (6, 23, 1.2, (1, 0.97, 0.92)),
        (154, -40, 0.58, (0.85, 0.92, 1)),
    ]:
        fill = actors.spawn_actor_from_class(ue.DirectionalLight, ue.Vector(-300, 0, 500))
        fill.light_component.set_mobility(ue.ComponentMobility.MOVABLE)
        fill.set_actor_rotation(ue.Rotator(yaw=yaw, pitch=pitch), False)
        fill.light_component.set_intensity(strength)
        fill.light_component.set_light_color(ue.LinearColor(*colour, 1), False)
        fill.light_component.set_cast_shadows(False)
    sun.light_component.set_light_color(ue.LinearColor(1.0, 0.91, 0.77, 1), False)
    sun.light_component.set_intensity(4.0)
    sun.light_component.set_editor_property("light_source_angle", 2.2)
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    views = [
        ("section", (-369, 129, 160), -18.75, -20.6, 67.2),
        ("ridge", (-82, 108, 170), -23, -37, 60),
        ("beam", (-153, -55, 74), 5, 23, 44),
        ("footing", (-89, 88, 36), -28, -38, 55),
    ]
    with frames(world, camera, (1920, 1080), OUTPUT) as record:
        for i, (label, loc, pitch, yaw, fov) in enumerate(views):
            camera.set_actor_location(ue.Vector(*loc), False, False)
            camera.set_actor_rotation(ue.Rotator(yaw=yaw, pitch=pitch), False)
            camera.capture_component2d.fov_angle = fov
            for side, angle in [("left", 54), ("right", -54)]:
                sun.set_actor_rotation(ue.Rotator(yaw=angle, pitch=-24), False)
                record(f"{label}-{side}.png")
            if movie:
                for j in range(96):
                    angle = 54 * math.cos(j * math.pi / 95) * (-1) ** i
                    sun.set_actor_rotation(ue.Rotator(yaw=angle, pitch=-24), False)
                    record(f"turn-{96 * i + j:03}.png")


def main():
    level = new_stage()
    actors = scene(level)
    materials = compile_tiles(level)
    measure(level, actors, materials)
    turn_light(level, actors, materials, os.environ["VOXILIAN_MATERIAL_TURN"] == "1")
    ue.log("Saltwind material captures complete")


if __name__ == "__main__":
    main()
