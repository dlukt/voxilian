extends RefCounted

func test_launch_faces_the_planks() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := (load(ProjectSettings.get_setting("application/run/main_scene")) as PackedScene).instantiate()
    tree.root.add_child(main)
    _press(tree, "practice")
    var camera := tree.root.get_camera_3d()
    var center := tree.root.get_visible_rect().get_center()
    var hit: Variant = AABB(Vector3(-45, 0, 112), Vector3(2, 1, 1)).intersects_ray(
        camera.global_position, camera.project_ray_normal(center))
    var correct: bool = hit != null and main.get_node("HUD/Crosshair").get_rect().get_center().distance_to(center) < 1.0
    main.free()
    return correct

func test_controls_walk_look_focus_and_reset() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := (load(ProjectSettings.get_setting("application/run/main_scene")) as PackedScene).instantiate()
    tree.root.add_child(main)
    _press(tree, "practice")
    var player := main.get_node("World/Player") as Node3D
    var camera := tree.root.get_camera_3d()
    var start := player.position
    if not InputMap.has_action("move_forward"):
        main.free()
        return false
    Input.action_press("move_forward")
    for tick in 4:
        await tree.physics_frame
    var walked := player.position.z < start.z
    var mouse := InputEventMouseMotion.new()
    mouse.screen_relative = Vector2(30, 2000)
    tree.root.push_input(mouse)
    var looked := player.rotation.y < 0 and camera.rotation.x < -1 and camera.rotation.x > -PI / 2
    tree.root.propagate_notification(Node.NOTIFICATION_APPLICATION_FOCUS_OUT)
    for tick in 2:
        await tree.physics_frame
    var paused := player.position
    await tree.physics_frame
    Input.action_release("move_forward")
    var stopped := player.position == paused and Input.mouse_mode == Input.MOUSE_MODE_VISIBLE
    var reset := InputEventAction.new()
    reset.action = "restart"
    reset.pressed = true
    tree.root.push_input(reset)
    var returned := player.position == start and player.rotation.y == 0
    main.free()
    return walked and looked and stopped and returned

func _press(tree: SceneTree, action: StringName) -> void:
    var event := InputEventAction.new()
    event.action = action
    event.pressed = true
    tree.root.push_input(event)
    event.pressed = false
    tree.root.push_input(event)

func test_remote_look_uses_absolute_positions_and_drops_stale_drags() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := preload("res://app/main.tscn").instantiate()
    var file := "user://test-look-%d.cfg" % Time.get_ticks_usec()
    main.settings.config_path = file
    tree.root.add_child(main)
    _press(tree, "practice")
    var player := main.get_node("World/Player") as Node3D
    var camera := tree.root.get_camera_3d()
    var pitch := camera.rotation.x
    var toggle := InputEventKey.new()
    toggle.physical_keycode = KEY_F2
    toggle.pressed = true
    tree.root.push_input(toggle)
    var button := InputEventMouseButton.new()
    button.button_index = MOUSE_BUTTON_RIGHT
    button.pressed = true
    button.position = Vector2(280, 220)
    var move := InputEventMouseMotion.new()
    move.position = Vector2(410, 260)
    tree.root.push_input(move, true)
    var prefs := preload("res://app/preferences.gd").new()
    prefs.read_from(file)
    var ok: bool = is_zero_approx(player.rotation.y) and prefs.remote_look
    tree.root.push_input(button, true)
    tree.root.push_input(move, true)
    ok = ok and player.rotation.y < -0.2 and camera.rotation.x < pitch
    var facing := player.rotation.y
    button.pressed = false
    tree.root.push_input(button, true)
    move.position = Vector2(30, 40)
    tree.root.push_input(move, true)
    ok = ok and is_equal_approx(player.rotation.y, facing)
    button.pressed = true
    tree.root.push_input(button, true)
    tree.root.propagate_notification(Node.NOTIFICATION_APPLICATION_FOCUS_OUT)
    tree.root.propagate_notification(Node.NOTIFICATION_APPLICATION_FOCUS_IN)
    _press(tree, "capture_mouse")
    tree.root.push_input(move, true)
    ok = ok and is_equal_approx(player.rotation.y, facing)
    tree.root.push_input(toggle)
    move.screen_relative = Vector2(50, 0)
    tree.root.push_input(move, true)
    ok = ok and player.rotation.y < facing
    prefs.read_from(file)
    ok = ok and not prefs.remote_look
    DirAccess.remove_absolute(ProjectSettings.globalize_path(file))
    main.free()
    return ok

