"""Translate the independent kit geometry to native Unreal static meshes."""

import math
from pathlib import Path

import unreal as ue

from .layout import components, sockets

PROJECT = Path(ue.Paths.convert_relative_path_to_full(ue.Paths.project_dir()))
DEST = "/Game/Waystation"
SURFACES = "/Game/Surfaces/Saltwind"
ACCENTS = {
    # Linear base colour, roughness, metallic.
    "Iron": ((0.098, 0.078, 0.064), 0.53, 0.82),
    "Split": ((0.025, 0.013, 0.007), 0.93, 0),
    "Mortar": ((0.105, 0.088, 0.063), 0.94, 0),
    "EndGrain": ((0.207, 0.131, 0.076), 0.81, 0),
}
# UV0 is centred on the end of each timber. Blur subpixel growth rings.
RINGS = """
float2 p = (Cut - float2(0.033, 0.021)) * float2(1.0, 0.93);
float r = length(p) + 0.002 * sin(119 * p.y) * cos(63 * p.x);
float rings = 214.0 * r + 0.33 * sin(338 * r) + 0.4 * sin(102 * r);
float grain = cos(6.283185 * rings);
float w = saturate(1.0 - 1.8 * fwidth(rings));
float split = pow(abs(cos(atan2(p.y, p.x) * 9 + sin(r * 40) * 0.06)), 150);
return 0.81 + 0.09 * cos(184 * r) - 0.17 * grain * w - 0.25 * split * saturate(6 * r);
"""


def load(path):
    asset = ue.load_asset(path)
    if not asset or asset.get_path_name().split(".")[0] != path:
        raise ValueError(f"Missing package or unexpected redirect at {path}")
    return asset


def accent(name):
    rgb, rough, metal = ACCENTS[name]
    edit = ue.MaterialEditingLibrary
    mat = ue.AssetToolsHelpers.get_asset_tools().create_asset(
        "M_SW_" + name, DEST, ue.Material, ue.MaterialFactoryNew())

    def node(cls, x, y, **settings):
        value = edit.create_material_expression(mat, cls, x, y)
        for key, setting in settings.items():
            value.set_editor_property(key, setting)
        return value

    base = node(ue.MaterialExpressionConstant3Vector, -475, -220, constant=ue.LinearColor(*rgb))
    if name == "EndGrain":
        tex = node(ue.MaterialExpressionTextureCoordinate, -900, -20)
        cut = ue.CustomInput()
        cut.set_editor_property("input_name", "Cut")
        ring = node(ue.MaterialExpressionCustom, -640, -20, code=RINGS,
                    description="End grain", output_type=ue.CustomMaterialOutputType.CMOT_FLOAT1,
                    inputs=[cut])
        mul = node(ue.MaterialExpressionMultiply, -210, -160)
        for a, b, slot in [(tex, ring, "Cut"), (base, mul, "A"), (ring, mul, "B")]:
            if not edit.connect_material_expressions(a, "", b, slot):
                raise ValueError(f"Could not wire {name}.{slot}")
        base = mul
    prop = ue.MaterialProperty
    for expr, pin in [(base, prop.MP_BASE_COLOR),
                      (node(ue.MaterialExpressionConstant, -210, 0, r=metal), prop.MP_METALLIC),
                      (node(ue.MaterialExpressionConstant, -210, 155, r=rough), prop.MP_ROUGHNESS)]:
        if not edit.connect_material_property(expr, "", pin):
            raise ValueError(f"Could not wire {name}.{pin}")
    edit.set_base_material_usage(mat, ue.MaterialUsage.MATUSAGE_INSTANCED_STATIC_MESHES)
    edit.set_base_material_usage(mat, ue.MaterialUsage.MATUSAGE_NANITE)
    edit.recompile_material(mat)
    return mat


def buffers(part):
    mesh = ue.DynamicMesh()
    mesh.enable_material_i_ds()
    for slot, (vertices, triangles) in enumerate(part.sections.values()):
        data = ue.GeometryScriptSimpleMeshBuffers()
        data.vertices = [ue.Vector(*p) for p, _, _ in vertices]
        data.normals = [ue.Vector(*n) for _, n, _ in vertices]
        data.uv0 = [ue.Vector2D(*uv) for _, _, uv in vertices]
        data.triangles = [ue.IntVector(*ids) for ids in triangles]
        mesh.append_buffers_to_mesh(data, slot)
    return mesh


