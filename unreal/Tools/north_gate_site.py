"""Place, inspect or reconcile the two saved roadside assemblies."""

import math
import os
import sys
from pathlib import Path

import unreal as ue

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).parent))
from waystation import assets, court, fossil
from roadside import editor, fit
from woodland.land import HIGH, LOW
from woodland.place import woodland
from north_gate_daylight import daylight

MAP = "/Game/Maps/NorthGate"
DEST = "/Game/NorthGate"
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


def place(actors, planned, meshes, target):
    anchor = actors.spawn_actor_from_class(ue.NorthGateSite, ue.Vector(*fit.ORIGIN))
    anchor.set_actor_label("Waystation")
    anchor.set_folder_path(FOLDER)
    anchor.set_editor_property("site_min", ue.IntVector(*LOW))
    anchor.set_editor_property("site_max", ue.IntVector(*HIGH))
    editor.record(anchor, target)
    pieces = []
    for i, (key, piece) in enumerate(planned.items()):
        actor = actors.spawn_actor_from_class(ue.StaticMeshActor, ue.Vector(*piece.xyz), ue.Rotator(yaw=piece.yaw))
        actor.set_editor_property("tags", [ue.Name(editor.PREFIX + key)])
        actor.set_actor_label(f"{piece.part} {i + 1:03}")
        actor.set_folder_path(REST_FOLDER if key.startswith("rest.") else FOLDER)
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


def inclusion(world, anchor, pieces, bake):
    # The stone and its detail keep their identities wherever the pad moves.
    block = pieces["rest.footing.-3500.-2000.0"]
    socket = block.static_mesh_component.get_socket_location("Fossil")
    material = fossil.mineral(world)
    if bake and not anchor.inlay_shell(block, material):
        raise ValueError("Unable to inlay the shell on the west face")
    shell, = [c for piece in pieces.values() for c in piece.get_components_by_class(ue.DecalComponent)]
    if (shell.get_owner() != block or shell.decal_material != material
            or str(shell.get_attach_socket_name()) != "Fossil" or shell.decal_size != ue.Vector(1, 5, 5)
            or math.dist(shell.get_world_location().to_tuple(), socket.to_tuple()) > .01):
        raise ValueError("Check the shell on the southwest footing")


def main():
    if "-run=pythonscript" not in ue.SystemLibrary.get_command_line().lower():
        raise RuntimeError("Run as a standalone commandlet with the interactive editor closed")
    mode = os.environ["VOXILIAN_SITE_MODE"]
    bake = mode == "--place"
    draft = assets.PROJECT.parent / "worldbuilding/north_gate.json"
    snapshot = assets.PROJECT / "Content/WorldData/NorthGate.vxw"
    if mode == "--plan":
        snapshot = Path(os.environ["VOXILIAN_SITE_OUTPUT"]) / "NorthGate.vxw"
    target = fit.read(draft.read_bytes(), snapshot.read_bytes())
    level_path = assets.PROJECT / "Content/Maps/NorthGate.umap"
    original = level_path.read_bytes()
    world = ue.EditorLoadingAndSavingUtils.load_map(MAP)
    if not world or world.get_path_name() != MAP + ".NorthGate":
        raise RuntimeError(f"Cannot open {MAP}")
    actors = ue.get_editor_subsystem(ue.EditorActorSubsystem)
    sites = [a for a in actors.get_all_level_actors() if isinstance(a, ue.NorthGateSite)]
    if bake and sites:
        raise FileExistsError("North Gate already contains a site. Refusing to duplicate or replace it")
    if not bake and len(sites) != 1:
        raise ValueError(f"Expected one North Gate site, found {len(sites)}")
    planned = fit.placements(target.north)
    meshes = assets.kit(world)
    forecourt = paving(world, bake)
    meshes.update(forecourt)
    anchor = place(actors, planned, meshes, target) if bake else sites[0]
    for key, corner in [("site_min", LOW), ("site_max", HIGH)]:
        if anchor.get_editor_property(key) != ue.IntVector(*corner):
            raise ValueError(f"Wrong {key}")
    level = list(actors.get_all_level_actors())
    pieces = editor.index(level, anchor, planned)
    if bake:
        editor.check(pieces, planned, meshes)
    inclusion(world, anchor, pieces, bake)
    forest, replanted = woodland(world, anchor, snapshot, mode)
    clouds = daylight(actors, pieces, planned, bake)
    if mode == "--rehearse":
        from roadside import rehearsal
        if editor.applied(anchor) != target:
            raise ValueError("Check the saved level against the draft first")
        rehearsal.run(actors, anchor, pieces, meshes)
        return
    changed = bake or editor.reconcile(level, anchor, pieces, meshes, target, mode)
    if changed or replanted:
        inclusion(world, anchor, pieces, False)
        if fit.read(draft.read_bytes(), snapshot.read_bytes()) != target:
            raise RuntimeError("Draft changed during import")
        for asset in [*forecourt.values(), *forest, *clouds]:
            if not ue.EditorAssetLibrary.save_loaded_asset(asset, False):
                raise RuntimeError(f"Cannot save {asset.get_name()}")
        if level_path.read_bytes() != original:
            raise RuntimeError("The saved level changed during import. Reload and retry")
        if not ue.EditorLoadingAndSavingUtils.save_map(world, MAP):
            raise RuntimeError("Cannot save the North Gate level")
    ue.log(f"North Gate site verified ({len(planned)} pieces)")


if __name__ == "__main__":
    main()
