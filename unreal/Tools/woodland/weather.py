"""Material variants for North Gate play. Retain the kit's study materials."""

import unreal as ue

from saltwind_shader import EDIT, SLOTS
from waystation import assets
from .surfaces import DEST as WOOD, Graph, PROP, TILES

DEST = "/Game/Weather"


def vector(g, name, x, y, *values):
    return g.node(ue.MaterialExpressionVectorParameter, x, y, parameter_name=name,
                  default_value=ue.LinearColor(*values))


def storm(g):
    # Seconds on the 256 s loop, precipitation, surface film, standing water.
    return vector(g, "Storm", -2400, -1550, 0, 0, .9, .9)


def cover(g, pos):
    grid = vector(g, "Grid", -2600, -2030, 0, 0, 1, 1)
    uv = g.custom("World columns", 2, -2160, -2030, """
return (float2(P.y,-P.x)*.01 + Grid.xy)*float2(Grid.z,RowScale);
""", P=pos, Grid=grid, RowScale=(grid, "A"))
    mask = g.node(ue.MaterialExpressionTextureSampleParameter2D, -1790, -2070,
                  parameter_name="SkyCover", texture=assets.load(f"{TILES}/T_NG_TrackWeights"),
                  sampler_type=SLOTS["ORM"][1])
    if not EDIT.connect_material_expressions(uv, "", mask, "UVs"):
        raise ValueError("Check sky cover coordinates")
    return mask, "RGB"


def water(g, pos):
    state = storm(g)
    exposed = cover(g, pos)
    rain = g.custom("Exposed ground", 1, -1300, -1670, """
return Wet*Map.g*(1-step(.001,Map.r));
""", Wet=(state, "B"), Map=exposed)
    pools = g.custom("Water in ruts", 1, -1300, -1370, """
return Pool*Map.g*(1-step(.001,Map.r));
""", Pool=(state, "A"), Map=exposed)
    return rain, pools, state


def ripples(g, normal, film, rain, state, pos, paving):
    # Two independent sets of short-lived capillary rings. Work in cm on
    # the surface itself so impacts follow the actual lows in the mesh.
    return g.custom("Rain rings", 3, 560, -50, """
float2 slope = 0;
float2 uv = Pos.xy / 35.;
[unroll] for (int i=0; i<2; ++i)
{
    float2 cell = floor(uv);
    float3 h = frac(cell.xyx * float3(.1031,.1030,.0973));
    h += dot(h,h.yzx + 33.33);
    h = frac((h.xxy + h.yzz)*h.zyx);
    float2 delta = frac(uv)-(.32+.36*h.xy);
    float r = length(delta);
    float age = frac(State.x*(210.+floor(h.z*162.))/256. + h.y);
    float offset = (r - age*.31)*30.;
    float wave = exp2(-offset*offset) - .55*exp2(-pow(abs(offset+1.25),2.));
    slope += wave * (1.-age) * delta/max(.025,r);
    uv = uv.yx*1.39 + 2.351;
    slope = slope.yx;
}
float fade = 1.-smoothstep(800.,1900.,distance(Pos,Eye));
float amount = fade * State.y * saturate(Gravel.y + Cover*.29);
""" + ("slope = float2(slope.x, -slope.y);\n" if paving else "slope = float2(slope.y,-slope.x);\n") +
                    "return normalize(Base + float3(slope*(amount*.24),0));",
                    Base=normal, Gravel=film, Cover=rain, Pos=pos, State=state,
                    Eye=g.node(ue.MaterialExpressionCameraPositionWS, 20, -900))


def street():
    # The town's open plaza and the floors below its roofs share one section.
    g = Graph("Outside", DEST, assets.load(f"{assets.SURFACES}/M_SW_Surface"))
    value, = [e for e in EDIT.get_material_expressions(g.mat) if isinstance(e, ue.MaterialExpressionSaturate)]
    wet, = EDIT.get_inputs_for_material_expression(g.mat, value)
    pos = g.node(ue.MaterialExpressionWorldPosition, -2560, -1720)
    amount = g.custom("Under cover", 1, -1210, -1020, """
return Wet*Map.g*(1-step(.001,Map.r));
""", Wet=wet, Map=cover(g, pos))
    if not EDIT.connect_material_expressions(amount, "", value, "Input"):
        raise ValueError("Check street wetness")
    return g.finish()


def absolute(g):
    return g.node(ue.MaterialExpressionWorldPosition, -2480, 1270,
                  world_position_shader_offset=ue.WorldPositionIncludedOffsets.WPT_EXCLUDE_ALL_SHADER_OFFSETS)


