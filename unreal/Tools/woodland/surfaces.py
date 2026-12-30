"""UE materials for two-sided plants and the wet, rutted road."""

from saltwind_shader import EDIT, SLOTS, TOOLS, import_tile, instance
from waystation import assets

import unreal as ue

from .library import MANIFEST

DEST = "/Game/Woodland"
TILES = f"{DEST}/Textures"
PROP = ue.MaterialProperty
TINTS = {
    "Broadleaf": (1.0, .88, .85),
    "Fir": (.69, 1.0, .95),
    "Fern": (1.1, 1.12, 1.04),
    "Tuft": (.98, 1.14, .91),
    "Litter": (1.45, .57, .34),
}


class Graph:
    def __init__(self, name):
        self.mat = TOOLS.create_asset("M_NG_" + name, DEST, ue.Material, ue.MaterialFactoryNew())
        EDIT.set_base_material_usage(self.mat, ue.MaterialUsage.MATUSAGE_INSTANCED_STATIC_MESHES)
        EDIT.set_base_material_usage(self.mat, ue.MaterialUsage.MATUSAGE_NANITE)

    def node(self, kind, x, y, **settings):
        value = EDIT.create_material_expression(self.mat, kind, x, y)
        for key, setting in settings.items():
            value.set_editor_property(key, setting)
        return value

    def custom(self, label, size, x, y, code, **inputs):
        pins = []
        for name in inputs:
            slot = ue.CustomInput()
            slot.set_editor_property("input_name", name)
            pins.append(slot)
        expr = self.node(ue.MaterialExpressionCustom, x, y, description=label, code=code, inputs=pins,
                         output_type=getattr(ue.CustomMaterialOutputType, f"CMOT_FLOAT{size}"))
        for name, val in inputs.items():
            node, channel = val if isinstance(val, tuple) else (val, "")
            if not EDIT.connect_material_expressions(node, channel, expr, name):
                raise ValueError(f"{label}.{name}")
        return expr

    def finish(self, *outputs):
        for node, channel, pin in outputs:
            if not EDIT.connect_material_property(node, channel, pin):
                raise ValueError(f"Unconnected property {pin}")
        EDIT.recompile_material(self.mat)
        return self.mat


def plant(defaults):
    g = Graph("Foliage")
    g.mat.set_editor_property("blend_mode", ue.BlendMode.BLEND_MASKED)
    g.mat.set_editor_property("two_sided", True)
    g.mat.set_editor_property("shading_model", ue.MaterialShadingModel.MSM_TWO_SIDED_FOLIAGE)
    g.mat.set_editor_property("opacity_mask_clip_value", .32)
    bc, orm, normal = [g.node(ue.MaterialExpressionTextureSampleParameter2D, -1050, y, parameter_name=k,
                              texture=defaults[k], sampler_type=SLOTS[k][1])
                       for k, y in (("BC", -540), ("ORM", 130), ("N", 500))]
    seed = g.node(ue.MaterialExpressionPerInstanceRandom, -1050, -180)
    tint = g.node(ue.MaterialExpressionVectorParameter, -1050, -30, parameter_name="Tint",
                  default_value=ue.LinearColor(1, 1, 1, 1))
    albedo = g.custom("Leaf variation", 3, -755, -320, """
float warm = Rand - 0.5;
return saturate(Leaf * Tone.rgb * float3(1+warm*.74,1+warm*.35,1-warm*.21));
""", Rand=seed, Leaf=(bc, "RGB"), Tone=tint)
    transmit = g.custom("Veins", 3, -380, -145, "return Hue * float3(.68,.76,.53);", Hue=albedo)
    return g.finish((bc, "A", PROP.MP_OPACITY_MASK), (albedo, "", PROP.MP_BASE_COLOR),
                    (transmit, "", PROP.MP_SUBSURFACE_COLOR), (orm, "G", PROP.MP_ROUGHNESS),
                    (orm, "R", PROP.MP_AMBIENT_OCCLUSION), (normal, "RGB", PROP.MP_NORMAL))


