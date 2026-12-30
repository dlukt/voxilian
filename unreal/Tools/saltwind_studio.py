"""Fixed-exposure stage shared by the Saltwind offscreen studies."""

from contextlib import contextmanager

import unreal as ue


def new_stage():
    if "-run=pythonscript" not in ue.SystemLibrary.get_command_line().lower():
        raise RuntimeError("Run this study in its own commandlet, outside the interactive editor.")
    return ue.EditorLoadingAndSavingUtils.new_blank_map(False)


def scene(world):
    actors = ue.get_editor_subsystem(ue.EditorActorSubsystem)
    for setting in ("r.DynamicGlobalIlluminationMethod 0", "r.ReflectionMethod 0", "r.AntiAliasingMethod 1"):
        ue.SystemLibrary.execute_console_command(world, setting)

    # U runs along +Y and V down the wall.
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


@contextmanager
def frames(level, camera, size, output):
    capture = camera.capture_component2d
    renderer = ue.RenderingLibrary
    target = renderer.create_render_target2d(level, *size, ue.TextureRenderTargetFormat.RTF_RGBA8)
    target.target_gamma = 2.2
    capture.texture_target = target

    def record(name):
        capture.capture_scene()
        renderer.export_render_target(level, target, str(output), name)
        # UE 5.9 can write excess buffer capacity (sometimes nonzero)
        # after the final PNG chunk. Keep only the encoded image.
        with (output / name).open("r+b") as stream:
            marker = b"\x00\x00\x00\x00IEND\xae\x42\x60\x82"
            end = stream.read().find(marker)
            if end < 0:
                raise ValueError(f"Incomplete capture {name}")
            stream.truncate(end + len(marker))

    try:
        yield record
    finally:
        capture.texture_target = None
        renderer.release_render_target2d(target)
