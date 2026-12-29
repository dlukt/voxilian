extends RefCounted

const Game := preload("res://app/main.tscn")
const State := preload("res://world/state.gd")
const Catalog := preload("res://world/catalog.gd")

func _entity(handle: int, kind: int, proto := 0) -> Dictionary:
    return {"entity": handle, "kind": kind, "proto": proto, "angle": 0,
        "pos": Vector3i(handle * 1100, 0, -2000)}

func test_distinct_actors_and_viewer_only_changes_keep_the_handle() -> bool:
    var main := Game.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create(_entity(1, State.PLAYER))
    var kinds := [State.PLAYER, State.HOSTILE, State.NPC, State.DROP, State.REMAINS,
        State.CARCASS, State.NODE, State.WALL, State.RIFT]
    var protos := [0, 1027, 2022, 3, 0, 0, 0, 0, 0]
    for i in kinds.size():
        s.create(_entity(i + 2, kinds[i], protos[i]))
    s.focus(5) # Read the full label of the selected drop.
    main.view.sync(s)
    var names := []
    for id in range(2, 11):
        var actor: Node3D = main.view.actors.get_node("Actor%d" % id)
        var tags := actor.find_children("*", "Label3D", true, false)
        if tags.size() == 1 and tags[0].text.contains(Catalog.entity(s.appearance(id))):
            names.append(tags[0].text)
    var traveler: Node3D = main.view.actors.get_node("Actor2")
    s.apply(207, {"entity": 2, "stat_id": 14, "value": 1})
    main.view.sync(s)
    var ok := names.size() == kinds.size() and not traveler.visible
    s.apply(208, {"entity": 2, "stats": [{"stat_id": 14, "value": 130},
        {"stat_id": 15, "value": 1027}, {"stat_id": 16, "value": State.HOSTILE}]})
    main.view.sync(s)
    var tag := traveler.find_children("*", "Label3D", true, false)[0] as Label3D
    ok = ok and traveler.visible and tag.text.contains("Giant Rat") and tag.text.contains("Detected")
    ok = ok and tag.position.y < 1.5 and s.entities[2].kind == State.PLAYER
    main.free()
    return ok

func test_loot_marker_and_selected_name_at_the_same_spot_as_a_carcass() -> bool:
    var main := Game.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create(_entity(1, State.PLAYER))
    var body := _entity(2, State.CARCASS)
    var drop := _entity(3, State.DROP, 3)
    drop.pos = body.pos
    s.create(body)
    s.create(drop)
    main.view.sync(s)
    var remains := main.view.actors.get_node("Actor2").find_children("*", "Label3D", true, false)[0] as Label3D
    var item := main.view.actors.get_node("Actor3").find_children("*", "Label3D", true, false)[0] as Label3D
    var ok := not remains.visible and item.visible and item.text == "+"
    s.focus(3)
    main.view.sync(s)
    ok = ok and not remains.visible and item.text.contains(Catalog.item(3))
    s.focus(2)
    main.view.sync(s)
    ok = ok and remains.visible and "Creature remains" in remains.text and item.text == "+"
    main.free()
    return ok

func test_conditions_are_per_viewer_and_clear_between_worlds() -> bool:
    var main := Game.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create(_entity(1, State.PLAYER))
    s.create(_entity(2, State.PLAYER))
    main.hud.live(s, "Walker")
    var veil := main.hud.get_node_or_null("Veil") as ColorRect
    var ok := veil != null and not veil.visible
    s.apply(207, {"entity": 2, "stat_id": 13, "value": 1})
    main.hud.update_stats(s)
    ok = ok and not veil.visible
    s.apply(208, {"entity": 1, "stats": [{"stat_id": 12, "value": 35},
        {"stat_id": 13, "value": 20}]})
    main.hud.update_stats(s)
    ok = ok and veil.visible and veil.color.a > 0.8
    main.settings.prefs.reduced_motion = true
    main._apply_settings()
    ok = ok and veil.color.r < 0.5 and main.view.reduced_motion
    main.hud.lobby()
    ok = ok and not veil.visible
    main.free()
    return ok

func test_location_changes_at_atlas_edges_and_protected_areas() -> bool:
    var main := Game.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create(_entity(1, State.PLAYER))
    main.hud.live(s, "Walker")
    var label := main.hud.get_node("%Place") as Label
    var ok := label.text == "Saltwind"
    for row in [[24000, "Greenbank"], [-224000, "Western Vaults"], [512000, "Underworld"]]:
        s.entities[1].pos = Vector3i(row[0], 0, 0)
        main.hud.update_stats(s)
        ok = ok and label.text == row[1]
    main.free()
    return ok

func test_combat_cues_expire_and_do_not_cross_worlds() -> bool:
    var main := Game.instantiate()
    var tree := Engine.get_main_loop() as SceneTree
    tree.root.add_child(main)
    var scene := main.view as Node
    var ok := scene.has_method("effect") and AudioServer.get_bus_index("Effects") > 0
    if ok:
        var p := {"id": 2, "pos": Vector3i(scene.get_node("Player").position * 1000), "target": 7}
        scene.effect(p)
        var effects := scene.get_node("Effects")
        var voices := scene.find_children("*", "AudioStreamPlayer3D", true, false)
        ok = effects.get_child_count() == 1 and voices.any(func(v): return v.playing and v.bus == &"Effects")
        for i in 16:
            await tree.physics_frame
        ok = ok and effects.get_child_count() == 0
        for i in 50:
            scene.effect(p)
        ok = ok and effects.get_child_count() <= 16
        scene.clear()
        ok = ok and effects.get_child_count() == 0 and not voices.any(func(v): return v.playing)
    main.free()
    return ok

func test_held_weapon_tracks_confirmed_gear_without_moving_the_camera() -> bool:
    var main := Game.instantiate()
    var tree := Engine.get_main_loop() as SceneTree
    tree.root.add_child(main)
    main._start(true)
    var s := State.new()
    s.create(_entity(1, State.PLAYER))
    var held := main.player.eyes.get_node_or_null("HeldItem") as MultiMeshInstance3D
    if held == null:
        main.free()
        return false
    var ok := not held.visible
    var item := {"item": 17, "proto": 1, "qty": 1, "hits": 200,
        "location": 0, "container": 0, "slot": "hand"}
    s.apply(211, {"items": [item]})
    main.view.sync(s)
    ok = ok and held.visible and held.multimesh != null
    var camera: Transform3D = main.player.eyes.global_transform
    var ready := held.transform
    held.swing()
    for i in 2:
        await tree.process_frame
    held.swing()
    for i in 8:
        await tree.process_frame
    ok = ok and held.transform != ready and main.player.eyes.global_transform == camera
    for i in 42:
        await tree.process_frame
    ok = ok and held.transform.is_equal_approx(ready)
    main.settings.prefs.reduced_motion = true
    main._apply_settings()
    held.swing()
    for i in 10:
        await tree.process_frame
    ok = ok and held.transform.is_equal_approx(ready)
    item = item.duplicate()
    item.slot = "pack"
    s.apply(211, {"items": [item]})
    main.view.sync(s)
    ok = ok and not held.visible
    main.view.clear()
    ok = ok and not held.visible
    main.free()
    return ok
