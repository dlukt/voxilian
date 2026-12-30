"""Place the two roadside assemblies once, or verify their saved transforms."""

import hashlib
import math
import os
import sys
from pathlib import Path

import unreal as ue

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).parent))
from waystation import assets, court, fossil
from waystation.layout import Placement, assembly, rest
from woodland.land import HIGH, LOW, REST
from woodland.place import woodland
from north_gate_daylight import daylight

MAP = "/Game/Maps/NorthGate"
DEST = "/Game/NorthGate"
REVISION = "64708a4af21d68db490134f6950fb89a6bdaacd7"
ORIGIN = (3100, 800, 0)
FOLDER = "North Gate/Waystation"
REST_FOLDER = "North Gate/Forest rest"
KEEP = ue.AttachmentRule.KEEP_WORLD


def paving(world, bake):
    if not bake:
        return {key: assets.load(f"{DEST}/SM_SW_{key}") for key in court.STRIPS}
    if (assets.PROJECT / "Content/NorthGate").exists():
        raise FileExistsError("Use a development copy with no Content/NorthGate directory")
    heights = (Path(os.environ["VOXILIAN_SITE_OUTPUT"]) / "court.bin").read_bytes()
    materials = {"Cobbles": assets.load(f"{assets.SURFACES}/MI_SW_Cobbles")}
    parts = {key: court.paving(key, heights) for key in court.STRIPS}
    meshes = {key: assets.static_mesh(key, part, materials, DEST) for key, part in parts.items()}
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    for key, mesh in meshes.items():
        assets.check(mesh, parts[key], materials)
    return meshes


def origin(piece):
    return ue.Vector(*(a + b for a, b in zip(ORIGIN, piece.xyz)))


def rest_pieces():
    west, east, north, south = REST
    centre = (-50*(north+south), 50*(west+east), 0)
    return [Placement(p.part, tuple(a+b-c for a, b, c in zip(centre, p.xyz, ORIGIN)), p.yaw) for p in rest()]


def place(actors, planned, meshes):
    anchor = actors.spawn_actor_from_class(ue.NorthGateSite, ue.Vector(*ORIGIN))
    anchor.set_actor_label("Waystation")
    anchor.set_folder_path(FOLDER)
    anchor.set_editor_property("site_min", ue.IntVector(*LOW))
    anchor.set_editor_property("site_max", ue.IntVector(*HIGH))
    anchor.set_editor_property("snapshot_hash", REVISION)
    pieces = []
    second = set(rest_pieces())
    for i, piece in enumerate(planned):
        actor = actors.spawn_actor_from_class(ue.StaticMeshActor, origin(piece), ue.Rotator(yaw=piece.yaw))
        actor.set_actor_label(f"{piece.part} {i + 1:03}")
        actor.set_folder_path(REST_FOLDER if piece in second else FOLDER)
        actor.set_actor_enable_collision(False)
        comp = actor.static_mesh_component
        comp.set_static_mesh(meshes[piece.part])
        comp.set_collision_enabled(ue.CollisionEnabled.NO_COLLISION)
        comp.set_editor_property("can_ever_affect_navigation", False)
        if not actor.attach_to_actor(anchor, "", KEEP, KEEP, KEEP, False):
            raise ValueError(f"Could not attach {actor.get_actor_label()}")
        pieces.append(actor)
    anchor.set_editor_property("pieces", pieces)
    return anchor


def inclusion(world, anchor, planned, bake):
    # One cut stone on the southwest corner facing the road.
    stone = next(item for item in rest_pieces() if item.part == "FootingA" and origin(item).y == 150)
    pieces = list(anchor.get_editor_property("pieces"))
    block = pieces[planned.index(stone)]
    material = fossil.mineral(world)
    if bake and not anchor.inlay_shell(block, material):
        raise ValueError("Unable to inlay the shell on the west face")
    shell, = [c for piece in pieces for c in piece.get_components_by_class(ue.DecalComponent)]
    if (shell.get_owner() != block or shell.decal_material != material
            or str(shell.get_attach_socket_name()) != "Fossil" or shell.decal_size != ue.Vector(1, 5, 5)
            or math.dist(shell.get_world_location().to_tuple(), (4950, 109, 37)) > .01):
        raise ValueError("Check the shell on the southwest footing")


