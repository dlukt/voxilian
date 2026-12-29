"""Install the optional, local CC0 preview materials. See docs/world-editor.md."""
import hashlib
import json
from pathlib import Path
from urllib.request import Request, urlopen

HERE = Path(__file__).resolve().parent
SOURCES = json.loads((HERE / "polyhaven.json").read_text())
CACHE = HERE.parents[1] / "build/world-editor/textures"
DEST = "/Game/PreviewSurfaces"


def texture_files():
    for source, spec in SOURCES.items():
        for channel, sha256 in spec["maps"].items():
            file = CACHE / f"{source}_{channel}_1k.jpg"
            yield file, source, "diff" if channel == "diffuse" else channel, sha256


def matches(path, digest):
    return path.is_file() and hashlib.sha256(path.read_bytes()).hexdigest() == digest


def download():
    CACHE.mkdir(parents=True, exist_ok=True)
    for file, name, _, digest in texture_files():
        if matches(file, digest):
            continue
        print(f"Downloading {file.name} from Poly Haven")
        url = f"https://dl.polyhaven.org/file/ph-assets/Textures/jpg/1k/{name}/{file.name}"
        req = Request(url, headers={"User-Agent": "Voxilian-WorldBuilder/1.0 (local editor materials)"})
        with urlopen(req, timeout=60) as response:
            data = response.read(4 << 20)
        if hashlib.sha256(data).hexdigest() != digest:
            raise RuntimeError(f"Unexpected data for {file.name}")
        file.write_bytes(data)


def import_maps():
    textures = {}
    tasks = []
    for path, name, channel, digest in texture_files():
        if not matches(path, digest):
            raise RuntimeError(f"Missing or changed {path.name}")
        asset = f"{DEST}/Textures/{path.stem}"
        if not assets.does_asset_exist(asset):
            job = ue.AssetImportTask()
            job.filename = str(path)
            job.destination_path = DEST + "/Textures"
            job.automated = True
            job.replace_existing = False
            job.save = False
            tasks.append(job)
        textures[name, channel] = asset
    if tasks:
        tools.import_asset_tasks(tasks)
    compression = ue.TextureCompressionSettings
    for (name, channel), asset in textures.items():
        texture = assets.load_asset(asset)
        if not texture:
            raise RuntimeError(f"Cannot load {asset}")
        texture.set_editor_property("compression_settings", {
            "diff": compression.TC_DEFAULT, "nor_dx": compression.TC_NORMALMAP,
            "arm": compression.TC_MASKS,
        }[channel])
        texture.set_editor_property("srgb", channel == "diff")
        if not assets.save_loaded_asset(texture):
            raise RuntimeError(f"Cannot save {asset}")
        textures[name, channel] = texture
    return textures


