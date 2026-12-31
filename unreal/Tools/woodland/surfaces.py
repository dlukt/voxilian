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
    def __init__(self, name, dest=DEST, parent=None):
        if parent:
            self.mat = TOOLS.duplicate_asset("M_NG_" + name, dest, parent)
            return
        self.mat = TOOLS.create_asset("M_NG_" + name, dest, ue.Material, ue.MaterialFactoryNew())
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


def canvas():
    g = Graph("Canvas")
    g.mat.set_editor_property("two_sided", True)
    uv = g.node(ue.MaterialExpressionTextureCoordinate, -760, -80)
    dye = g.custom("Market awning", 3, -470, -80, """
float band = abs(frac(UV.x*1.25)-.5);
float edge = clamp(fwidth(UV.x)*1.25,.004,.13);
float stripe = smoothstep(.34-edge,.34+edge,band);
float fade = .95 + .05*sin(17*UV.x+2*sin(8*UV.y));
return lerp(float3(.51,.38,.22),float3(.12,.18,.18),stripe)*fade;
""", UV=uv)
    rough = g.node(ue.MaterialExpressionConstant, -340, 140, r=.87)
    return g.finish((dye, "", PROP.MP_BASE_COLOR), (rough, "", PROP.MP_ROUGHNESS))


def lantern_glass():
    # Frosted panes with a warm centre and darker edges behind the sash.
    # The separate rectangular lights illuminate the rooms on every preset.
    g = Graph("LanternGlass")
    g.mat.set_editor_property("shading_model", ue.MaterialShadingModel.MSM_UNLIT)
    uv = g.node(ue.MaterialExpressionTextureCoordinate, -760, -80)
    glow = g.custom("Frosted lantern glass", 3, -470, -80, """
float2 p = UV - .5;
float grain = .04*sin(68*UV.x + 3*sin(13*UV.y)) + .025*sin(117*UV.y + 6*UV.x);
float edge = 1 - smoothstep(.35, .50, max(abs(p.x), abs(p.y)));
float core = exp2(-dot(p, p) * 10);
float3 amber = lerp(float3(1.,.34,.08), float3(1.,.68,.30), core);
return amber * (.35 + edge + 4*core) * (1 + grain);
""", UV=uv)
    return g.finish((glow, "", PROP.MP_EMISSIVE_COLOR))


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


