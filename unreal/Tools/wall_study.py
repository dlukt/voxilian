"""Render the Saltwind wall in a disposable UE editor world. See tools/world_editor.sh wall."""

import math
import os
from pathlib import Path

import unreal as ue

ROOT = Path(ue.Paths.convert_relative_path_to_full(ue.Paths.project_dir())).parent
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


def scene(world):
    actors = ue.get_editor_subsystem(ue.EditorActorSubsystem)
    for setting in ("r.DynamicGlobalIlluminationMethod 0", "r.ReflectionMethod 0", "r.AntiAliasingMethod 1"):
        ue.SystemLibrary.execute_console_command(world, setting)

    # U runs along +Y and V down the wall. A six metre plane holds nine two metre repeats.
    wall = actors.spawn_actor_from_class(ue.StaticMeshActor, ue.Vector(0, 0, 300), ue.Rotator(yaw=90, roll=90))
    mesh = wall.static_mesh_component
    mesh.set_mobility(ue.ComponentMobility.MOVABLE)
    mesh.set_static_mesh(ue.load_asset("/Engine/BasicShapes/Plane"))
    wall.set_actor_scale3d(ue.Vector(6, 6, 6))
    sun = actors.spawn_actor_from_class(ue.DirectionalLight, ue.Vector(-400, 0, 500))
    sun.light_component.set_mobility(ue.ComponentMobility.MOVABLE)
    camera = actors.spawn_actor_from_class(ue.SceneCapture2D, ue.Vector(-300, 0, 300))
    capture = camera.capture_component2d
    capture.capture_every_frame = False
    capture.capture_on_movement = False
    capture.capture_source = ue.SceneCaptureSource.SCS_FINAL_COLOR_LDR
    capture.fov_angle = 90
    settings = ue.PostProcessSettings()
    for key, value in {
        "auto_exposure_method": ue.AutoExposureMethod.AEM_MANUAL,
        "auto_exposure_apply_physical_camera_exposure": False,
        "auto_exposure_bias": 0.0,
        "bloom_intensity": 0.0,
        "vignette_intensity": 0.0,
        "motion_blur_amount": 0.0,
    }.items():
        settings.set_editor_property("override_" + key, True)
        settings.set_editor_property(key, value)
    capture.post_process_settings = settings
    return mesh, sun, camera


def render(level, actors, materials, *, close, pan):
    mesh, sun, camera = actors
    capture = camera.capture_component2d
    size = (1920, 1080) if close else (1536, 1536)
    renderer = ue.RenderingLibrary
    target = renderer.create_render_target2d(level, *size, ue.TextureRenderTargetFormat.RTF_RGBA8)
    target.target_gamma = 2.2
    capture.texture_target = target

    def frame(name, yaw, t=0.0):
        # Compensate for incidence so the flat wall sees the same illuminance.
        sun.set_actor_rotation(ue.Rotator(pitch=-10, yaw=yaw), False)
        sun.light_component.set_intensity(math.pi / math.cos(math.radians(yaw)))
        if close:
            camera.set_actor_location(ue.Vector(-78, -100 + 16 * t, 165), False, False)
            camera.set_actor_rotation(ue.Rotator(yaw=18 * t), False)
        capture.capture_scene()
        renderer.export_render_target(level, target, str(OUTPUT), name)
        # UE 5.9 can leave a zero-filled tail after IEND. FFmpeg tries to
        # decode that padding as another PNG chunk in an image sequence.
        with (OUTPUT / name).open("r+b") as stream:
            data = stream.read().rstrip(b"\0")
            if not data.endswith(b"\x00\x00\x00\x00IEND\xae\x42\x60\x82"):
                raise ValueError(f"Incomplete capture {name}")
            stream.truncate(len(data))

    try:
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
    finally:
        capture.texture_target = None
        renderer.release_render_target2d(target)


def main():
    if "-run=pythonscript" not in ue.SystemLibrary.get_command_line().lower():
        raise RuntimeError("Run the wall study in its own commandlet, outside the interactive editor.")
    level = ue.EditorLoadingAndSavingUtils.new_blank_map(False)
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
