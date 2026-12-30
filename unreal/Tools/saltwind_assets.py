"""Build the approved material packages in an empty folder or test a clean checkout."""

import json
import os
import sys
from pathlib import Path

import unreal as ue

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).parent))
from saltwind_resolution import measure, plate, sample
from saltwind_shader import (
    EDIT,
    SLOTS,
    check_instance,
    check_tile,
    import_tile,
    instance,
    master,
)
from saltwind_sources import FINISHES, SOURCES
from saltwind_studio import new_stage, scene
from saltwind_study import OUTPUT, turn_light

PROJECT = Path(ue.Paths.convert_relative_path_to_full(ue.Paths.project_dir()))
DEST = "/Game/Surfaces/Saltwind"
TEXTURES = DEST + "/Textures"


def validate(world, textures, parent, materials):
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    if not parent.get_editor_property("used_with_nanite"):
        raise ValueError("The Saltwind surface must support the Nanite waystation kit")
    for role, recipe in FINISHES.items():
        images = textures[role]
        check_tile(images, int(recipe["size"][0]) * 1024)
        check_instance(materials[role], parent, images, SOURCES[role]["tile_cm"], recipe["wetness"])
        if any(image.get_editor_property("never_stream") for image in images.values()):
            raise ValueError(f"{role} must allow texture streaming")


def build(world):
    if (PROJECT / "Content/Surfaces/Saltwind").exists():
        raise FileExistsError("Use a fresh development copy with no Content/Surfaces/Saltwind directory")
    folder = PROJECT / "Saved/Saltwind/Maps"
    specs = json.loads((folder / "tiles.json").read_text())
    # TextureFactory records project-relative reimport paths. Interchange also
    # stores the absolute machine-specific filename in its factory node ID.
    ue.SystemLibrary.execute_console_command(world, "Interchange.FeatureFlags.Import.PNG 0")
    textures = {role: import_tile(folder, TEXTURES, specs[role]) for role in FINISHES}
    parent = master(DEST, textures["slate"])
    EDIT.set_base_material_usage(parent, ue.MaterialUsage.MATUSAGE_INSTANCED_STATIC_MESHES)
    EDIT.set_base_material_usage(parent, ue.MaterialUsage.MATUSAGE_NANITE)
    materials = {role: instance(DEST, role.title(), parent, images,
                                specs[role]["tile_cm"], specs[role]["wetness"])
                 for role, images in textures.items()}
    validate(world, textures, parent, materials)
    images = [image for maps in textures.values() for image in maps.values()]
    for asset in [*images, parent, *materials.values()]:
        if not ue.EditorAssetLibrary.save_loaded_asset(asset, False):
            raise RuntimeError(f"Could not save {asset.get_name()}")
    ue.log("Saltwind package build complete")


def verify(world):
    def load(path):
        asset = ue.load_asset(path)
        if not asset or asset.get_path_name().split(".")[0] != path:
            raise ValueError(f"Missing package or unexpected redirect at {path}")
        return asset

    parent = load(f"{DEST}/M_SW_Surface")
    materials = {role: load(f"{DEST}/MI_SW_{role.title()}") for role in FINISHES}
    textures = {role: {kind: load(f"{TEXTURES}/T_SW_{role.title()}_{kind}") for kind in SLOTS}
                for role in FINISHES}
    validate(world, textures, parent, materials)

    # These changes last only for this commandlet. Do not save the test settings.
    for images in textures.values():
        for image in images.values():
            image.set_editor_property("never_stream", True)
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    actors = scene(world)
    rig = plate(actors, materials["limestone"])
    sample(world, rig, materials, OUTPUT)
    costs = {}
    for role, recipe in FINISHES.items():
        costs.update(measure({role: textures[role]}, int(recipe["size"][0]) * 1024))
    (OUTPUT / "resident.json").write_text(json.dumps(costs, indent=2) + "\n")
    rig[0].set_visibility(False, True)
    actors[0].set_visibility(True, True)
    turn_light(world, actors, {(role, "rain"): mat for role, mat in materials.items()},
               os.environ.get("VOXILIAN_MATERIAL_TURN") == "1")
    ue.log("Saltwind package verification complete")


if __name__ == "__main__":
    stage = new_stage()
    if os.environ["VOXILIAN_MATERIAL_MODE"] == "build":
        build(stage)
    else:
        verify(stage)
