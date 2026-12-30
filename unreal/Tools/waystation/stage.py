"""Neutral commandlet-only stage. All actors are discarded on exit."""

import math

from saltwind_studio import frames, scene

import unreal as ue

from .assets import PROJECT, SURFACES, load
from .layout import assembly, blockout

# A target rather than guessed rotations keeps the gable centred in the orbit.
VIEWS = [
    ("front", (0, -1840, 282), (0, -90, 355), 57),
    ("corner", (-930, -1590, 282), (0, 0, 328), 59),
    ("back", (1150, 1460, 839), (0, 0, 257), 60),
    ("roof", (-424, -653, 729), (-205, -330, 560), 64),
    ("ridge", (-114, -573, 703), (0, -404, 656), 61),
    ("joint", (210, -570, 257), (298, -350, 322), 78),
    ("base", (-445, -483, 76), (-350, -350, 34), 62),
    ("window", (50, -124, 165), (50, 300, 165), 90),
    ("seat", (159, 49, 151), (0, 243, 47), 77),
]


def prop(actors, mesh, point, yaw=0):
    actor = actors.spawn_actor_from_class(ue.StaticMeshActor, ue.Vector(*point), ue.Rotator(yaw=yaw))
    comp = actor.static_mesh_component
    comp.set_mobility(ue.ComponentMobility.MOVABLE)
    comp.set_collision_enabled(ue.CollisionEnabled.NO_COLLISION)
    comp.set_static_mesh(mesh)
    return actor


def studio(world, actors):
    # Request full resolution in this commandlet only. Never save a study setting.
    for role in ["Oak", "Limestone", "Slate", "Moss", "Copper"]:
        for suffix in ["BC", "N", "ORM"]:
            load(f"{SURFACES}/Textures/T_SW_{role}_{suffix}").set_editor_property("never_stream", True)
    wall, sun, cam = scene(world)
    wall.set_visibility(False, True)
    mat = ue.AssetToolsHelpers.get_asset_tools().create_asset(
        "M_Stage", "/Game/__WaystationStudy", ue.Material, ue.MaterialFactoryNew())
    edit = ue.MaterialEditingLibrary
    # Fade the lit floor into a uniform dark background behind the model.
    def node(cls, **values):
        expr = edit.create_material_expression(mat, cls)
        for key, value in values.items():
            expr.set_editor_property(key, value)
        return expr

    depth = node(ue.MaterialExpressionPixelDepth)
    falloff = node(ue.MaterialExpressionMultiply, const_b=-1 / 1400)
    bias = node(ue.MaterialExpressionAdd, const_b=3600 / 1400)
    fade = node(ue.MaterialExpressionSaturate)
    tint = node(ue.MaterialExpressionConstant3Vector, constant=ue.LinearColor(0.011, 0.016, 0.022, 1))
    background = node(ue.MaterialExpressionMultiply)
    for source, target, slot in [
        (depth, falloff, "A"), (falloff, bias, "A"), (bias, fade, "Input"),
        (fade, background, "A"), (tint, background, "B"),
    ]:
        if not edit.connect_material_expressions(source, "", target, slot):
            raise RuntimeError(f"Cannot wire stage {slot}")
    if not edit.connect_material_property(background, "", ue.MaterialProperty.MP_BASE_COLOR):
        raise RuntimeError("Cannot connect stage colour")
    for prop_id, colour in [
        (ue.MaterialProperty.MP_SPECULAR, (0, 0, 0)),
        (ue.MaterialProperty.MP_ROUGHNESS, (0.96, 0.96, 0.96)),
        (ue.MaterialProperty.MP_EMISSIVE_COLOR, (0.008, 0.013, 0.018)),
    ]:
        value = node(ue.MaterialExpressionConstant3Vector, constant=ue.LinearColor(*colour, 1))
        if not edit.connect_material_property(value, "", prop_id):
            raise RuntimeError(f"Cannot connect {prop_id}")
    edit.recompile_material(mat)
    cube = load("/Engine/BasicShapes/Cube")
    for pos, size in [
        ((0, 0, -63.8), (230, 230, 1)),
        ((0, -9000, 1250), (185, 1, 108)),
        ((0, 9000, 1250), (185, 1, 108)),
        ((-9000, 0, 1250), (1, 185, 108)),
        ((9000, 0, 1250), (1, 185, 108)),
    ]:
        item = prop(actors, cube, pos)
        item.set_actor_scale3d(ue.Vector(*size))
        item.static_mesh_component.set_material(0, mat)
        item.static_mesh_component.set_cast_shadow(False)

    for yaw, pitch, strength, colour in [
        (132, -18, 1.6, (0.74, 0.85, 1)), (63, 23, 1.52, (1, 0.94, 0.85)),
        (-98, -37, 2.0, (0.78, 0.91, 1)), (-171, 13, 1.15, (0.94, 0.92, 0.90)),
    ]:
        fill = actors.spawn_actor_from_class(ue.DirectionalLight, ue.Vector(-300, 0, 500))
        fill.light_component.set_mobility(ue.ComponentMobility.MOVABLE)
        fill.set_actor_rotation(ue.Rotator(yaw=yaw, pitch=pitch), False)
        fill.light_component.set_intensity(strength)
        fill.light_component.set_light_color(ue.LinearColor(*colour, 1), False)
        fill.light_component.set_cast_shadows(False)
    sun.set_actor_rotation(ue.Rotator(yaw=64, pitch=-22), False)
    sun.light_component.set_light_color(ue.LinearColor(1, 0.91, 0.81, 1), False)
    sun.light_component.set_intensity(4.5)
    sun.light_component.set_editor_property("light_source_angle", 2.4)
    return cam


def look(cam, origin, aim, angle):
    cam.set_actor_location(ue.Vector(*origin), False, False)
    cam.set_actor_rotation(ue.MathLibrary.find_look_at_rotation(ue.Vector(*origin), ue.Vector(*aim)), False)
    cam.capture_component2d.fov_angle = angle


def capture(world, assets, output, turn=False):
    actors = ue.get_editor_subsystem(ue.EditorActorSubsystem)
    camera = studio(world, actors)
    pieces = [prop(actors, assets[part.part], part.xyz, part.yaw) for part in assembly()]
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    with frames(world, camera, (1920, 1080), output) as record:
        for name, pos, target, fov in VIEWS:
            look(camera, pos, target, fov)
            record(f"{name}.png")
        if turn:
            for i in range(480):
                angle = math.tau * i / 480
                eye = (-1870 * math.sin(angle), -1870 * math.cos(angle), 302 + 315 * (1 - math.cos(angle)))
                look(camera, eye, (0, 0, 318 - (eye[2] - 302) * 0.1), 59)
                record(f"turn-{i:03}.png")
        for item in pieces:
            item.static_mesh_component.set_visibility(False, True)
        cube = load("/Engine/BasicShapes/Cube")
        for a, b in blockout(PROJECT / "Content/WorldData/NorthGate.vxw"):
            centre = [(u + v) / 2 for u, v in zip(a, b)]
            actor = prop(actors, cube, centre)
            actor.set_actor_scale3d(ue.Vector(*[(v - u) / 100 for u, v in zip(a, b)]))
        for name, pos, target, fov in VIEWS[:3]:
            look(camera, pos, target, fov)
            record(f"blockout-{name}.png")
