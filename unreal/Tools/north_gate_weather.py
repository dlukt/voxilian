"""Build the runtime weather materials once in a clean North Gate checkout."""

import sys
from pathlib import Path

import unreal as ue

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).parent))

from saltwind_shader import SLOTS
from waystation import assets
from woodland import surfaces, weather


def build():
    library = ue.EditorAssetLibrary
    names = ("WetGround", "WetPaving", "Outside", "Crown", "Bough", "Shower")
    for name in names:
        if library.does_asset_exist(f"{weather.DEST}/M_NG_{name}"):
            raise ValueError(f"Use a disposable checkout without M_NG_{name}")
    images = {role: {k: assets.load(f"{surfaces.TILES}/T_NG_{role}_{k}") for k in SLOTS}
              for role in ("Track", "Duff")}
    for role in ("Soil", "Cobbles"):
        images[role] = {k: assets.load(f"{assets.SURFACES}/Textures/T_SW_{role}_{k}") for k in SLOTS}
    mask = assets.load(f"{surfaces.TILES}/T_NG_TrackWeights")
    materials = [surfaces.ground(images, mask, weather=weather),
                 surfaces.ground(images, mask, paving=True, weather=weather),
                 weather.street(), weather.wind(True), weather.wind(False), weather.shower()]
    world = ue.get_editor_subsystem(ue.UnrealEditorSubsystem).get_editor_world()
    ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
    for name, material in zip(names, materials):
        if material.get_name() != "M_NG_" + name or not library.save_loaded_asset(material, False):
            raise ValueError(f"Failed to save {name}")
    ue.log("North Gate weather ready")


if __name__ == "__main__":
    build()
