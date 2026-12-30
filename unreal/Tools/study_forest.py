"""Build one controlled rendering variant. Only run through study_forest.sh."""

import hashlib
import json
import os
import sys
from collections import defaultdict
from pathlib import Path

import unreal as ue

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).parent))
from woodland.layout import TREES

MAP = "/Game/Maps/NorthGate"


def lod_sizes(name):
    if name in TREES - {"Sapling"}:
        return .72, .35
    if name.startswith("Tuft"):
        return .045, .019
    if name.startswith("Fern"):
        return .11, .052
    if name.startswith("SM_SW_"):
        return .18, .075
    return .30, .13  # Hazel, sapling and rocks


def conventional(editor, mesh, name, reduce):
    settings = editor.get_nanite_settings(mesh)
    settings.enabled = False
    # set_lods rebuilds the mesh itself. The uncut control needs an explicit rebuild.
    editor.set_nanite_settings(mesh, settings, not reduce)
    if reduce:
        near, far = lod_sizes(name)
        options = ue.StaticMeshReductionOptions()
        options.auto_compute_lod_screen_size = False
        options.reduction_settings = [
            ue.StaticMeshReductionSettings(percent_triangles=amount, screen_size=size)
            for amount, size in ((1., 1.), (.52, near), (.21, far))]
        if editor.set_lods(mesh, options) != 3:
            raise RuntimeError(f"Failed to generate LODs for {name}")


def separate_rocks(actors, rocks):
    # Keep the site's source transforms for comparison. Hidden originals still
    # occupy memory. Only the new static mesh actors can render or cast shadows.
    total = 0
    for group in rocks:
        group.modify()
        group.set_hidden_in_game(True, False)
        for i in range(group.get_instance_count()):
            pose = group.get_instance_transform(i, world_space=True)
            actor = actors.spawn_actor_from_class(ue.StaticMeshActor, pose.translation, pose.rotation.rotator())
            actor.set_actor_enable_collision(False)
            actor.set_actor_scale3d(pose.scale3d)
            comp = actor.static_mesh_component
            comp.set_static_mesh(group.static_mesh)
            comp.set_collision_enabled(ue.CollisionEnabled.NO_COLLISION)
            comp.set_editor_property("can_ever_affect_navigation", False)
            total += 1
    return total


def instance_kit(site, pieces):
    # Keep actors and sockets, including the shell decal. Only hide the mesh
    # components that are replaced. The paving has its own material overrides.
    groups = defaultdict(list)
    for comp in pieces:
        comp.modify()
        comp.set_hidden_in_game(True, False)
        groups[comp.static_mesh].append(comp.get_world_transform())
    for mesh, poses in groups.items():
        if not site.plant_group(mesh, poses, 0):
            raise RuntimeError(f"Cannot instance {mesh.get_name()}")
    return len(groups)


def main():
    case = os.environ["VOXILIAN_STUDY_CASE"]
    project = Path(ue.Paths.convert_relative_path_to_full(ue.Paths.project_dir())).resolve()
    root = project.parent
    if (str(root) != os.environ["VOXILIAN_STUDY_COPY"] or not root.name.startswith(f"voxilian-forest-{case}.")
            or (root / ".git").exists() or (root / "study.json").exists()):
        raise RuntimeError("Run study_forest.sh in a fresh copy")
    editor = ue.get_editor_subsystem(ue.StaticMeshEditorSubsystem)
    actors = ue.get_editor_subsystem(ue.EditorActorSubsystem)
    world = ue.EditorLoadingAndSavingUtils.load_map(MAP)
    site, = [a for a in actors.get_all_level_actors() if isinstance(a, ue.NorthGateSite)]
    snapshot = hashlib.sha1((project / "Content/WorldData/NorthGate.vxw").read_bytes(),
                            usedforsecurity=False).hexdigest()
    if site.get_editor_property("snapshot_hash") != snapshot:
        raise ValueError("Check the saved site against the exported draft")
    forest = {c.static_mesh.get_name().removeprefix("SM_NG_"): c for c in site.get_editor_property("woodland")}
    kit = [a.static_mesh_component for a in site.get_editor_property("pieces")
           if a.static_mesh_component.static_mesh.get_path_name().startswith("/Game/Waystation/")]
    meshes = {k: c.static_mesh for k, c in forest.items()}
    meshes.update({c.static_mesh.get_name(): c.static_mesh for c in kit})
    rocks = sorted(k for k in forest if k.startswith("Boulder"))
    herbs = sorted(k for k in forest if k.startswith(("Tuft", "Fern")))
    parts = sorted(k for k in meshes if k.startswith("SM_SW_"))
    cases = {"control": [], "tree-lods": sorted(TREES | {"Hazel"}), "rock-lods": rocks,
             "cover-lods": herbs, "cover-nanite": herbs, "kit-lods": parts,
             "rock-actors": [], "kit-instances": []}
    changed = cases[case]
    if os.environ["VOXILIAN_STUDY_PHASE"] == "geometry" and case != "cover-nanite":
        # The saved level uses Nanite ground cover. Recreate the single-LOD control
        # in every other case, including comparisons on unrelated meshes.
        edits = sorted(set(herbs) | set(changed))
        for key in edits:
            conventional(editor, meshes[key], key, key in changed)
        ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
        for key in edits:
            if not ue.EditorAssetLibrary.save_loaded_asset(meshes[key], False):
                raise RuntimeError(f"Cannot save geometry for {key}")
        return

    # A scatter seed or a hand edit can change the view without changing
    # the runtime collision snapshot. Identify the level before replacing actors.
    recipe = json.loads(site.get_editor_property("woodland_recipe"))
    level = project / "Content/Maps/NorthGate.umap"
    report = {
        "case": case,
        "snapshot": snapshot,
        "seed": recipe["seed"],
        "source_level_sha256": hashlib.sha256(level.read_bytes()).hexdigest(),
        "changed": changed,
        "kit": len(kit),
        "instances": {k: c.get_instance_count() for k, c in forest.items()},
    }
    if case == "rock-actors":
        report["actors"] = separate_rocks(actors, [forest[k] for k in rocks])
    elif case == "kit-instances":
        report["groups"] = instance_kit(site, kit)
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    report["meshes"] = {}
    for key, mesh in sorted(meshes.items()):
        lods = range(mesh.get_num_lods())
        nanite = mesh.has_valid_nanite_data()
        sizes = list(editor.get_lod_screen_sizes(mesh))
        report["meshes"][key] = {
            "nanite": nanite,
            "sizes": sizes,
            "triangles": [mesh.get_num_triangles(i) for i in lods],
            "sections": [mesh.get_num_sections(i) for i in lods],
        }
        if key in herbs and key not in changed and (nanite or len(lods) != 1):
            raise RuntimeError(f"Expected unreduced, conventional ground cover for {key}")
        if key in changed:
            if not nanite and (len(sizes) != 3 or any(
                    abs(a - b) > 1e-5 for a, b in zip(sizes, (1., *lod_sizes(key))))):
                raise RuntimeError(f"Incorrect LOD thresholds for {key}: {sizes}")
            if nanite != (case == "cover-nanite"):
                raise RuntimeError(f"Unexpected Nanite state for {key}")
    if case in ("rock-actors", "kit-instances") and not ue.EditorLoadingAndSavingUtils.save_map(world, MAP):
        raise RuntimeError("Cannot save rendering variant")
    (root / "study.json").write_text(json.dumps(report, indent=2, sort_keys=True) + "\n")


if __name__ == "__main__":
    main()