def ground(images, mask, paving=False, *, weather=None):
    name = "Paving" if paving else "Ground"
    g = Graph("Wet" + name, weather.DEST) if weather else Graph(name)
    local = g.node(ue.MaterialExpressionTextureCoordinate, -2200, 35)
    pos = g.node(ue.MaterialExpressionWorldPosition, -2200, -535)
    if paving:
        # UV0 follows the bent stone courses. Carry the track and water
        # continuously across the four strips in the terrain's (X, Z+40) metres.
        uv = g.custom("Road metres", 2, -1900, -410, "return float2(P.y,-P.x)*.01+float2(0,40);", P=pos)
    else:
        uv = local
    weights = g.custom("North Gate extent", 2, -1620, -500,
                       "return (UV + float2(50,56)) / float2(100,77);", UV=uv)

    def sample(image, kind, coords, x, y):
        expr = g.node(ue.MaterialExpressionTextureSample, x, y, texture=image, sampler_type=SLOTS[kind][1],
                      sampler_source=ue.SamplerSourceMode.SSM_WRAP_WORLD_GROUP_SETTINGS)
        if not EDIT.connect_material_expressions(coords, "", expr, "UVs"):
            raise ValueError(f"Invalid coordinates for {image.get_name()}")
        return expr

    coverage = sample(mask, "ORM", weights, -1320, -920)
    if weather:
        rain, standing, storm = weather.water(g, pos)
    else:
        rain = standing = g.node(ue.MaterialExpressionScalarParameter, -905, -840, parameter_name="Rain",
                                 default_value=.90, slider_min=0., slider_max=1.)
    # Slight shared distortion keeps the normals registered to the colour.
    warp = g.custom("Break regular courses", 2, -1650, 40, """
return UV + .12*sin(UV.yx*1.12+UV*.24)+.19*sin(UV.yx*.47);
""", UV=uv)
    samples = {}
    for i, (role, metres) in enumerate([("Duff", 2.), ("Track", 1.), ("Soil", 1.3)]):
        coords = g.custom(role, 2, -1350, 110+i*180, f"return P / {metres};", P=warp)
        for j, kind in enumerate(("BC", "N", "ORM")):
            samples[role, kind] = sample(images[role][kind], kind, coords, -1050+260*i, -550+j*455)

    if paving:
        coords = g.custom("Stone courses", 2, -1360, 780, "return P / 1.5;", P=local)
        for j, kind in enumerate(("BC", "N", "ORM")):
            samples["Cobbles", kind] = sample(images["Cobbles"][kind], kind, coords, -275, -815+j*450)
        margin = g.custom("Silt at the edge", 1, -621, 755, """
float2 inset = min(P-float2(0,4),float2(14,14)-P);
float edge = min(inset.x,inset.y);
float wear = saturate(.72 - Noise*.55 + (Gravel.g-.12)*1.6 + (Stone.g-.2)*.7);
return smoothstep(.015,.205,edge-wear*.84);
""", P=uv, Noise=(coverage, "A"), Gravel=(samples["Track", "BC"], "RGB"),
                          Stone=(samples["Cobbles", "BC"], "RGB"))

    # Z is the interpolated surface in cm. Water collects in low stretches
    # of each wheel mark. Vary the edge with small gravel and a wider swale.
    film = g.custom("Collected rain", 2, -546, -1140, """
float wet = saturate(M.b*RainAmount);
float hollow = smoothstep(.18,1.9,-P.z);
float edge = saturate(1.12-Gravel.g*1.95);
float pool = smoothstep(.49,.74,saturate(M.b*Standing)*(.32+.71*hollow+.3*Macro)*edge);
return float2(wet,pool);
""", M=(coverage, "RGB"), Macro=(coverage, "A"), RainAmount=rain, Standing=standing, P=pos,
                    Gravel=(samples["Track", "BC"], "RGB"))

    def mix(kind, size, y, code):
        extra = {}
        if paving:
            extra = dict(Stone=(samples["Cobbles", kind], "RGB"), Cover=margin)
        return g.custom(kind+" blend", size, 45, y, """
float wet = Film.x;
float pool = Film.y;
float3 v = lerp(Duff, lerp(Grit, Mud, M.g), M.r);
""" + code, M=(coverage, "RGB"), Macro=(coverage, "A"), RainAmount=rain, Film=film, **extra,
                        Duff=(samples["Duff", kind], "RGB"), Grit=(samples["Track", kind], "RGB"),
                        Mud=(samples["Soil", kind], "RGB"))

    colour = mix("BC", 3, -500, """
float3 tint = lerp(float3(.39,.52,.33),float3(.41,.39,.395),M.r);
v = v*tint*(.5+Macro*.75)*(1-wet*.48);
""" + ("return lerp(v,Stone*float3(1,.93,.8)*(.31+.45*Macro)*(1-wet*.28),Cover);" if paving else "return v;"))
    # Paver tangent axes point north and west. Track axes point east and south.
    normal = mix("N", 3, 0, """
v = lerp(v,float3(0,0,1),lerp(.13+.33*wet,.964,pool));
""" + ("""
v = lerp(float3(-v.y,-v.x,v.z),lerp(Stone,float3(0,0,1),.17*wet),Cover);
""" if paving else "") + "return normalize(v);")
    if weather:
        normal = weather.ripples(g, normal, film, rain, storm, pos, paving)
    packed = mix("ORM", 3, 340, """
v.g = lerp(lerp(v.g,.24,wet),.079,pool);
""" + ("""
Stone.g = lerp(Stone.g,.115,saturate(.71*RainAmount+.37*wet+.34*(.5-Macro)*saturate(RainAmount*4.)));
v = lerp(v,Stone,Cover);
""" if paving else "") + "return float3(v.rg,0);")
    rough = g.node(ue.MaterialExpressionComponentMask, 271, 303, r=False, g=True)
    ao = g.node(ue.MaterialExpressionComponentMask, 271, 470, r=True, g=False)
    for pin in (rough, ao):
        if not EDIT.connect_material_expressions(packed, "", pin, "Input"):
            raise ValueError("Ground channel mask")
    return g.finish((colour, "", PROP.MP_BASE_COLOR), (normal, "", PROP.MP_NORMAL),
                    (rough, "", PROP.MP_ROUGHNESS), (ao, "", PROP.MP_AMBIENT_OCCLUSION))


def rock_surface(parent):
    # The scan atlas includes large occluded patches even on exposed faces
    # of the individual rocks. Keep a little cavity detail and let the scene
    # supply the shadows. Do not change the timber or paving shader.
    rock = TOOLS.duplicate_asset("M_NG_Boulder", DEST, parent)
    sample = EDIT.get_material_property_input_node(rock, PROP.MP_AMBIENT_OCCLUSION)
    strength = EDIT.create_material_expression(rock, ue.MaterialExpressionLinearInterpolate, -215, 475)
    strength.set_editor_property("const_a", .82)
    strength.set_editor_property("const_b", 1.)
    if (not EDIT.connect_material_expressions(sample, "R", strength, "Alpha")
            or not EDIT.connect_material_property(strength, "", PROP.MP_AMBIENT_OCCLUSION)):
        raise ValueError("Check the rock occlusion channel")
    EDIT.recompile_material(rock)
    return rock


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
    for role in ("Soil", "Cobbles"):
        images[role] = {k: assets.load(f"{assets.SURFACES}/Textures/T_SW_{role}_{k}") for k in SLOTS}
    parent = assets.load(f"{assets.SURFACES}/M_SW_Surface")
    rock = rock_surface(parent)
    result = {"Bark": instance(DEST, "Bark", parent, images["Bark"], 100, .1),
              "Boulder": instance(DEST, "Boulder", rock, images["Boulder"], 100, .1)}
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
    result["Paving"] = ground(images, mask, paving=True)
    result["Canvas"] = canvas()
    result["LanternGlass"] = lantern_glass()
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    packages = [image for role in MANIFEST for image in images[role].values()]
    return result, [*packages, mask, rock, foliage, *result.values()]
