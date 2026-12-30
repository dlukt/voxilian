"""Reconcile the two saved assemblies by their Saltwind actor tags."""

import json
import math
import os
from pathlib import Path

import unreal as ue

from . import fit

PREFIX = "Saltwind."


def applied(anchor):
    value = fit.Revision(*(anchor.get_editor_property(k) for k in
                           ("applied_draft_hash", "snapshot_hash", "rest_north")))
    if value.north not in fit.APPROVED or len(value.snapshot) != 40 or len(value.draft) != 40:
        raise ValueError("Missing or invalid site history")
    return value


def record(anchor, target):
    anchor.modify()
    anchor.set_editor_property("applied_draft_hash", target.draft)
    anchor.set_editor_property("snapshot_hash", target.snapshot)
    anchor.set_editor_property("rest_north", target.north)


def index(actors, anchor, plan):
    members = list(anchor.get_editor_property("pieces"))
    linked = set(members)
    if None in linked or len(linked) != len(plan) or len(members) != len(plan):
        raise ValueError("Missing or repeated placement on the site")
    pieces = {}
    for actor in actors:
        keys = [str(t)[len(PREFIX):].lower() for t in actor.get_editor_property("tags")
                if str(t).lower().startswith(PREFIX.lower())]
        if actor not in linked and not keys:
            continue
        if actor not in linked or len(keys) != 1 or keys[0] not in plan or keys[0] in pieces:
            raise ValueError(f"Unknown, missing or duplicate placement ID on {actor.get_actor_label()}: {keys}")
        if actor.get_attach_parent_actor() != anchor:
            raise ValueError(f"Detached {keys[0]} ({actor.get_actor_label()})")
        pieces[keys[0]] = actor
    if pieces.keys() != plan.keys():
        raise ValueError("Missing placements: " + ", ".join(sorted(plan.keys() - pieces.keys())))
    return pieces


def check(pieces, plan, meshes):
    for key, piece in pieces.items():
        item = plan[key]
        comp = piece.static_mesh_component
        rot = piece.get_actor_rotation()
        if (comp.static_mesh != meshes[item.part] or piece.hidden
                or math.dist(piece.get_actor_location().to_tuple(), item.xyz) > .001
                or math.dist(piece.get_actor_scale3d().to_tuple(), (1, 1, 1)) > 1e-6
                or abs(math.remainder(rot.yaw - item.yaw, 360)) + abs(rot.pitch) + abs(rot.roll) > .001
                or comp.mobility != ue.ComponentMobility.STATIC
                or piece.get_actor_enable_collision() or comp.is_collision_enabled()
                or comp.get_editor_property("can_ever_affect_navigation")):
            raise ValueError(f"Manual edit on {key} ({piece.get_actor_label()}). Inspect before reimport")


def collision(actor, north):
    # Include non-colliding art and props with an offset pivot. Reject a
    # conservative bounds overlap with the pad or the overhanging roof.
    for comp in actor.get_components_by_class(ue.PrimitiveComponent):
        if isinstance(comp, (ue.BillboardComponent, ue.ArrowComponent)):
            continue
        centre, span, _ = ue.SystemLibrary.get_component_bounds(comp)
        x, y = abs(centre.x + 100*(north+4)) - span.x, abs(centre.y-350) - span.y
        if centre.z - span.z > 560:
            continue
        top = centre.z + span.z
        if (top > -14 and x < 400 and y < 250) or (top > 300 and x < 520 and y < 350):
            return True
    return False


def reconcile(actors, anchor, pieces, meshes, target, mode):
    prior = applied(anchor)
    old, new = fit.placements(prior.north), fit.placements(target.north)
    check(pieces, old, meshes)
    moves = [k for k in sorted(old) if old[k] != new[k]]
    report = Path(os.environ["VOXILIAN_SITE_OUTPUT"]) / "fit.json"
    conflicts = []
    if moves:
        managed = {anchor, *pieces.values()}
        parents = {pieces[k] for k in moves}
        for actor in actors:
            if actor in managed:
                continue
            if actor.get_attach_parent_actor() in parents or collision(actor, target.north):
                conflicts.append(dict(label=actor.get_actor_label(), path=actor.get_path_name()))
    change = dict(previous=prior._asdict(), requested=target._asdict(), move=moves,
                  conflicts=conflicts, actors=len(pieces))
    report.write_text(json.dumps(change, ensure_ascii=False, indent=2) + "\n")
    if conflicts:
        raise ValueError("Hand-placed props in the new footprint: " +
                         ", ".join(c["label"] for c in conflicts) + f". See {report}")
    ue.log(f"North Gate import: {len(moves)} moves, {len(pieces)-len(moves)} unchanged. {report}")
    if prior == target or mode == "--plan":
        return False
    if mode != "--apply":
        raise ValueError("Different draft revision. Review with site --plan before applying")
    # Leave all other actors, their labels, folders and the original
    # reference array alone. A failure below never saves the package.
    for key in moves:
        actor = pieces[key]
        actor.modify()
        actor.set_actor_location(ue.Vector(*new[key].xyz), False, True)
    check(pieces, new, meshes)
    record(anchor, target)
    return True