def make_parent(textures, translucent=False):
    """Project in world centimetres so a long merged wall never stretches a tile."""
    name = "M_AtlasClear" if translucent else "M_Atlas"
    if assets.does_asset_exist(f"{DEST}/{name}"):
        return assets.load_asset(f"{DEST}/{name}")
    mat = tools.create_asset(name, DEST, ue.Material, ue.MaterialFactoryNew())
    mat.set_editor_property("tangent_space_normal", False)
    mel.set_base_material_usage(mat, ue.MaterialUsage.MATUSAGE_INSTANCED_STATIC_MESHES)

    def node(cls, x, y, **fields):
        expr = mel.create_material_expression(mat, cls, x, y)
        for key, value in fields.items():
            expr.set_editor_property(key, value)
        return expr

    def wire(src, dest, target, out=""):
        if not mel.connect_material_expressions(src, out, dest, target):
            raise RuntimeError(f"Cannot connect {src} to {target}")

    def custom(x, y, desc, output, code, **sources):
        inputs = []
        for label in sources:
            item = ue.CustomInput()
            item.set_editor_property("input_name", label)
            inputs.append(item)
        expr = node(ue.MaterialExpressionCustom, x, y, description=desc, output_type=output,
                    code=code, inputs=inputs)
        for label, src in sources.items():
            wire(src, expr, label)
        return expr

    def finish(outputs):
        for expr, out, prop in outputs:
            if not mel.connect_material_property(expr, out, prop):
                raise RuntimeError(f"Cannot connect {prop}")
        mel.recompile_material(mat)
        if not assets.save_loaded_asset(mat):
            raise RuntimeError(f"Cannot save {name}")
        return mat

    props = ue.MaterialProperty
    pos = node(ue.MaterialExpressionWorldPosition, -1550, 0)
    normal = node(ue.MaterialExpressionVertexNormalWS, -1550, 210)
    tint = node(ue.MaterialExpressionVectorParameter, -820, -590,
                parameter_name="Tint", default_value=ue.LinearColor(1, 1, 1, 1))
    glow = node(ue.MaterialExpressionVectorParameter, -380, -590,
                parameter_name="Glow", default_value=ue.LinearColor(0, 0, 0, 1))
    if translucent:
        mat.set_editor_property("blend_mode", ue.BlendMode.BLEND_TRANSLUCENT)
        mat.set_editor_property("translucency_lighting_mode",
                                ue.TranslucencyLightingMode.TLM_SURFACE_PER_PIXEL_LIGHTING)
        opacity = node(ue.MaterialExpressionScalarParameter, -800, -350,
                       parameter_name="Opacity", default_value=.25)
        rim = node(ue.MaterialExpressionFresnel, -800, -160)
        alpha = custom(-380, -250, "Reflective edges", ue.CustomMaterialOutputType.CMOT_FLOAT1,
                       "return lerp(Amount, 1.0, Edge);", Amount=opacity, Edge=rim)
        rough = node(ue.MaterialExpressionConstant, -380, 0, r=.14)
        ripple = node(ue.MaterialExpressionScalarParameter, -800, 280,
                      parameter_name="Ripple", default_value=0.)
        waves = custom(-380, 320, "Water ripples", ue.CustomMaterialOutputType.CMOT_FLOAT3,
                       """float2 wave = sin(P.xy*.18 + P.yx*.035) + sin(P.yx*.13 - P.xy*.082);
return normalize(N + float3(wave * Strength, 0));""", P=pos, N=normal, Strength=ripple)
        return finish([(tint, "", props.MP_BASE_COLOR), (glow, "", props.MP_EMISSIVE_COLOR),
                       (alpha, "", props.MP_OPACITY), (rough, "", props.MP_ROUGHNESS),
                       (waves, "", props.MP_NORMAL)])

    period = node(ue.MaterialExpressionScalarParameter, -1550, 380,
                  parameter_name="TileCentimetres", default_value=200.0)
    variation = node(ue.MaterialExpressionScalarParameter, -1550, 550,
                     parameter_name="GroundVariation", default_value=0.0)
    # The same low-frequency field bends the albedo, normal and ARM maps.
    # Leave cut stone, shingles and wood perfectly straight.
    uv = custom(-1180, 30, "Metre grid", ue.CustomMaterialOutputType.CMOT_FLOAT2,
                """float2 plane = abs(N.z) > .5 ? P.xy : float2(abs(N.x) > .5 ? P.y : P.x, -P.z);
float2 tile = plane / max(1.0, Period);
float2 offset = sin(tile.yx * 0.63 + tile.xy * 0.33) + 0.5 * sin(tile.xy * 1.17 - tile.yx);
return tile + offset * Warp * 0.36;""", P=pos, N=normal, Period=period, Warp=variation)

    def sample(param, channel, sampler, y):
        tex = node(ue.MaterialExpressionTextureSampleParameter2D, -860, y,
                   parameter_name=param, texture=textures["leafy_grass", channel], sampler_type=sampler)
        wire(uv, tex, "UVs")
        return tex

    sampler = ue.MaterialSamplerType
    color = sample("Albedo", "diff", sampler.SAMPLERTYPE_COLOR, -350)
    packed = sample("OcclusionRoughnessMetal", "arm", sampler.SAMPLERTYPE_MASKS, 0)
    bump = sample("NormalDX", "nor_dx", sampler.SAMPLERTYPE_NORMAL, 360)
    base = custom(-370, -315, "Broad ground variation", ue.CustomMaterialOutputType.CMOT_FLOAT3,
                  """float2 cell = P.xy / 780.0;
float2 blend = smoothstep(0.0, 1.0, frac(cell));
float2 grid = floor(cell);
// Integer lattice offsets give each shared corner the same hash.
uint2 ij = asuint(int2(grid));
uint4 h = (ij.x * 1597334677u + ij.y * 3812015801u) + uint4(0u,1597334677u,3812015801u,1114383182u);
h = (h ^ (h >> 16)) * 2246822519u;
float4 v = float4(h >> 8) * (1.0 / 16777216.0);
float field = lerp(lerp(v.x, v.y, blend.x), lerp(v.z, v.w, blend.x), blend.y);
float3 shade = lerp(float3(0.56,0.65,0.77), float3(1.30,1.10,0.88), field);
return Albedo.rgb * TintColor.rgb * lerp(1.0, shade, Warp);""",
                  Albedo=color, TintColor=tint, P=pos, Warp=variation)
    normals = custom(-380, 360, "World normals", ue.CustomMaterialOutputType.CMOT_FLOAT3,
                     """float3 U = abs(N.z) > .5 || abs(N.x) <= .5 ? float3(1,0,0) : float3(0,1,0);
float3 V = abs(N.z) > .5 ? float3(0,1,0) : float3(0,0,-1);
return normalize(N * Detail.z + U * Detail.x + V * Detail.y);""", N=normal, Detail=bump)
    physical = node(ue.MaterialExpressionVectorParameter, -850, 710,
                    parameter_name="Finish", default_value=ue.LinearColor(1, 0, 0, 1))
    rough = custom(-380, -40, "Roughness", ue.CustomMaterialOutputType.CMOT_FLOAT1,
                   "return clamp(ARM.g * Finish.r, .06, 1.0);", ARM=packed, Finish=physical)
    metal = custom(-380, 140, "Metallic", ue.CustomMaterialOutputType.CMOT_FLOAT1,
                   "return max(ARM.b, Finish.g);", ARM=packed, Finish=physical)
    return finish([(base, "", props.MP_BASE_COLOR), (normals, "", props.MP_NORMAL),
                   (packed, "R", props.MP_AMBIENT_OCCLUSION), (glow, "", props.MP_EMISSIVE_COLOR),
                   (rough, "", props.MP_ROUGHNESS), (metal, "", props.MP_METALLIC)])


