"""Plant, inspect and selectively update editable forest instances."""

import json
import math
import os
from pathlib import Path

from waystation import assets

import unreal as ue

from . import craft, land, layout, scatter, surfaces
from .lanterns import LAMPS


def distance(name):
    if name.startswith(("Tuft", "Grit", "Litter")):
        return 2700
    return 4600 if name.startswith("Fern") else 0


STREET = [layout.Pose(0, 0, 0, 0, 1, 1, 1)]


def transforms(group):
    return [ue.Transform(location=ue.Vector(*p.location), rotation=ue.Rotator(yaw=p.yaw),
                         scale=ue.Vector(p.width, p.depth, p.tall)) for p in group]


def read(comp, name):
    mesh = assets.load(f"{surfaces.DEST}/SM_NG_{name}")
    if (comp.static_mesh != mesh
            or comp.get_editor_property("instance_end_cull_distance") != distance(name)
            or comp.mobility != ue.ComponentMobility.STATIC or comp.is_collision_enabled()
            or comp.get_editor_property("can_ever_affect_navigation")
            or not comp.is_visible() or comp.get_editor_property("hidden_in_game")):
        raise ValueError(f"Missing mesh or invalid flags for {name}")
    poses = []
    for i in range(comp.get_instance_count()):
        pose = comp.get_instance_transform(i, world_space=True)
        a = pose.rotation.rotator()
        u, v, h = pose.translation.to_tuple()
        poses.append(layout.Pose(v/100, -u/100, h/100, a.yaw, *pose.scale3d.to_tuple(),
                                 a.pitch, a.roll).rounded())
    return poses


def saved_groups(site):
    saved = list(site.get_editor_property("woodland"))
    groups = {c.get_name().removeprefix("SM_NG_"): c for c in saved}
    if len(groups) != len(saved) or read(groups.pop("Street"), "Street") != STREET:
        raise ValueError("Check the street and saved woodland components")
    return groups, {k: read(c, k) for k, c in groups.items()}


def update(components, changes):
    for name, remove, add in changes:
        comp = components[name]
        comp.modify()
        if remove and not comp.remove_instances(remove):
            raise ValueError(f"Unable to thin {name}")
        if add:
            comp.add_instances(transforms(add), False, True, False)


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


def replant(site, relief, data, blocked, plan):
    """Keep a tilted shrub and a deletion through a real ISM update and back."""
    seed = json.loads(plan.recipe)["seed"]
    groups, _ = saved_groups(site)
    shrub = groups["Hazel"]
    transform = shrub.get_instance_transform(0, world_space=True)
    transform.rotation = ue.Rotator(yaw=17., roll=6., pitch=3.).quaternion()
    if (not shrub.update_instance_transform(0, transform, True, True, True)
            or not groups["Tuft0"].remove_instance(0)):
        raise RuntimeError("Cannot edit the saved forest")
    _, edited = saved_groups(site)
    saved = edited
    for next_seed in (seed ^ 1, seed):
        plan = scatter.plan(relief, data, blocked, next_seed, history=plan.recipe, saved=saved)
        update(groups, scatter.changes(saved, plan.groups))
        _, saved = saved_groups(site)
        if any(scatter.changes(saved, plan.groups)):
            raise RuntimeError("Mismatched planted transforms")
    if any(scatter.changes(saved, edited)):
        raise RuntimeError("Replanting lost manual changes")
    ue.log("North Gate forest rehearsal passed")


def woodland(world, site, snapshot, mode):
    output = Path(os.environ["VOXILIAN_SITE_OUTPUT"])
    preview = json.loads((output / "preview.json").read_text())
    draft = json.loads((assets.PROJECT.parent / "worldbuilding/north_gate.json").read_text())
    data = json.loads(snapshot.read_text())
    if preview["draft"] != draft or any(preview[k] != data[k] for k in ("boxes", "materials")):
        raise ValueError("Different editor and runtime exports. Check the draft and retry")
    relief = land.Relief(draft)
    blocked = scatter.reservations(preview)
    bake = mode == "--place"
    packages = []
    if bake:
        if (assets.PROJECT / "Content/Woodland").exists() or site.get_editor_property("woodland"):
            raise ValueError("Forest already present. Use a disposable pre-placement copy.")
        plan = scatter.plan(relief, data, blocked)
        meshes, packages = craft.build(world, relief, data)
        groups = dict(plan.groups, Street=STREET)
        if meshes.keys() != groups.keys():
            raise ValueError("Unused or missing forest mesh")
        for key in sorted(groups):
            if not site.plant_group(meshes[key], transforms(groups[key]), distance(key)):
                raise ValueError(f"Unable to plant {key}")
        changed = True
    else:
        history = site.get_editor_property("woodland_recipe")
        if not history:
            raise ValueError("Missing woodland recipe")
        seed = os.environ.get("VOXILIAN_SITE_SEED") if mode in ("--apply", "--plan") else None
        components, saved = saved_groups(site)
        plan = scatter.plan(relief, data, blocked, int(seed) if seed else None, history=history, saved=saved)
        changes = list(scatter.changes(saved, plan.groups))
        changed = history != plan.recipe or bool(changes)
        remove = sum(len(r) for _, r, _ in changes)
        add = sum(len(a) for _, _, a in changes)
        value = json.loads(plan.recipe)["seed"]
        report = output / "scatter.json"
        report.write_text(json.dumps(dict(seed=value, protected=len(blocked), manual=plan.manual,
                                          remove=remove, add=add, changed=changed), indent=2) + "\n")
        ue.log(f"North Gate scatter: seed {value}, {plan.manual} manual, -{remove} +{add}. {report}")
        if changed and mode != "--plan":
            if mode != "--apply":
                raise ValueError("Unrecorded forest changes. Review with site --plan before applying")
            update(components, changes)

    if changed and mode != "--plan":
        _, saved = saved_groups(site)
        if any(scatter.changes(saved, plan.groups)):
            raise ValueError("Forest transforms did not round-trip")
        site.record_woodland_recipe(plan.recipe)
    lanterns(site, bake)
    count = sum(map(len, plan.groups.values())) + len(STREET)
    ue.log(f"North Gate forest verified ({len(plan.groups)+1} groups, {count} instances)")
    if mode == "--rehearse":
        replant(site, relief, data, blocked, plan)
    return packages, changed and mode != "--plan"
