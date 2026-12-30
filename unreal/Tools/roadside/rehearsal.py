"""In-memory import regression for the editor test run. Never save this world."""

import unreal as ue

from . import editor, fit


def run(actors, anchor, pieces, meshes):
    prior = editor.applied(anchor)
    # Exercise placement independently of draft export and revision pinning.
    alternate = prior._replace(north=-56 if prior.north == -58 else -58)
    plan = fit.placements(prior.north)
    before = {k: a.get_editor_property("actor_guid") for k, a in pieces.items()}
    stone = pieces["rest.footing.-3500.-2000.0"]
    stone.set_actor_label("Rehearsal stone")
    anchor.set_editor_property("pieces", list(reversed(list(anchor.get_editor_property("pieces")))))

    def step(mode):
        level = list(actors.get_all_level_actors())
        found = editor.index(level, anchor, plan)
        if {k: a.get_editor_property("actor_guid") for k, a in found.items()} != before:
            raise RuntimeError("Rename, reorder or import replaced a placed actor")
        return editor.reconcile(level, anchor, found, meshes, alternate, mode)

    prop = actors.spawn_actor_from_class(ue.StaticMeshActor, ue.Vector(-100*(alternate.north+4), 350, 0))
    prop.set_actor_label("Rehearsal prop")
    prop.set_actor_enable_collision(False)
    prop.static_mesh_component.set_static_mesh(meshes["Trestle"])
    try:
        step("--apply")
    except ValueError as exc:
        if prop.get_actor_label() not in str(exc):
            raise
    else:
        raise RuntimeError("Expected the manual prop to block the move")
    editor.check(pieces, plan, meshes)
    if editor.applied(anchor) != prior:
        raise RuntimeError("Recorded a rejected revision")
    aside = ue.Vector(5300, 900, 0)
    prop.set_actor_location(aside, False, True)
    count = len(actors.get_all_level_actors())
    if step("--plan"):
        raise RuntimeError("Preview changed the scene")
    editor.check(pieces, plan, meshes)
    if not step("--apply") or step("--apply") or step("--apply"):
        raise RuntimeError("Expected a preview, a move and two no-ops")
    if (len(actors.get_all_level_actors()) != count or prop.get_actor_location() != aside
            or stone.get_actor_label() != "Rehearsal stone" or editor.applied(anchor) != alternate):
        raise RuntimeError("Reimport lost a hand edit or changed the actor count")
    ue.log("North Gate import rehearsal passed")
