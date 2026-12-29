extends RefCounted

const Main := preload("res://app/main.tscn")
const State := preload("res://world/state.gd")
const Session := preload("res://net/session.gd")
const SWING := [103, {"target": 9}]

var sent := []

func _fight() -> Node:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var world := State.new()
    world.create({"entity": 1, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    world.create({"entity": 9, "kind": State.HOSTILE, "pos": Vector3i(0, 0, -1500), "proto": 1071})
    world.create({"entity": 10, "kind": State.HOSTILE, "pos": Vector3i(1300, 0, 0), "proto": 1071})
    var air := PackedByteArray()
    air.resize(4096)
    world.terrain.chunks[Vector2i.ZERO] = air
    world.focus(9)
    main._online = true
    main.welcome.hide()
    main.account.hide()
    main.live.session.phase = Session.Phase.PLAYING
    main.live.session.world = world
    main.game.begin(world)
    main.player.enter(world.terrain, Vector3.ZERO, 0, 0.0, true)
    sent.clear()
    main.game.request.disconnect(main._game_action)
    main.game.request.connect(func(code, payload): sent.append([code, payload]))
    return main

func _key(code: Key, pressed: bool, echo := false) -> void:
    var key := InputEventKey.new()
    key.physical_keycode = code
    key.pressed = pressed
    key.echo = echo
    Engine.get_main_loop().root.push_input(key)

func test_hold_interact_or_attack_repeats_only_on_the_original_creature() -> bool:
    var ok := true
    for code in [KEY_E, KEY_F]:
        var main := _fight()
        var game = main.game
        game.update(main.player.eyes, true)
        ok = ok and "Hold" in game._prompt.text and "E" in game._prompt.text and "F" in game._prompt.text
        ok = ok and game._prompt.visible and not game._hint.visible
        ok = ok and game._prompt.get_rect() == game._hint.get_rect()
        _key(code, true)
        var now := Time.get_ticks_msec()
        _key(code, true, true)
        _key(KEY_E if code == KEY_F else KEY_F, true)
        _key(KEY_E if code == KEY_F else KEY_F, false)
        game.update(main.player.eyes, true, now + 900)
        ok = ok and sent == [SWING] and "Release" in game._prompt.text
        # Looking elsewhere must not turn a held key into a new target.
        main.player.eyes.look_at(Vector3(1.3, 0.4, 0.1))
        game.update(main.player.eyes, true, now + 1100)
        ok = ok and game.aim == 10 and game.state.target == 9
        game.update(main.player.eyes, true, now + 5100)
        game.update(main.player.eyes, true, now + 5110)
        ok = ok and sent == [SWING, SWING, SWING]
        _key(code, false)
        game.update(main.player.eyes, true, now + 7000)
        ok = ok and sent.size() == 3 and "Release" not in game._prompt.text
        main.player.eyes.rotation = Vector3.ZERO
        game.state.focus(0)
        game.update(main.player.eyes, true)
        ok = ok and not game._prompt.visible and game._hint.visible
        main.free()
    return ok

func test_held_attack_stops_on_losing_control_or_target() -> bool:
    var ok := true
    for reason in ["release", "focus", "menu", "chat", "select", "removed", "kill", "death", "leave"]:
        var main := _fight()
        var game = main.game
        var world: State = game.state
        _key(KEY_E, true)
        match reason:
            "release": _key(KEY_E, false)
            "focus":
                main.player.notification(Node.NOTIFICATION_APPLICATION_FOCUS_OUT)
                main.player.notification(Node.NOTIFICATION_APPLICATION_FOCUS_IN)
                main.player.resume()
            "menu":
                game.pack()
                game.close()
            "chat":
                game.chat()
                game.close()
            "select": world.focus(10)
            "removed":
                world.apply(206, {"entity": 9})
                world.create({"entity": 11, "kind": State.DROP, "pos": Vector3i(0, 0, -1500), "proto": 2})
            "kill": world.apply(214, {"victim": 9})
            "death": world.apply(214, {"victim": State.SELF})
            "leave":
                game.end()
                game.begin(world)
        game.update(main.player.eyes, true, Time.get_ticks_msec() + 2000)
        _key(KEY_E, false)
        ok = ok and sent == [SWING]
        main.free()
    return ok

func test_hold_waits_for_reach_and_does_not_queue_missed_swings() -> bool:
    var main := _fight()
    var game = main.game
    var rat: Dictionary = game.state.entities[9]
    rat.pos.z = -2300
    _key(KEY_E, true)
    var now := Time.get_ticks_msec()
    game.update(main.player.eyes, true, now + 3000)
    var ok := sent.is_empty()
    rat.pos.z = -2000
    game.update(main.player.eyes, true, now + 3100)
    rat.pos.z = -2100
    game.update(main.player.eyes, true, now + 6000)
    ok = ok and sent == [SWING]
    rat.pos.z = -1900
    game.update(main.player.eyes, true, now + 6050)
    game.update(main.player.eyes, true, now + 6100)
    _key(KEY_E, false)
    main.free()
    return ok and sent == [SWING, SWING]

func test_loot_and_player_attacks_stay_single_use() -> bool:
    var main := _fight()
    var game = main.game
    var world: State = game.state
    world.create({"entity": 11, "kind": State.DROP, "pos": Vector3i.ONE, "proto": 2})
    world.create({"entity": 12, "kind": State.PLAYER, "pos": Vector3i.ONE, "proto": 0})
    world.apply(207, {"entity": 12, "stat_id": 16, "value": State.HOSTILE})
    world.focus(11)
    _key(KEY_E, true)
    game.update(main.player.eyes, true, Time.get_ticks_msec() + 2000)
    _key(KEY_E, false)
    world.focus(12)
    _key(KEY_F, true)
    game.update(main.player.eyes, true, Time.get_ticks_msec() + 4000)
    _key(KEY_F, false)
    main.free()
    return sent == [[106, {"entity": 11, "item": 11}], [103, {"target": 12}]]

func test_attack_follows_a_remapped_mouse_button() -> bool:
    var main := _fight()
    var game = main.game
    var prefs = main.settings.prefs
    prefs.rebind("attack", -MOUSE_BUTTON_RIGHT)
    prefs.apply()
    game.update(main.player.eyes, true)
    var ok: bool = "Mouse 2" in game._prompt.text
    var event := InputEventMouseButton.new()
    event.button_index = MOUSE_BUTTON_RIGHT
    event.pressed = true
    main.get_tree().root.push_input(event)
    var now := Time.get_ticks_msec()
    game.update(main.player.eyes, true, now + 1100)
    ok = ok and "Release Mouse 2" in game._prompt.text
    event.pressed = false
    main.get_tree().root.push_input(event)
    game.update(main.player.eyes, true, now + 2200)
    prefs.reset()
    prefs.apply()
    main.free()
    return ok and sent == [SWING, SWING]
