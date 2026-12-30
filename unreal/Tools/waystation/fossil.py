"""One 10 cm limestone inclusion. The SVG carries coverage only."""

from pathlib import Path
import os

import unreal as ue

from saltwind_shader import EDIT, TOOLS
from .assets import DEST, load


def mineral(world, build=False):
    if build:
        task = ue.AssetImportTask()
        task.filename = str(Path(os.environ["VOXILIAN_KIT_OUTPUT"]) / "T_SW_Shell.png")
        task.destination_path = DEST
        task.automated = True
        task.save = False
        TOOLS.import_asset_tasks([task])
        mask, = task.get_objects()
        mask.set_editor_property("compression_settings", ue.TextureCompressionSettings.TC_MASKS)
        mask.set_editor_property("srgb", False)
        for key in ["address_x", "address_y"]:
            mask.set_editor_property(key, ue.TextureAddress.TA_CLAMP)

        mat = TOOLS.create_asset("M_SW_Inclusion", DEST, ue.Material, ue.MaterialFactoryNew())
        mat.set_editor_property("blend_mode", ue.BlendMode.BLEND_TRANSLUCENT)
        mat.set_editor_property("material_domain", ue.MaterialDomain.MD_DEFERRED_DECAL)
        colour = EDIT.create_material_expression(mat, ue.MaterialExpressionVectorParameter, -310, -200)
        colour.set_editor_property("parameter_name", "Mineral")
        colour.set_editor_property("default_value", ue.LinearColor(.66, .52, .33, 1))
        sample = EDIT.create_material_expression(mat, ue.MaterialExpressionTextureSample, -310, 80)
        sample.set_editor_property("texture", mask)
        sample.set_editor_property("sampler_type", ue.MaterialSamplerType.SAMPLERTYPE_MASKS)
        if (not EDIT.connect_material_property(colour, "", ue.MaterialProperty.MP_BASE_COLOR)
                or not EDIT.connect_material_property(sample, "R", ue.MaterialProperty.MP_OPACITY)):
            raise ValueError("Check the shell mask and tint")
        EDIT.recompile_material(mat)
        decal = TOOLS.create_asset("MI_SW_Shell", DEST, ue.MaterialInstanceConstant,
                                   ue.MaterialInstanceConstantFactoryNew())
        EDIT.set_material_instance_parent(decal, mat)
        if not EDIT.set_material_instance_vector_parameter_value(decal, "Mineral", ue.LinearColor(.75, .66, .51, 1)):
            raise ValueError("Missing mineral tint")
        EDIT.update_material_instance(decal)
        ue.SystemLibrary.execute_console_command(world, "Editor.AsyncAssetCompilationFinishAll")
        for asset in (mask, mat, decal):
            if not ue.EditorAssetLibrary.save_loaded_asset(asset, False):
                raise ValueError(f"Cannot save {asset.get_name()}")
    else:
        mask = load(f"{DEST}/T_SW_Shell")
        mat = load(f"{DEST}/M_SW_Inclusion")
        decal = load(f"{DEST}/MI_SW_Shell")
    get = mask.get_editor_property
    if (get("srgb") or get("compression_settings") != ue.TextureCompressionSettings.TC_MASKS
            or get("address_x") != ue.TextureAddress.TA_CLAMP or get("address_y") != ue.TextureAddress.TA_CLAMP
            or mat.get_editor_property("material_domain") != ue.MaterialDomain.MD_DEFERRED_DECAL
            or mat.get_editor_property("blend_mode") != ue.BlendMode.BLEND_TRANSLUCENT
            or decal.get_editor_property("parent") != mat):
        raise ValueError("Unexpected shell decal settings")
    return decal