func test_remote_lock_turns_without_drag_or_raw_input_and_stops_on_focus_loss() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := preload("res://app/main.tscn").instantiate()
    var file := "user://test-lock-%d.cfg" % Time.get_ticks_usec()
    main.settings.config_path = file
    tree.root.add_child(main)
    var player := main.get_node("World/Player") as Node3D
    player.set("remote_session", true)
    _press(tree, "practice")
    var camera := tree.root.get_camera_3d()
    var move := InputEventMouseMotion.new()
    var bounds := tree.root.get_visible_rect()
    var facing := player.rotation.y
    var pitch := camera.rotation.x
    move.position = bounds.get_center()
    tree.root.push_input(move, true)
    var ok := is_equal_approx(facing, player.rotation.y) and is_equal_approx(pitch, camera.rotation.x)
    move.position += Vector2(70, 25)
    tree.root.push_input(move, true)
    ok = ok and player.rotation.y < facing and camera.rotation.x < pitch
    move.position.x = bounds.end.x - 1
    tree.root.push_input(move, true)
    facing = player.rotation.y
    for frame in 4:
        await tree.process_frame
    ok = ok and player.rotation.y < facing
    # Moving away from the screen edge stops the continuous turn.
    move.position.x -= 60
    tree.root.push_input(move, true)
    facing = player.rotation.y
    for frame in 3:
        await tree.process_frame
    ok = ok and is_equal_approx(facing, player.rotation.y)
    move.position.x = bounds.end.x - 1
    tree.root.push_input(move, true)
    _press(tree, "toggle_mouse_look")
    facing = player.rotation.y
    move.position = bounds.get_center()
    tree.root.push_input(move, true)
    await tree.process_frame
    ok = ok and is_equal_approx(facing, player.rotation.y)
    _press(tree, "toggle_mouse_look")
    tree.root.push_input(move, true)
    move.position.x = bounds.end.x - 1
    tree.root.push_input(move, true)
    tree.root.propagate_notification(Node.NOTIFICATION_APPLICATION_FOCUS_OUT)
    facing = player.rotation.y
    tree.root.propagate_notification(Node.NOTIFICATION_APPLICATION_FOCUS_IN)
    _press(tree, "capture_mouse")
    for frame in 3:
        await tree.process_frame
    ok = ok and is_equal_approx(facing, player.rotation.y)
    DirAccess.remove_absolute(ProjectSettings.globalize_path(file))
    main.free()
    return ok

func test_keyboard_look_stops_at_menus_and_waits_for_release() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := preload("res://app/main.tscn").instantiate()
    tree.root.add_child(main)
    _press(tree, "practice")
    var player := main.get_node("World/Player") as Node3D
    var eyes := tree.root.get_camera_3d()
    var initial := eyes.rotation.x
    if not InputMap.has_action("look_right") or not InputMap.has_action("look_up"):
        main.free()
        return false
    Input.action_press("look_right")
    Input.action_press("look_up")
    for i in 4:
        await tree.process_frame
    var facing := player.rotation.y
    var ok := facing < 0 and eyes.rotation.x > initial
    _press(tree, "settings")
    await tree.process_frame
    _press(tree, "settings")
    await tree.process_frame
    ok = ok and main.player.captured and is_equal_approx(facing, player.rotation.y)
    Input.action_release("look_right")
    Input.action_release("look_up")
    await tree.process_frame
    Input.action_press("look_right")
    await tree.process_frame
    Input.action_release("look_right")
    ok = ok and player.rotation.y < facing
    main.free()
    return ok

func test_replay_scene() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := (load(ProjectSettings.get_setting("application/run/main_scene")) as PackedScene).instantiate()
    tree.root.add_child(main)
    _press(tree, "practice")
    var ok := await _exercise_replay(tree, main)
    Input.action_release("move_forward")
    main.free()
    return ok