def new_instance(slot, parent):
    label = f"MI_{slot}"
    if assets.does_asset_exist(f"{DEST}/{label}"):
        return None
    instance = tools.create_asset(label, DEST, ue.MaterialInstanceConstant,
                                  ue.MaterialInstanceConstantFactoryNew())
    mel.set_material_instance_parent(instance, parent)
    return instance


def finish_instance(instance, tint, glow=(0., 0., 0.)):
    for key, value in [("Tint", tint), ("Glow", glow)]:
        mel.set_material_instance_vector_parameter_value(instance, key, ue.LinearColor(*value, 1.))
    mel.update_material_instance(instance)
    if not assets.save_loaded_asset(instance):
        raise RuntimeError(f"Cannot save {instance.get_name()}")


def install():
    maps = import_maps()
    parent = make_parent(maps)
    tints = {"grass": (.24, .61, .38), "moss": (.18, .38, .20),
             "limestone": (1.35, 1.35, 1.38), "slate": (.42, .62, .79),
             "basalt": (.24, .26, .36), "soil": (.79, .64, .49), "timber": (.47, .39, .32),
             "shingle": (.49, .62, .86), "cobble": (.74, .82, .93), "clay": (1.3, 1.34, 1.61),
             "leaves": (.09, .43, .32), "reed": (.52, .78, .35), "canvas": (.71, .58, .34),
             "cloth": (.52, .11, .13), "copper": (3.85, 1.8, .91), "iron": (1.2, 1.52, 1.9),
             "snow": (.96, 1.07, 1.28), "ice": (.37, .71, .93), "obsidian": (.54, .52, 1.03),
             "ash": (3.5, 3.9, 4.7), "ember": (4., .63, .22)}
    variations = {"grass": 1., "moss": 1., "soil": .68, "gravel": .45, "leaves": .85,
                  "snow": .2, "sand": .7, "ash": .5}
    finishes = {"ice": (.28, 0.), "obsidian": (.25, .12), "copper": (.58, .86), "iron": (.73, .8)}
    for name, spec in SOURCES.items():
        for slot in spec["slots"]:
            instance = new_instance(slot, parent)
            if not instance:
                continue
            for key, channel in [("Albedo", "diff"), ("NormalDX", "nor_dx"), ("OcclusionRoughnessMetal", "arm")]:
                mel.set_material_instance_texture_parameter_value(instance, key, maps[name, channel])
            mel.set_material_instance_scalar_parameter_value(instance, "TileCentimetres", spec["cm"])
            mel.set_material_instance_scalar_parameter_value(instance, "GroundVariation", variations.get(slot, 0.))
            rough, metal = finishes.get(slot, (1., 0.))
            mel.set_material_instance_vector_parameter_value(instance, "Finish", ue.LinearColor(rough, metal, 0., 1.))
            glow = (2.1, .17, .01) if slot == "ember" else (0., 0., 0.)
            finish_instance(instance, tints.get(slot, (1., 1., 1.)), glow)

    clear = make_parent(maps, translucent=True)
    for slot, tint, alpha, glow in (
        ("glass", (.32, .59, .66), .2, (0., 0., 0.)),
        ("water", (.018, .15, .20), .79, (0., 0., 0.)),
        ("crystal", (.07, .42, .48), .72, (.07, .79, .84)),
        ("portal", (.19, .06, .37), .67, (.54, .11, 1.12)),
    ):
        instance = new_instance(slot, clear)
        if instance:
            mel.set_material_instance_scalar_parameter_value(instance, "Opacity", alpha)
            mel.set_material_instance_scalar_parameter_value(instance, "Ripple", .07 if slot == "water" else 0.)
            finish_instance(instance, tint, glow)
    ue.log("Voxilian surfaces ready")


if __name__ == "__main__":
    try:
        import unreal as ue
    except ImportError:
        download()
    else:
        assets = ue.EditorAssetLibrary
        mel = ue.MaterialEditingLibrary
        tools = ue.AssetToolsHelpers.get_asset_tools()
        install()
