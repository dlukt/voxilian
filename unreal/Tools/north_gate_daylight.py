"""Author two daylight presets on the North Gate level, or inspect a saved copy."""

import unreal as ue

from saltwind_shader import EDIT, TOOLS
from waystation import assets, court

CLOUD = "/Engine/EngineSky/VolumetricClouds/m_SimpleVolumetricCloud_Inst"
DEST = "/Game/NorthGate"
SKIES = {"BrokenCloud": (-.13, .011, 124.), "LowCloud": (.055, .013, 136.)}
PARAMS = ("Cloud_GlobalCoverage", "Cloud_GlobalDensity", "Layout_CloudGlobalScale")
ORIGINAL = {ue.DirectionalLight: "Afternoon sun", ue.SkyLight: "Skylight",
            ue.SkyAtmosphere: "Atmosphere", ue.ExponentialHeightFog: "Coastal haze"}


def layer(name, settings, bake):
    filename = f"MI_NG_{name}"
    parent = assets.load(CLOUD)
    if bake:
        mat = TOOLS.create_asset(filename, DEST, ue.MaterialInstanceConstant,
                                 ue.MaterialInstanceConstantFactoryNew())
        EDIT.set_material_instance_parent(mat, parent)
        for key, value in zip(PARAMS, settings):
            if not EDIT.set_material_instance_scalar_parameter_value(mat, key, value):
                raise ValueError(f"Unknown cloud parameter {key}")
        # Keep the solar gap fixed during a comparison.
        if not EDIT.set_material_instance_vector_parameter_value(mat, "Layout_WindControls",
                                                                  ue.LinearColor(0, 0, 0, 0)):
            raise ValueError("Missing wind controls")
        EDIT.update_material_instance(mat)
    else:
        mat = assets.load(f"{DEST}/{filename}")
    if (mat.get_editor_property("parent") != parent
            or EDIT.get_material_instance_vector_parameter_value(mat, "Layout_WindControls") != ue.LinearColor(0, 0, 0, 0)
            or any(abs(EDIT.get_material_instance_scalar_parameter_value(mat, k)-v) > 1e-5
                   for k, v in zip(PARAMS, settings))):
        raise ValueError(f"Unexpected cloud settings on {filename}")
    return mat


def daylight(actors, anchor, planned, bake):
    lights = [actor for actor in actors.get_all_level_actors()
              if isinstance(actor, (*ORIGINAL, ue.VolumetricCloud, ue.NorthGateDaylight))]
    if bake:
        if len(lights) != len(ORIGINAL) or {type(t): t.get_actor_label() for t in lights} != ORIGINAL:
            raise ValueError("Expected the four original North Gate lights")
        for light in lights:
            if not actors.destroy_actor(light):
                raise RuntimeError(f"Cannot replace {light}")
        rig = actors.spawn_actor_from_class(ue.NorthGateDaylight, ue.Vector(0, 0, 0))
        rig.set_actor_label("North Gate daylight")
        rig.set_folder_path("North Gate")
    elif len(lights) == 1 and isinstance(lights[0], ue.NorthGateDaylight):
        rig = lights[0]
    else:
        raise ValueError("Expected just the saved North Gate daylight rig")
    broken, low = [layer(k, v, bake) for k, v in SKIES.items()]
    if bake:
        rig.set_editor_property("broken_cloud", broken)
        rig.set_editor_property("low_cloud", low)
        rig.after_rain()
    get = rig.get_editor_property
    if (get("broken_cloud") != broken or get("low_cloud") != low or get("using_overcast")
            or abs(get("sun").intensity - 11.) > 1e-5 or not get("sky").get_editor_property("real_time_capture")):
        raise ValueError("North Gate must start in After Rain")
    paving = assets.load("/Game/Woodland/M_NG_Paving")
    for actor, item in zip(anchor.get_editor_property("pieces"), planned):
        if item.part in court.STRIPS:
            comp = actor.static_mesh_component
            if bake:
                comp.set_material(0, paving)
            if comp.get_material(0) != paving:
                raise ValueError(f"Missing weathered paving on {item.part}")
    ue.log("North Gate daylight verified (After Rain and Overcast)")
    return [broken, low] if bake else []