func _exercise_replay(tree: SceneTree, main: Node) -> bool:
    var player = main.get_node("World/Player")
    var actors := main.get_node_or_null("World/Actors")
    _press(tree, "replay")
    if player.terrain != null or actors == null:
        return false
    Input.action_press("move_forward")
    var start: Vector3 = player.position
    for tick in 17:
        await tree.physics_frame
    _press(tree, "interrupt")
    for tick in 35:
        await tree.physics_frame
    Input.action_release("move_forward")
    if player.position != start or player.terrain != null or actors.get_child_count() != 0:
        return false
    _press(tree, "restart")
    for tick in 52:
        await tree.physics_frame
    if player.terrain == null or player.position != Vector3.ZERO or not actors.has_node("Actor2"):
        return false
    for tick in 22:
        await tree.physics_frame
    if not actors.has_node("Actor3"):
        return false
    var visitor := actors.get_node("Actor3") as Node3D
    var left := visitor.position.x
    for tick in 43:
        await tree.physics_frame
    if left >= 0 or visitor.position.x <= 0:
        return false
    for tick in 30:
        await tree.physics_frame
    if actors.get_child_count() != 1 or actors.has_node("Actor3"):
        return false
    var hud = main.get_node("HUD")
    _press(tree, "show_pack")
    if not hud.pack.visible or "500" not in hud.get_node("%Items").text:
        return false
    _press(tree, "interrupt")
    if (player.terrain != null or actors.get_child_count() or main.get_node("World/Ground").get_child_count()
            or hud.pack.visible or hud.vitals.visible or hud.get_node("%Items").text != ""
            or hud.get_node("%Learned").text != ""):
        return false
    _press(tree, "restart")
    if player.terrain != null or actors.get_child_count() or hud.pack.visible:
        return false
    for tick in 75:
        await tree.physics_frame
    if (player.terrain == null or actors.get_child_count() != 2 or not actors.has_node("Actor2")
            or not actors.has_node("Actor3") or hud.pack.visible):
        return false
    _press(tree, "practice")
    return (actors.get_child_count() == 0 and player.position == start
        and main.get_node("World/Ground").get_child_count() == 1)

func test_world_ready_cannot_grab_mouse_from_another_window() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := (load(ProjectSettings.get_setting("application/run/main_scene")) as PackedScene).instantiate()
    tree.root.add_child(main)
    var player = main.get_node("World/Player")
    _press(tree, "replay")
    tree.root.propagate_notification(Node.NOTIFICATION_APPLICATION_FOCUS_OUT)
    for tick in 52:
        await tree.physics_frame
    var ok: bool = player.terrain != null and not player.captured
    tree.root.propagate_notification(Node.NOTIFICATION_APPLICATION_FOCUS_IN)
    ok = ok and not player.captured
    _press(tree, "capture_mouse")
    ok = ok and player.captured
    main.free()
    return ok

func test_practice_crosshair_intersects_the_rendered_plank_face() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := (load(ProjectSettings.get_setting("application/run/main_scene")) as PackedScene).instantiate()
    tree.root.add_child(main)
    _press(tree, "practice")
    var camera := tree.root.get_camera_3d()
    var instance := main.get_node("World/Ground").get_child(0) as MeshInstance3D
    var faces := instance.mesh.get_faces()
    var ray := camera.project_ray_normal(tree.root.get_visible_rect().get_center())
    var start := instance.to_local(camera.global_position)
    var ok := false
    for i in range(0, faces.size(), 3):
        var point: Variant = Geometry3D.ray_intersects_triangle(start, ray,
            faces[i], faces[i + 1], faces[i + 2])
        if point != null:
            var hit := instance.to_global(point)
            if is_equal_approx(hit.z, 113.0) and hit.y > 0 and hit.y < 1:
                ok = true
                break
    main.free()
    return ok

func test_narrow_window_keeps_the_fletcher_in_view() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var viewport := SubViewport.new()
    tree.root.add_child(viewport)
    var main := (load(ProjectSettings.get_setting("application/run/main_scene")) as PackedScene).instantiate()
    viewport.add_child(main)
    var hud = main.get_node("HUD")
    hud.get_node("%Replay").pressed.emit()
    for tick in 55:
        await tree.physics_frame
    var camera := viewport.get_camera_3d()
    var ok := true
    for size in [Vector2i(1152, 648), Vector2i(1152, 1706), Vector2i(1152, 1152)]:
        viewport.size = size
        await tree.process_frame
        var feet := camera.unproject_position(Vector3(2, 0, -2))
        var head := camera.unproject_position(Vector3(2, 2.2, -2))
        ok = ok and feet.x < size.x * 0.91 and feet.y < size.y and head.y > 0
    viewport.free()
    return ok

func test_welcome_allows_offline_and_online_without_capturing_the_mouse() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := preload("res://app/main.tscn").instantiate()
    tree.root.add_child(main)
    var welcome := main.find_child("Welcome", true, false) as Control
    var ok: bool = welcome != null and welcome.visible and not main.player.captured
    if ok:
        _press(tree, "play_online")
        ok = not welcome.visible and main.account.visible and not main.player.captured
        main.account.offline.emit()
        ok = ok and welcome.visible and not main.account.visible
        _press(tree, "practice")
        ok = ok and main.player.captured and not welcome.visible
        ok = ok and main.player.eyes == tree.root.get_camera_3d()
    main.free()
    return ok
