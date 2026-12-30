"""Plant once in a new level copy and verify saved instances offline."""

import json
import math

from waystation import assets

import unreal as ue

from . import craft, land, layout, surfaces
from .lanterns import LAMPS


def distance(name):
    if name.startswith(("Tuft", "Grit", "Litter")):
        return 2700
    return 4600 if name.startswith("Fern") else 0


def plant(site, name, mesh, group):
    poses = [ue.Transform(location=ue.Vector(*p.location), rotation=ue.Rotator(yaw=p.yaw),
                          scale=ue.Vector(p.width, p.depth, p.tall)) for p in group]
    if not site.plant_group(mesh, poses, distance(name)):
        raise ValueError(f"Unable to plant {name}")


def check(comp, name, group):
    mesh = assets.load(f"{surfaces.DEST}/SM_NG_{name}")
    if (comp.static_mesh != mesh or comp.get_instance_count() != len(group)
            or comp.get_editor_property("instance_end_cull_distance") != distance(name)
            or comp.mobility != ue.ComponentMobility.STATIC or comp.is_collision_enabled()
            or comp.get_editor_property("can_ever_affect_navigation")
            or not comp.is_visible() or comp.get_editor_property("hidden_in_game")):
        raise ValueError(f"Missing mesh, poses or invalid flags for {name}")
    for i, p in enumerate(group):
        pose = comp.get_instance_transform(i, world_space=True)
        yaw = pose.rotation.rotator()
        if (math.dist(pose.translation.to_tuple(), p.location) > .005
                or math.dist(pose.scale3d.to_tuple(), (p.width, p.depth, p.tall)) > 1e-5
                or abs(math.remainder(yaw.yaw - p.yaw, 360)) + abs(yaw.pitch) + abs(yaw.roll) > .001):
            raise ValueError(f"Unexpected transform for {name} instance {i}")


def lanterns(site, bake):
    if bake:
        for i, lamp in enumerate(LAMPS):
            if not site.mount_lantern(f"InnLantern{i+1}", ue.Vector(*lamp.location), lamp.lumens, lamp.radius):
                raise ValueError(f"Unable to install lantern {i+1}")
    saved = site.get_components_by_class(ue.RectLightComponent)
    if len(saved) != len(LAMPS):
        raise ValueError("Missing or repeated inn lanterns")
    tilt = math.radians(15)
    direction = (0, -math.cos(tilt), -math.sin(tilt))
    for lamp in LAMPS:
        light, = [c for c in saved if math.dist(c.get_world_location().to_tuple(), lamp.location) < .01]
        if (light.mobility != ue.ComponentMobility.MOVABLE or not light.is_visible()
                or not light.get_editor_property("cast_shadows")
                or not light.get_editor_property("use_temperature")
                or light.get_editor_property("temperature") != 3100
                or light.get_editor_property("intensity_units") != ue.LightUnits.LUMENS
                or light.get_editor_property("intensity") != lamp.lumens
                or light.get_editor_property("attenuation_radius") != lamp.radius
                or light.get_editor_property("source_width") != 26
                or light.get_editor_property("source_height") != 38
                or math.dist(light.get_forward_vector().to_tuple(), direction) > .001):
            raise ValueError(f"Unexpected lantern settings at {lamp.location}")
    ue.log(f"North Gate inn lights verified ({len(saved)} lanterns)")


def woodland(world, site, snapshot, bake):
    draft = json.loads((assets.PROJECT.parent / "worldbuilding/north_gate.json").read_text())
    relief = land.Relief(draft)
    data = json.loads(snapshot.read_text())
    groups = layout.forest(relief, data)
    groups["Street"] = [layout.Pose(0, 0, 0, 0, 1, 1, 1)]
    packages = []
    if bake:
        if (assets.PROJECT / "Content/Woodland").exists() or site.get_editor_property("woodland"):
            raise ValueError("Forest already present. Use a disposable pre-placement copy.")
        meshes, packages = craft.build(world, relief, data)
        if meshes.keys() != groups.keys():
            raise ValueError("Unused or missing forest mesh")
        for key in sorted(groups):
            plant(site, key, meshes[key], groups[key])
    saved = list(site.get_editor_property("woodland"))
    if len(saved) != len(groups) or len(set(saved)) != len(saved):
        raise ValueError("Incorrect number of forest groups")
    for comp, key in zip(saved, sorted(groups)):
        check(comp, key, groups[key])
    lanterns(site, bake)
    ue.log(f"North Gate forest verified ({len(saved)} groups, {sum(map(len, groups.values()))} instances)")
    return packages
