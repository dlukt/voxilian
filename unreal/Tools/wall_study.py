"""Render the Saltwind wall in a disposable UE editor world. See tools/world_editor.sh wall."""

import math
import os
import sys
from pathlib import Path

import unreal as ue

ROOT = Path(ue.Paths.convert_relative_path_to_full(ue.Paths.project_dir())).parent
sys.dont_write_bytecode = True
sys.path.insert(0, str(ROOT / "unreal/Tools"))
from saltwind_studio import frames, new_stage, scene

SOURCES = ROOT / "build/saltwind/1k"
OUTPUT = Path(os.environ["VOXILIAN_WALL_OUTPUT"])
DEST = "/Game/__SaltwindStudy/" + OUTPUT.name.replace(".", "_")
TOOLS = ue.AssetToolsHelpers.get_asset_tools()
EDIT = ue.MaterialEditingLibrary


def texture(path, *, normal=False):
    task = ue.AssetImportTask()
    task.filename = str(path)
    task.destination_path = DEST
    task.automated = True
    task.save = False
    TOOLS.import_asset_tasks([task])
    image, = task.get_objects()
    if (image.blueprint_get_size_x(), image.blueprint_get_size_y()) != (1024, 1024):
        raise ValueError(f"Expected a 1K tile for {path.name}")
    compression = ue.TextureCompressionSettings
    image.set_editor_property("compression_settings", compression.TC_NORMALMAP if normal else compression.TC_DEFAULT)
    image.set_editor_property("srgb", not normal)
    image.set_editor_property("never_stream", True)
    image.set_editor_property("flip_green_channel", False)
    return image


def material(name, color, normal=None):
    mat = TOOLS.create_asset(name, DEST, ue.Material, ue.MaterialFactoryNew())
    uv = EDIT.create_material_expression(mat, ue.MaterialExpressionTextureCoordinate, -900, 0)
    uv.set_editor_property("u_tiling", 3.0)
    uv.set_editor_property("v_tiling", 3.0)

    def connect(node, output, prop):
        if not EDIT.connect_material_property(node, output, prop):
            raise RuntimeError(f"Cannot connect {prop} in {name}")

    def sample(image, sampler, prop, y):
        node = EDIT.create_material_expression(mat, ue.MaterialExpressionTextureSample, -550, y)
        node.set_editor_property("texture", image)
        node.set_editor_property("sampler_type", sampler)
        if not EDIT.connect_material_expressions(uv, "", node, "UVs"):
            raise RuntimeError(f"Cannot connect UVs in {name}")
        connect(node, "RGB", prop)

    props, types = ue.MaterialProperty, ue.MaterialSamplerType
    sample(color, types.SAMPLERTYPE_COLOR, props.MP_BASE_COLOR, -350)
    if normal:
        sample(normal, types.SAMPLERTYPE_NORMAL, props.MP_NORMAL, 160)
    for prop, value, y in [(props.MP_ROUGHNESS, 0.82, -50), (props.MP_SPECULAR, 0.25, 50)]:
        node = EDIT.create_material_expression(mat, ue.MaterialExpressionConstant, -250, y)
        node.set_editor_property("r", value)
        connect(node, "", prop)
    EDIT.recompile_material(mat)
    return mat


def render(level, actors, materials, *, close, pan):
    mesh, sun, camera = actors
    size = (1920, 1080) if close else (1536, 1536)

    def frame(name, yaw, t=0.0):
        # Compensate for incidence so the flat wall sees the same illuminance.
        sun.set_actor_rotation(ue.Rotator(pitch=-10, yaw=yaw), False)
        sun.light_component.set_intensity(math.pi / math.cos(math.radians(yaw)))
        if close:
            camera.set_actor_location(ue.Vector(-78, -100 + 16 * t, 165), False, False)
            camera.set_actor_rotation(ue.Rotator(yaw=18 * t), False)
        record(name)

    with frames(level, camera, size, OUTPUT) as record:
        for key, mat in materials.items():
            mesh.set_material(0, mat)
            ue.SystemLibrary.execute_console_command(level, "Editor.AsyncAssetCompilationFinishAll")
            if not close:
                frame(f"{key}-grid.png", 0)
                continue
            frame(f"{key}-left.png", 72)
            frame(f"{key}-right.png", -72)
            if pan:
                for i in range(96):
                    frame(f"{key}-{i:03}.png", 72, -math.cos(i * math.pi / 95))


def main():
    level = new_stage()
    actors = scene(level)
    scan = texture(SOURCES / "medieval_blocks_03_diff_1k.jpg")
    normal = texture(SOURCES / "medieval_blocks_03_nor_dx_1k.jpg", normal=True)
    image = texture(OUTPUT / "Study.png")
    materials = {
        "scan": material("M_Scan", scan),
        "image": material("M_Image", image),
        "relief": material("M_Relief", scan, normal),
    }
    render(level, actors, materials, close=False, pan=False)
    render(level, actors, materials, close=True, pan=os.environ["VOXILIAN_WALL_PAN"] == "1")
    ue.log("Saltwind wall captures complete")


if __name__ == "__main__":
    main()