def static_mesh(name, part, materials, dest=DEST):
    mesh = buffers(part)
    mesh.weld_mesh_edges(ue.GeometryScriptWeldEdgesOptions())
    for test, ids in [("degenerate triangles", mesh.get_all_degenerate_triangle_i_ds()[1]),
                      ("missing UVs", mesh.get_all_unset_uv_triangle_i_ds(0)[1]),
                      ("open edges", mesh.get_all_boundary_edge_i_ds()[1])]:
        total = ue.GeometryScript_List.get_index_list_length(ids)
        if total:
            raise ValueError(f"{name} has {total} {test}")
    options = ue.GeometryScriptCreateNewStaticMeshAssetOptions()
    settings = options.nanite_settings
    settings.enabled = True
    # One small kit. Keep all its pages available even for a single offscreen
    # frame with no streaming ticks. Preserve the full conventional fallback.
    settings.set_editor_property("target_minimum_residency_in_kb", 1024)
    settings.fallback_target = ue.NaniteFallbackTarget.PERCENT_TRIANGLES
    settings.fallback_percent_triangles = 1.0
    settings.fallback_relative_error = 0.0
    options.nanite_settings = settings
    options.enable_nanite = True
    return create_asset(f"{dest}/SM_SW_{name}", mesh, part, materials, options)


def create_asset(path, mesh, part, materials, options):
    options.enable_collision = False
    options.enable_recompute_tangents = True
    asset, status = ue.GeometryScript_NewAssetUtils.create_new_static_mesh_asset_from_mesh(
        mesh, path, options)
    if status != ue.GeometryScriptOutcomePins.SUCCESS:
        raise RuntimeError(f"Could not build {path}")
    slots = [ue.StaticMaterial(material_interface=materials[key], material_slot_name=key)
             for key in part.sections]
    asset.set_editor_property("static_materials", slots)
    return asset


def check(asset, part, materials):
    name = asset.get_name()
    triangles = sum(len(faces) for _, faces in part.sections.values())
    if not asset.has_valid_nanite_data() or asset.get_num_nanite_triangles() != triangles:
        raise ValueError(f"{name} lost Nanite geometry")
    if asset.get_num_triangles(0) != triangles:
        raise ValueError(f"{name} expected {triangles} triangles, got {asset.get_num_triangles(0)}")
    lod = ue.GeometryScriptMeshReadLOD()
    lod.lod_type = ue.GeometryScriptLODType.SOURCE_MODEL
    mesh, result = ue.GeometryScript_AssetUtils.copy_mesh_from_static_mesh(
        asset, ue.DynamicMesh(), ue.GeometryScriptCopyMeshFromAssetOptions(), lod)
    if result != ue.GeometryScriptOutcomePins.SUCCESS or mesh.get_triangle_count() != triangles:
        raise ValueError(f"Cannot read source model for {name}")
    _, _, area, _, _, valid, missing = mesh.get_mesh_uv_size_info(0, ue.GeometryScriptMeshSelection())
    if not valid or missing or not area > 0:
        raise ValueError(f"{name} is missing texture coordinates")
    box = asset.get_bounding_box()
    for got, want in zip((box.min, box.max), part.bounds()):
        if any(abs(a - b) > 0.005 for a, b in zip((got.x, got.y, got.z), want)):
            raise ValueError(f"{name} has bounds {box}, expected {part.bounds()}")
    if len(asset.static_materials) != len(part.sections):
        raise ValueError(f"{name} has the wrong number of material slots")
    for slot, key in enumerate(part.sections):
        if asset.get_material(slot) != materials[key] or asset.get_material_index(key) != slot:
            raise ValueError(f"{name} lost material {key} in slot {slot}")


def joints(asset, key, build):
    points = sockets(key)
    if build:
        for label, offset in points.items():
            joint = ue.StaticMeshSocket(outer=asset)
            joint.set_editor_property("socket_name", label)
            joint.set_editor_property("relative_location", ue.Vector(*offset))
            joint.set_editor_property("tag", "Saltwind")
            asset.add_socket(joint)
    if len(asset.get_sockets_by_tag("Saltwind")) != len(points):
        raise ValueError(f"Check the number of sockets on {key}")
    for label, offset in points.items():
        joint = asset.find_socket(label)
        if (not joint or math.dist(joint.relative_location.to_tuple(), offset) > .001
                or joint.relative_rotation != ue.Rotator() or joint.relative_scale != ue.Vector(1, 1, 1)):
            raise ValueError(f"Unexpected socket {key}.{label}")


def kit(world, build=False):
    if build and (PROJECT / "Content/Waystation").exists():
        raise FileExistsError("Use a new development copy without Content/Waystation")
    if not load(f"{SURFACES}/M_SW_Surface").get_editor_property("used_with_nanite"):
        raise RuntimeError("The Saltwind master material must support Nanite before building the kit")
    parts = components()
    materials = {name: accent(name) if build else load(f"{DEST}/M_SW_{name}") for name in ACCENTS}
    for key in sorted({k for part in parts.values() for k in part.sections} - set(materials)):
        materials[key] = load(f"{SURFACES}/MI_SW_{key}")
    assets = {name: static_mesh(name, part, materials) if build else load(f"{DEST}/SM_SW_{name}")
              for name, part in parts.items()}
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    for name, asset in assets.items():
        check(asset, parts[name], materials)
        joints(asset, name, build)
    if build:
        for asset in [*(materials[k] for k in ACCENTS), *assets.values()]:
            if not ue.EditorAssetLibrary.save_loaded_asset(asset, False):
                raise RuntimeError(f"Cannot save {asset.get_name()}")
    return assets
