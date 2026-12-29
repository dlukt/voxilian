extends RefCounted

func test_live_rest_hint_tracks_limit_wind_and_shrine_without_changing_the_vigor_bar() -> bool:
    var state := preload("res://world/state.gd").new()
    state.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    var hud := preload("res://ui/hud.tscn").instantiate()
    Engine.get_main_loop().root.add_child(hud)
    var line := hud.get_node_or_null("%RestHint") as Control
    if not line:
        hud.free()
        return false
    hud.begin(false)
    hud.update_stats(state)
    var ok := not line.visible
    state.apply(207, {"entity": 1, "stat_id": 3, "value": 54, "max": 200, "curmax": 77})
    hud.live(state, "Traveler")
    var detail := hud.get_node("%RestDetail") as Label
    ok = ok and line.visible and hud.get_node("%RestKey").text == "V"
    ok = ok and "Rest" in detail.text and "77" in detail.text
    state.apply(207, {"entity": 1, "stat_id": 5, "value": 1})
    hud.update_stats(state)
    ok = ok and "Stand" in detail.text and "Resting" in hud.get_node("%Conditions").text
    state.entities[1].pos = Vector3i(-2500, 0, 7000)
    hud.locate(state)
    ok = ok and "3×" in detail.text
    state.apply(207, {"entity": 1, "stat_id": 3, "value": 85, "max": 200, "curmax": 77})
    hud.update_stats(state)
    ok = ok and "limit" in detail.text and hud.get_node("%Vitals/Vigor/Value").text == "85 / 200"
    state.apply(207, {"entity": 1, "stat_id": 7, "value": 1})
    hud.update_stats(state)
    ok = ok and "paused" in detail.text
    hud.lobby()
    ok = ok and not line.visible
    hud.free()
    return ok

func test_hud_exposes_only_committed_player_data() -> bool:
    if not ResourceLoader.exists("res://ui/hud.tscn"):
        return false
    var tree := Engine.get_main_loop() as SceneTree
    var main := (load(ProjectSettings.get_setting("application/run/main_scene")) as PackedScene).instantiate()
    tree.root.add_child(main)
    var hud = main.get_node("HUD")
    var vitals := hud.get_node("%Vitals") as Control
    var pack := hud.get_node("%Pack") as Control
    var notice := hud.get_node("%Notice") as Control
    var ok := not vitals.visible and not notice.visible and not pack.visible
    hud.get_node("%Replay").pressed.emit()
    for tick in 14:
        await tree.physics_frame
    ok = ok and notice.visible and not vitals.visible and not pack.visible
    for tick in 90:
        await tree.physics_frame
    var tab := InputEventKey.new()
    tab.pressed = true
    tab.physical_keycode = KEY_TAB
    tree.root.push_input(tab)
    await tree.process_frame
    ok = (ok and vitals.visible and not notice.visible and pack.visible
        and vitals.get_node("HP/Value").text == "20 / 20"
        and vitals.get_node("Mana/Value").text == "19 / 20"
        and vitals.get_node("Vigor/Value").text == "100 / 200"
        and "500" in hud.get_node("%Items").text
        and "Blink" in hud.get_node("%Learned").text)
    hud.get_node("%Practice").pressed.emit()
    ok = ok and not vitals.visible and not pack.visible
    main.free()
    return ok

func test_hud_fits_expanded_viewports() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var replay := preload("res://net/replay.gd").new()
    replay.start()
    var viewport := SubViewport.new()
    tree.root.add_child(viewport)
    var hud = preload("res://ui/hud.tscn").instantiate()
    viewport.add_child(hud)
    hud.begin(false)
    hud.refresh(replay)
    var ok := await _fits(viewport, hud)
    for tick in 160:
        replay.advance()
    hud.refresh(replay)
    hud.toggle_pack()
    hud.set_captured(true)
    ok = ok and await _fits(viewport, hud)
    hud.set_captured(false)
    await tree.process_frame
    ok = ok and viewport.gui_get_focus_owner() == hud.get_node("%Resume")
    viewport.free()
    return ok

func _fits(viewport: SubViewport, hud: CanvasLayer) -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    for size in [Vector2i(1152, 648), Vector2i(1536, 648), Vector2i(1152, 864), Vector2i(1152, 1706)]:
        viewport.size = size
        for frame in 3:
            await tree.process_frame
        var screen := Rect2(Vector2.ZERO, Vector2(size))
        for node in hud.find_children("*", "Control", true, false):
            var control := node as Control
            if control.is_visible_in_tree() and not screen.encloses(control.get_global_rect()):
                push_error("Clipped %s %s at %s" % [control.name, control.get_global_rect(), size])
                return false
        var center: Vector2 = hud.get_node("Crosshair").get_global_rect().get_center()
        if center.distance_to(screen.get_center()) > 1:
            return false
    return true
