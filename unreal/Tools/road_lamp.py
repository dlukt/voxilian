"""One hanging lamp, pivot on the underside of a Saltwind tie beam, in cm."""

import math
import sys
from itertools import pairwise
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from waystation.geometry import Mesh, UP, add, scale

DEST = "/Game/Weather"


def octagon(mesh, mat, profile):
    """Turn a radial profile. Each glass pane has its own full UV square."""
    angles = [(i+.5)*math.tau/8 for i in range(8)]
    rings = [[(r*math.cos(a), r*math.sin(a), z) for a in angles] for z, r in profile]
    for ring in (rings[0][::-1], rings[-1]):
        mesh.face(mat, ring, [(x, y) for x, y, _ in ring])
    for low, high in pairwise(rings):
        for i in range(8):
            w, h = math.dist(low[i-1], low[i]), math.dist(low[i], high[i])
            if mat == "Glass":
                w = h = 100
            mesh.face(mat, [low[i-1], low[i], high[i], high[i-1]], [(0, h), (w, h), (w, 0), (0, 0)])


def lamp():
    mesh = Mesh(330)
    mesh.bolt((0, 0, 0), (0, 0, -1), 5)
    # Interlocking iron links. Leave the holes open to the sky.
    for i in range(6):
        side = (0, 1, 0) if i % 2 else (1, 0, 0)
        centre = (0, 0, -5 - 5.2*i)
        loop = [add(centre, add(scale(side, 2.15*math.cos(a)), scale(UP, 3.45*math.sin(a))))
                for a in (k*math.tau/12 for k in range(12))]
        for j, b in enumerate(loop):
            mesh.bar(loop[j-1], b, 1., 1., .18, "Iron")

    octagon(mesh, "Copper", [(-54, 18), (-53, 19), (-51, 19), (-45, 9), (-42, 8)])
    octagon(mesh, "Iron", [(-43, 6), (-37, 6), (-36, 5)])
    octagon(mesh, "Copper", [(-38, 9), (-37, 9), (-34, 3), (-32, 2)])
    octagon(mesh, "Glass", [(-85, 11), (-53, 14)])
    octagon(mesh, "Iron", [(-86, 13), (-82, 13), (-81, 12)])
    octagon(mesh, "Copper", [(-91, 4), (-87, 13), (-85, 14), (-84, 14)])
    mesh.pin((0, 0, -90), (0, 0, -1), 2.6, 4)
    for i in range(8):
        a = (i+.5)*math.tau/8
        axis = (math.cos(a), math.sin(a), 0)
        def point(r, z):
            return add(scale(axis, r), (0, 0, z))
        mesh.bar(point(11, -84), point(14.1, -52), 1.4, 1.5, .2, "Iron")
        mesh.pin(point(12.8, -83), axis, .7, .55, "Copper", 8)
    return mesh


def main():
    import unreal as ue
    from waystation import assets
    from woodland.surfaces import Graph, PROP

    for name in ("M_NG_Opal", "SM_SW_RoadLamp"):
        if ue.EditorAssetLibrary.does_asset_exist(f"{DEST}/{name}"):
            raise ValueError(f"Author {name} in a fresh copy without the two lamp packages")
    g = Graph("Opal", DEST)
    base = g.node(ue.MaterialExpressionConstant3Vector, -250, -400, constant=ue.LinearColor(.32, .27, .18))
    uv = g.node(ue.MaterialExpressionTextureCoordinate, -760, -80)
    strength = g.node(ue.MaterialExpressionScalarParameter, -760, 150, parameter_name="Flame", default_value=0.)
    glow = g.custom("Opal panes", 3, -470, -80, """
float2 p = UV - float2(.5,.58);
float grain = .04*sin(68*UV.x + 3*sin(13*UV.y)) + .025*sin(117*UV.y + 6*UV.x);
float edge = smoothstep(0,.15,min(min(UV.x,1-UV.x),min(UV.y,1-UV.y)));
float wick = exp2(-dot(p,p) * 11);
return Flame * lerp(float3(1,.27,.055), float3(1,.62,.22), wick) *
    (.2 + edge + 4*wick) * (1 + grain);
""", UV=uv, Flame=strength)
    glass = g.finish((base, "", PROP.MP_BASE_COLOR), (glow, "", PROP.MP_EMISSIVE_COLOR))
    materials = {"Iron": assets.load("/Game/Waystation/M_SW_Iron"),
                 "Copper": assets.load("/Game/Surfaces/Saltwind/MI_SW_Copper"), "Glass": glass}
    part = lamp()
    asset = assets.static_mesh("RoadLamp", part, materials, DEST)
    world = ue.get_editor_subsystem(ue.UnrealEditorSubsystem).get_editor_world()
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    assets.check(asset, part, materials)
    for item in (glass, asset):
        if not ue.EditorAssetLibrary.save_loaded_asset(item, False):
            raise RuntimeError(f"Could not save {item}")
    ue.log("North Gate road lamp built and verified")


if __name__ == "__main__":
    main()