def wind(leaves):
    parent = f"{WOOD}/M_NG_Foliage" if leaves else f"{assets.SURFACES}/M_SW_Surface"
    g = Graph("Crown" if leaves else "Bough", DEST, assets.load(parent))
    # Bound Nanite's cluster expansion. Trunks and leaves on a tree share
    # the bend. The leaf tips get a second, smaller flutter.
    g.mat.set_editor_property("max_world_position_offset_displacement", 19.)
    zero = g.node(ue.MaterialExpressionConstant3Vector, -2850, 1000, constant=ue.LinearColor(0, 0, 0))
    space = ue.MaterialPositionTransformSource
    root = g.node(ue.MaterialExpressionTransformPosition, -2490, 950,
                  transform_source_type=space.TRANSFORMPOSSOURCE_INSTANCE,
                  transform_type=space.TRANSFORMPOSSOURCE_WORLD)
    if not EDIT.connect_material_expressions(zero, "", root, "Input"):
        raise ValueError("Check instance pivot")
    state = storm(g)
    plant = vector(g, "Plant", -2130, 1470, 900, 12, 1, 0)
    offset = g.custom("Gusts down the road", 3, -1360, 1120, """
float t = State.x*.0245436926;
float p = frac(dot(Root.xy,float2(.001163,.001529)))*6.2831853;
float travel = dot(Root.xy,float2(.00091,.00237));
float gust = .74 + .26*sin(33*t-travel);
float bend = .46 + .30*sin(61*t+p) + .21*sin(105*t+3.1*p);
float height = saturate((P.z-Root.z)/Plant.x);
float gain = height * (.16+.84*State.y) * gust;
float side = .23*sin(49*t+p*1.8);
float3 delta = float3(side+.22*bend,bend,-.15*abs(bend))*Plant.y*height;
""" + ("""
float w = dot(P-Root,float3(.029,.013,.067));
delta += float3(.68,1.,.36)*sin(286*t+w+p)*Plant.z;
""" if leaves else "") + """
return gain*delta*(1-smoothstep(2200.,4200.,distance(Eye,Root)));
""", P=absolute(g), Root=root, State=state, Plant=plant,
                      Eye=g.node(ue.MaterialExpressionCameraPositionWS, -2440, 1580))
    outputs = [(offset, "", PROP.MP_WORLD_POSITION_OFFSET)]
    if leaves:
        colour = EDIT.get_material_property_input_node(g.mat, PROP.MP_BASE_COLOR)
        orm = EDIT.get_material_property_input_node(g.mat, PROP.MP_ROUGHNESS)
        wet = g.custom("Leaf film", 3, -290, -530, "return Leaf * (1.-.14*Water);",
                       Leaf=colour, Water=(state, "B"))
        shine = g.custom("Beading", 1, -290, -320, "return lerp(Rough,.29,.65*Water);",
                         Rough=(orm, "G"), Water=(state, "B"))
        outputs.extend([(wet, "", PROP.MP_BASE_COLOR), (shine, "", PROP.MP_ROUGHNESS)])
    return g.finish(*outputs)


def shower():
    g = Graph("Shower", DEST)
    g.mat.set_editor_property("used_with_nanite", False)
    g.mat.set_editor_property("two_sided", True)
    g.mat.set_editor_property("blend_mode", ue.BlendMode.BLEND_TRANSLUCENT)
    g.mat.set_editor_property("shading_model", ue.MaterialShadingModel.MSM_UNLIT)
    # After motion blur has no scene depth test in UE 5.9. A drop above
    # a ridge would then be visible through it from the bench.
    g.mat.set_editor_property("translucency_pass", ue.MaterialTranslucencyPass.MTP_AFTER_DOF)
    g.mat.set_editor_property("enable_responsive_aa", True)
    state = storm(g)
    uv, start, flight, seed = [g.node(ue.MaterialExpressionTextureCoordinate, -2360, 250*i,
                                       coordinate_index=i) for i in range(4)]
    eye = g.node(ue.MaterialExpressionCameraPositionWS, -2380, 960)
    # A repeating volume in world space. Only recycle streaks beyond the
    # fade radius. Each speed completes whole turns in the 256 s clock.
    offset = g.custom("Wind driven drops", 3, -1120, 610, """
float turns = State.x / 256.;
float2 drift = float2(2.,7.)*turns;
float2 xy = (frac(Start + drift - Eye.xy/4400.) - .5) * 4400. + Eye.xy;
float speed = Flight.y;
float z = frac(Flight.x-speed*turns)*1400.;
float3 centre = float3(xy,z);
float3 along = float3(8800.,30800.,-1400.*speed)/256.;
float3 delta = centre - Eye;
float3 crosswise = normalize(cross(along,delta) + .0001);
float width = max(.14,length(delta)*.00132)*(.68+.55*Seed.y);
float shutter = .011+.017*Seed.y;
return centre-P + along*((UV.y-.5)*shutter) + crosswise*((UV.x-.5)*width);
""", UV=uv, Start=start, Flight=flight, Seed=seed, P=absolute(g), Eye=eye, State=state)
    pos = g.node(ue.MaterialExpressionWorldPosition, -2510, -1760)
    alpha = g.custom("Shelter and forest", 1, -700, 160, """
float d = distance(P,Eye);
float fade = smoothstep(48.,175.,d)*(1.-smoothstep(1100.,2150.,d));
float wet = smoothstep(0.,.16,State.y-.83*Seed.x);
float core = 1.-abs(UV.x*2.-1.);
float streak = 4.*UV.y*(1.-UV.y);
float uncovered = (1.-step(.001,Map.r)) + step(.001,Map.r)*step(Map.r*25500.,P.z);
return uncovered*Map.g*fade*wet*core*streak*(.18+.21*Seed.y);
""", State=state, Map=cover(g, pos), Eye=eye, P=pos, UV=uv, Seed=seed)
    light = vector(g, "Light", -1140, -670, 0, 0, 0, 0)
    colour = g.custom("Drops in lamplight", 3, -670, -550, """
float a = distance(P,float3(3100.,450.,281.));
float b = distance(P,float3(Light.y,150.,281.));
float lit = Light.z*(1.-smoothstep(70.,610.,min(a,b)));
return lerp(float3(.51,.61,.7),float3(.115,.155,.21),Light.x)
     + lit*float3(.44,.19,.048);
""", Light=light, P=pos)
    return g.finish((offset, "", PROP.MP_WORLD_POSITION_OFFSET), (alpha, "", PROP.MP_OPACITY),
                    (colour, "", PROP.MP_EMISSIVE_COLOR))
