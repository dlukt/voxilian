"""Create the UV-mapped Saltwind material and its instances in Unreal."""

import math

import unreal as ue

TOOLS = ue.AssetToolsHelpers.get_asset_tools()
EDIT = ue.MaterialEditingLibrary
COMP = ue.TextureCompressionSettings
TYPES = ue.MaterialSamplerType
SLOTS = {
    "BC": (COMP.TC_DEFAULT, TYPES.SAMPLERTYPE_COLOR),
    "N": (COMP.TC_NORMALMAP, TYPES.SAMPLERTYPE_NORMAL),
    "ORM": (COMP.TC_MASKS, TYPES.SAMPLERTYPE_MASKS),
}


def import_tile(directory, dest, spec):
    images = {}
    for kind, (compression, _) in SLOTS.items():
        task = ue.AssetImportTask()
        task.filename = str(directory / spec[kind])
        task.destination_path = dest
        task.automated = True
        task.save = False
        TOOLS.import_asset_tasks([task])
        image, = task.get_objects()
        image.set_editor_property("compression_settings", compression)
        image.set_editor_property("srgb", kind == "BC")
        image.set_editor_property("flip_green_channel", False)
        images[kind] = image
    return images


def check_tile(images, pixels):
    # A pending texture can report the dimensions of the 32 px placeholder.
    # Check after Editor.AsyncAssetCompilationFinishAll in the calling world.
    for kind, (compression, _) in SLOTS.items():
        image = images[kind]
        if (image.blueprint_get_size_x(), image.blueprint_get_size_y()) != (pixels, pixels):
            raise ValueError(f"Bad size for {image.get_name()}")
        get = image.get_editor_property
        if get("compression_settings") != compression or get("srgb") != (kind == "BC"):
            raise ValueError(f"Bad colour space or compression for {images[kind].get_name()}")
        if get("flip_green_channel") or get("address_x") != ue.TextureAddress.TA_WRAP or get("address_y") != ue.TextureAddress.TA_WRAP:
            raise ValueError(f"Bad normal or tiling convention for {images[kind].get_name()}")


def master(dest, defaults):
    mat = TOOLS.create_asset("M_SW_Surface", dest, ue.Material, ue.MaterialFactoryNew())
    mat.set_editor_property("tangent_space_normal", True)

    def node(cls, x, y, **settings):
        expr = EDIT.create_material_expression(mat, cls, x, y)
        for key, value in settings.items():
            expr.set_editor_property(key, value)
        return expr

    def wire(source, target, pin, channel=""):
        if not EDIT.connect_material_expressions(source, channel, target, pin):
            raise RuntimeError(f"Cannot connect {source} to {target}.{pin}")

    # Mesh UV0 is in metres. Convert once for all maps on this surface.
    coords = node(ue.MaterialExpressionTextureCoordinate, -1540, -70)
    scale = node(ue.MaterialExpressionScalarParameter, -1540, 110,
                 parameter_name="RepeatsPerMetre", default_value=1.0)
    uv = node(ue.MaterialExpressionMultiply, -1300, 0)
    wire(coords, uv, "A")
    wire(scale, uv, "B")

    def sample(kind, y):
        expr = node(ue.MaterialExpressionTextureSampleParameter2D, -1080, y,
                    parameter_name=kind, texture=defaults[kind], sampler_type=SLOTS[kind][1])
        wire(uv, expr, "UVs")
        return expr

    colour, orm, normal = sample("BC", -560), sample("ORM", 0), sample("N", 410)
    wet = node(ue.MaterialExpressionScalarParameter, -1080, -210, parameter_name="Wetness",
               default_value=0.0, slider_min=0.0, slider_max=1.0)
    coverage = node(ue.MaterialExpressionSaturate, -835, -210)
    wire(wet, coverage, "Input")
    # Keep exposed metal bright. Thin water darkens only the porous base colour.
    porous = node(ue.MaterialExpressionOneMinus, -820, -60)
    wire(orm, porous, "Input", "B")
    absorb = node(ue.MaterialExpressionMultiply, -640, -200)
    wire(coverage, absorb, "A")
    wire(porous, absorb, "B")
    tint = node(ue.MaterialExpressionLinearInterpolate, -450, -270, const_a=1.0, const_b=0.54)
    wire(absorb, tint, "Alpha")
    base = node(ue.MaterialExpressionMultiply, -235, -430)
    wire(colour, base, "A", "RGB")
    wire(tint, base, "B")
    # Retain part of the roughness pattern even under full rain.
    film = node(ue.MaterialExpressionMultiply, -630, 70, const_b=0.80)
    wire(coverage, film, "A")
    rough = node(ue.MaterialExpressionLinearInterpolate, -270, 50, const_b=0.13)
    wire(orm, rough, "A", "G")
    wire(film, rough, "Alpha")

    props = ue.MaterialProperty
    for expr, channel, prop in [
        (base, "", props.MP_BASE_COLOR), (normal, "RGB", props.MP_NORMAL),
        (orm, "R", props.MP_AMBIENT_OCCLUSION), (orm, "B", props.MP_METALLIC),
        (rough, "", props.MP_ROUGHNESS),
    ]:
        if not EDIT.connect_material_property(expr, channel, prop):
            raise RuntimeError(f"Cannot connect {prop}")
    EDIT.recompile_material(mat)
    if (EDIT.get_material_property_input_node_output_name(mat, props.MP_AMBIENT_OCCLUSION) != "R"
            or EDIT.get_material_property_input_node_output_name(mat, props.MP_METALLIC) != "B"
            or EDIT.get_input_node_output_name_for_material_expression(rough, orm) != "G"):
        raise ValueError("Expected R occlusion, G roughness and B metallic")
    return mat


def instance(dest, name, parent, images, tile_cm, wetness):
    mat = TOOLS.create_asset("MI_SW_" + name, dest, ue.MaterialInstanceConstant,
                             ue.MaterialInstanceConstantFactoryNew())
    EDIT.set_material_instance_parent(mat, parent)
    params = {"RepeatsPerMetre": 100 / tile_cm, "Wetness": wetness}
    for key, image in images.items():
        EDIT.set_material_instance_texture_parameter_value(mat, key, image)
    for key, value in params.items():
        EDIT.set_material_instance_scalar_parameter_value(mat, key, value)
    EDIT.update_material_instance(mat)
    check_instance(mat, parent, images, tile_cm, wetness)
    return mat


def check_instance(mat, parent, images, tile_cm, wetness):
    name = mat.get_name()
    if mat.get_editor_property("parent") != parent:
        raise ValueError(f"Wrong parent for {name}")
    for key, image in images.items():
        if EDIT.get_material_instance_texture_parameter_value(mat, key) != image:
            raise ValueError(f"Wrong {key} texture for {name}")
    for key, value in [("RepeatsPerMetre", 100 / tile_cm), ("Wetness", wetness)]:
        if not math.isclose(EDIT.get_material_instance_scalar_parameter_value(mat, key), value, abs_tol=1e-6):
            raise ValueError(f"Wrong {key} for {name}")