def ground(images, mask):
    g = Graph("Ground")
    uv = g.node(ue.MaterialExpressionTextureCoordinate, -1900, -80)
    weights = g.custom("North Gate extent", 2, -1620, -500,
                       "return (UV + float2(50,56)) / float2(100,77);", UV=uv)

    def sample(image, kind, coords, x, y):
        expr = g.node(ue.MaterialExpressionTextureSample, x, y, texture=image, sampler_type=SLOTS[kind][1],
                      sampler_source=ue.SamplerSourceMode.SSM_WRAP_WORLD_GROUP_SETTINGS)
        if not EDIT.connect_material_expressions(coords, "", expr, "UVs"):
            raise ValueError(f"Invalid coordinates for {image.get_name()}")
        return expr

    coverage = sample(mask, "ORM", weights, -1320, -920)
    rain = g.node(ue.MaterialExpressionScalarParameter, -905, -840, parameter_name="Rain",
                  default_value=.68, slider_min=0., slider_max=1.)
    # Slight shared distortion keeps the normals registered to the colour.
    warp = g.custom("Break regular courses", 2, -1650, 40, """
return UV + .12*sin(UV.yx*1.12+UV*.24)+.19*sin(UV.yx*.47);
""", UV=uv)
    samples = {}
    for i, (role, metres) in enumerate([("Duff", 2.), ("Track", 1.), ("Soil", 1.3)]):
        coords = g.custom(role, 2, -1350, 110+i*180, f"return P / {metres};", P=warp)
        for j, kind in enumerate(("BC", "N", "ORM")):
            samples[role, kind] = sample(images[role][kind], kind, coords, -1050+260*i, -550+j*455)

    def mix(kind, size, y, code):
        return g.custom(kind+" blend", size, -295, y, """
float wet = saturate(M.b*RainAmount);
float3 v = lerp(Duff, lerp(Grit, Mud, M.g), M.r);
""" + code, M=(coverage, "RGB"), Macro=(coverage, "A"), RainAmount=rain,
                        Duff=(samples["Duff", kind], "RGB"), Grit=(samples["Track", kind], "RGB"),
                        Mud=(samples["Soil", kind], "RGB"))

    colour = mix("BC", 3, -500, """
float3 tint = lerp(float3(.39,.52,.33),float3(.64,.64,.65),M.r);
return v*tint*(.61+Macro*.62)*(1-wet*.32);
""")
    normal = mix("N", 3, 0, "return normalize(lerp(v,float3(0,0,1),.16+.42*wet));")
    packed = mix("ORM", 3, 340, "return float3(v.r,lerp(v.g,.14,wet),0);")
    rough = g.node(ue.MaterialExpressionComponentMask, -46, 303, r=False, g=True)
    ao = g.node(ue.MaterialExpressionComponentMask, -46, 470, r=True, g=False)
    for pin in (rough, ao):
        if not EDIT.connect_material_expressions(packed, "", pin, "Input"):
            raise ValueError("Ground channel mask")
    return g.finish((colour, "", PROP.MP_BASE_COLOR), (normal, "", PROP.MP_NORMAL),
                    (rough, "", PROP.MP_ROUGHNESS), (ao, "", PROP.MP_AMBIENT_OCCLUSION))


def build(world):
    folder = assets.PROJECT / "Saved/Saltwind/Woodland"
    ue.SystemLibrary.execute_console_command(world, "Interchange.FeatureFlags.Import.PNG 0")
    images = {role: import_tile(folder, TILES, {k: f"T_NG_{role}_{k}.png" for k in SLOTS})
              for role in MANIFEST}
    for role in TINTS.keys() & images.keys():
        bc = images[role]["BC"]
        bc.set_editor_property("do_scale_mips_for_alpha_coverage", True)
        bc.set_editor_property("alpha_coverage_thresholds", ue.Vector4(0, 0, 0, .32))
    task = ue.AssetImportTask()
    task.filename = str(folder / "T_NG_TrackWeights.png")
    task.destination_path = TILES
    task.automated = True
    task.save = False
    TOOLS.import_asset_tasks([task])
    mask, = task.get_objects()
    mask.set_editor_property("srgb", False)
    mask.set_editor_property("compression_settings", SLOTS["ORM"][0])
    images["Soil"] = {k: assets.load(f"{assets.SURFACES}/Textures/T_SW_Soil_{k}") for k in SLOTS}
    parent = assets.load(f"{assets.SURFACES}/M_SW_Surface")
    result = {k: instance(DEST, k, parent, images[k], 100, .1) for k in ("Bark", "Boulder")}
    foliage = plant(images["Fern"])
    for role, tint in TINTS.items():
        tile = images["Broadleaf" if role == "Litter" else role]
        mat = TOOLS.create_asset("MI_NG_" + role, DEST, ue.MaterialInstanceConstant,
                                 ue.MaterialInstanceConstantFactoryNew())
        EDIT.set_material_instance_parent(mat, foliage)
        for key, image in tile.items():
            EDIT.set_material_instance_texture_parameter_value(mat, key, image)
        EDIT.set_material_instance_vector_parameter_value(mat, "Tint", ue.LinearColor(*tint, 1))
        EDIT.update_material_instance(mat)
        result[role] = mat
    result["Ground"] = ground(images, mask)
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    packages = [image for role in MANIFEST for image in images[role].values()]
    return result, [*packages, mask, foliage, *result.values()]