def check(anchor, planned, meshes):
    if anchor.get_editor_property("snapshot_hash") != REVISION:
        raise ValueError("Site revision does not match the approved draft")
    for key, corner in [("site_min", LOW), ("site_max", HIGH)]:
        if anchor.get_editor_property(key) != ue.IntVector(*corner):
            raise ValueError(f"Wrong {key}")
    pieces = list(anchor.get_editor_property("pieces"))
    if len(pieces) != len(planned) or len(set(pieces)) != len(planned):
        raise ValueError("Missing or repeated placement")
    for actor, item in zip(pieces, planned):
        if not actor or actor.get_attach_parent_actor() != anchor:
            raise ValueError(f"Detached or missing {item.part}")
        comp = actor.static_mesh_component
        rot = actor.get_actor_rotation()
        if (comp.static_mesh != meshes[item.part] or actor.hidden
                or math.dist(actor.get_actor_location().to_tuple(), origin(item).to_tuple()) > 0.001
                or math.dist(actor.get_actor_scale3d().to_tuple(), (1, 1, 1)) > 1e-6
                or abs(math.remainder(rot.yaw - item.yaw, 360)) + abs(rot.pitch) + abs(rot.roll) > 0.001
                or comp.mobility != ue.ComponentMobility.STATIC
                or actor.get_actor_enable_collision() or comp.is_collision_enabled()
                or comp.get_editor_property("can_ever_affect_navigation")):
            raise ValueError(f"Unexpected transform or flags on {actor.get_actor_label()}")


def main():
    if "-run=pythonscript" not in ue.SystemLibrary.get_command_line().lower():
        raise RuntimeError("Run as a standalone commandlet with the interactive editor closed")
    snapshot = assets.PROJECT / "Content/WorldData/NorthGate.vxw"
    if hashlib.sha1(snapshot.read_bytes(), usedforsecurity=False).hexdigest() != REVISION:
        raise ValueError("Check the placement against the new draft before updating the site")
    world = ue.EditorLoadingAndSavingUtils.load_map(MAP)
    if not world or world.get_path_name() != MAP + ".NorthGate":
        raise RuntimeError(f"Cannot open {MAP}")
    actors = ue.get_editor_subsystem(ue.EditorActorSubsystem)
    sites = [a for a in actors.get_all_level_actors() if isinstance(a, ue.NorthGateSite)]
    bake = os.environ["VOXILIAN_SITE_MODE"] == "--place"
    if bake and sites:
        raise FileExistsError("North Gate already contains a site. Refusing to duplicate or replace it")
    if not bake and len(sites) != 1:
        raise ValueError(f"Expected one North Gate site, found {len(sites)}")
    planned = assembly() + [Placement(key, (0, 0, 0)) for key in court.STRIPS] + rest_pieces()
    meshes = assets.kit(world)
    forecourt = paving(world, bake)
    meshes.update(forecourt)
    anchor = place(actors, planned, meshes) if bake else sites[0]
    check(anchor, planned, meshes)
    inclusion(world, anchor, planned, bake)
    forest = woodland(world, anchor, snapshot, bake)
    clouds = daylight(actors, anchor, planned, bake)
    if bake:
        for asset in [*forecourt.values(), *forest, *clouds]:
            if not ue.EditorAssetLibrary.save_loaded_asset(asset, False):
                raise RuntimeError(f"Cannot save {asset.get_name()}")
        if not ue.EditorLoadingAndSavingUtils.save_map(world, MAP):
            raise RuntimeError("Cannot save the North Gate level")
    ue.log(f"North Gate site verified ({len(planned)} pieces)")


if __name__ == "__main__":
    main()
