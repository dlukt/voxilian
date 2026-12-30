"""Generate or inspect the North Gate modules in a separate UE commandlet."""

import os
import sys
from pathlib import Path

import unreal as ue

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).parent))
from saltwind_studio import new_stage
from waystation.assets import kit
from waystation.fossil import mineral
from waystation.stage import capture

if __name__ == "__main__":
    world = new_stage()
    mode = os.environ["VOXILIAN_KIT_MODE"]
    output = Path(os.environ["VOXILIAN_KIT_OUTPUT"])
    assets = kit(world, build=mode == "--rebuild")
    mineral(world, build=mode == "--rebuild")
    if mode != "--rebuild":
        capture(world, assets, output, turn=mode == "--turn")
    ue.log(f"Waystation kit complete ({len(assets)} static meshes)")
