extends SceneTree

# Started by run.py. All actions go through the regular UI and live protocol.
const Main := preload("res://app/main.tscn")
const State := preload("res://world/state.gd")
const Action := preload("res://world/actions.gd")
var buyer: Node
var observer: Node
var browsers := []
var entries := 0
var jumps := []
var samples := []
var last_usec := 0
var accepted_ms := 0
var entry_bytes := 0

func _initialize() -> void:
    await process_frame
    if not OS.get_environment("VOX_TEST_MODE") in ["classic", "procedural"]:
        _fail("Start this test with tests/live/run.py")
        return
    var viewport := SubViewport.new()
    viewport.own_world_3d = true
    viewport.render_target_update_mode = SubViewport.UPDATE_DISABLED
    root.add_child(viewport)
    observer = _client(viewport, 1)
    buyer = _client(root, 0)
    buyer.live.received.connect(_watch)
    await _login(observer, "Linden")
    observer.player.release()
    await _login(buyer, "Kestrel")
    await _market()
    await _logout(buyer)
    await _until(func(): return _players(observer) == 1, "buyer departure")
    await _login(buyer, "")
    await _until(func(): return _players(observer) == 2, "buyer re-entry")
    var world: State = buyer.game.state
    var armed := false
    for it in world.inventory.values():
        if it.proto == 1 and it.slot == "hand":
            armed = true
    if not armed or world.count(2) != 300 or world.count(2201) != 20:
        _fail("purchase persistence")
        return
    await _logout(observer)
    viewport.queue_free()
    await _east_road()
    var menu := InputEventAction.new()
    menu.action = "release_mouse"
    menu.pressed = true
    root.push_input(menu)
    _click(buyer, "Leave")
    await _until(func(): return _button(buyer, "Create1") != null, "character change")
    await _enter(buyer, 1, "Harbor")
    await _gate()
    await _logout(buyer)
    await _login(buyer, "")
    world = buyer.game.state
    await _until(func(): return world.stat(State.PRACTICE_SWINGS) == 4, "practice on re-entry")
    if world.stat(State.PRACTICE_PROFICIENCY) != 450 or Action.weapon(world) or world.practice_threshold() != 75:
        _fail("practice or equipped weapon was not saved")
        return
    print("Journey practice  4 / 75 unarmed swings restored after sign-in")
    await _logout(buyer)
    print("Journey complete")
    quit()

func _client(parent: Node, user: int) -> Node:
    var main := Main.instantiate()
    parent.add_child(main)
    main.browser_opener = _browser.bind(user)
    main.auth.failed.connect(_fail)
    main.live.failed.connect(_fail)
    main.live.notice.connect(_fail)
    return main

func _browser(address: String, user: int) -> int:
    var proc := OS.execute_with_pipe(OS.get_environment("VOX_TEST_PYTHON"),
        ["tests/live/run.py", "--browser", str(user)], false)
    if proc.is_empty():
        return FAILED
    browsers.append(proc)
    proc.stdio.store_line(address)
    proc.stdio.flush()
    return OK

func _login(main: Node, title: String) -> void:
    if main.welcome.visible:
        main.welcome.play_online.emit()
    _click(main, "SignIn")
    await _until(func(): return _button(main, "SignOut") != null, "browser sign-in", 200000)
    await _enter(main, 0, title)

func _enter(main: Node, slot: int, title: String) -> void:
    var enter := "Enter%d" % slot
    if title:
        _click(main, "Create%d" % slot)
        var field := main.find_child("CharacterName", true, false) as LineEdit
        field.text = title
        field.text_changed.emit(title)
        if title == "Kestrel":
            _click(main, "NextStep")
            var attributes: Array[Node] = main.account.body.find_children("*", "SpinBox", true, false)
            for i in 6:
                attributes[i].value = [50, 15, 50, 50, 5, 30][i]
            _click(main, "NextStep")
            for id in [401, 421, 430]:
                _button(main, "PickSkill%d" % id).button_pressed = true
        _click(main, "Create")
        await _until(func(): return _button(main, enter) != null, "creation")
        var health := main.find_child("BaseHP%d" % slot, true, false) as Label
        if not health or health.text != "Base HP 20":
            _fail("roster health")
            return
    entry_bytes = main.live.terrain_bytes
    var start := Time.get_ticks_msec()
    _click(main, enter)
    await _until(func(): return main.live.playing() and main.game.state.count(2) > 0, "inventory")
    main.player.resume()
    accepted_ms = Time.get_ticks_msec() - start
    var info: Dictionary = main.live.session.welcome
    var generated := OS.get_environment("VOX_TEST_MODE") == "procedural"
    if info.mode != int(generated) or (generated and info.seed != -1):
        _fail("world descriptor")

func _market() -> void:
    await _until(func(): return _players(buyer) == 2 and _players(observer) == 2, "two players")
    _start_sample()
    var world: State = buyer.game.state
    buyer.player.rotation.y = 0
    await create_timer(1.0).timeout
    Input.action_press("move_left")
    await _until(func(): return _x() < -1400, "walking west")
    Input.action_release("move_left")
    Input.action_press("move_right")
    await _until(func(): return _x() >= 0, "walking east")
    buyer.game.chat()
    await create_timer(0.4).timeout
    var stopped := _x()
    await create_timer(0.3).timeout
    Input.action_release("move_right")
    if _x() != stopped or buyer.player.captured:
        _fail("movement while typing")
        return
    buyer.game.submit("Good day")
    await _until(func(): return observer.game.lines.back().ends_with("Good day"), "speech")
    observer.game.chat()
    observer.game.submit("Hello Kestrel")
    observer.player.release()
    await _until(func(): return buyer.game.lines.back().ends_with("Hello Kestrel"), "reply")
    var offset: Vector3 = Vector3(2, 1.3, -2) - buyer.player.eyes.global_position
    buyer.player.rotation.y = -atan2(offset.x, -offset.z)
    buyer.player.eyes.rotation.x = atan2(offset.y, Vector2(offset.x, offset.z).length())
    await _until(func(): return world.shops.has(buyer.game.aim), "fletcher")
    await create_timer(1.0).timeout
    buyer.game.interact(buyer.game.aim)
    await create_timer(1.5).timeout
    _click(buyer, "Buy2201")
    await _until(func(): return world.count(2201) == 20 and world.count(2) == 300, "arrows")
    await create_timer(0.5).timeout
    buyer.game.close()
    await create_timer(0.5).timeout
    if observer.game.state.count(2) != 500 or entries != 1:
        _fail("observer inventory or session")
        return
    _report("market")

func _armsmaster(world: State) -> void:
    Input.action_press("move_left")
    await _until(func(): return _x() <= -8200, "walk to Armsmaster")
    Input.action_release("move_left")
    var tutor := 0
    for handle in world.shops:
        if world.entities[handle].proto == 2007:
            tutor = handle
    if not tutor or not Action.in_range(world, tutor):
        _fail("Armsmaster")
        return
    buyer.game.interact(tutor)
    var replies := []
    var record := func(text): replies.append(text)
    buyer.live.notice.disconnect(_fail)
    buyer.live.notice.connect(record)
    _click(buyer, "Buy33218")
    await _until(func(): return not replies.is_empty(), "Brawling requirement")
    buyer.live.notice.disconnect(record)
    buyer.live.notice.connect(_fail)
    if "20 of 157" not in buyer.game.menu.feedback.text or world.abilities.skills.has(450):
        _fail("Brawling lesson should show the tier 1 shortfall")
        return
    buyer.game.close()
    print("Journey trainer  20 of 157 points for Brawling")

func _east_road() -> void:
    var world: State = buyer.game.state
    await _until(func(): return world.abilities.skills.size() == 3, "starting skills")
    if not world.abilities.skills.has_all([401, 421, 430]):
        _fail("wrong starting skills")
        return
    buyer.player.rotation.y = 0
    await _armsmaster(world)
    buyer.game.pack()
    for item in world.inventory.values():
        if item.slot == "hand":
            _click(buyer, "Item%d" % item.item)
            _click(buyer, "UseItem")
            break
    await _until(func(): return Action.weapon(world).is_empty(), "free hands")
    buyer.game.close()
    Input.action_press("run")
    Input.action_press("move_right")
    await _until(func(): return _x() >= 35000, "first east road encounter")
    Input.action_release("move_right")
    await _until(func(): return not _nearby_rats(world).is_empty(), "approaching rat")
    var rats := _nearby_rats(world)
    if rats.values() != [1071]:
        _fail("expected one young rat at the first encounter")
        return
    var rat: int = rats.keys()[0]
    await _until(func(): return Action.distance(world, rat) <= 2.0, "rat in range")
    world.focus(rat)
    for code in [KEY_E, KEY_F]:
        var start := world.stat(State.PRACTICE_SWINGS)
        var hold := InputEventKey.new()
        hold.physical_keycode = code
        hold.pressed = true
        root.push_input(hold)
        await _until(func(): return world.stat(State.PRACTICE_SWINGS) == start + 2, "two swings on one press")
        hold.pressed = false
        root.push_input(hold)
        await create_timer(1.25).timeout
        if world.stat(State.PRACTICE_SWINGS) != start + 2:
            _fail("another swing after release")
            return
        print("Journey held ", OS.get_keycode_string(code), "  two counted attacks, stopped on release")
    Input.action_press("move_left")
    await _until(func(): return _x() <= -2200, "retreat into Saltwind")
    Input.action_release("move_left")
    Input.action_release("run")
    buyer.game.navigation.open()
    _click(buyer, "TrackShrine")
    Input.action_press("move_back")
    await _until(func(): return world.entities[State.SELF].pos.z >= 6700, "shrine")
    Input.action_release("move_back")
    var key := InputEventKey.new()
    key.pressed = true
    key.physical_keycode = KEY_V
    root.push_input(key)
    key.pressed = false
    root.push_input(key)
    await _until(func(): return world.stat(5) == 1, "start resting")
    if world.rest_limit() <= 0 or not "Stand" in buyer.hud.get_node("%RestDetail").text:
        _fail("rest status")
        return
    buyer.game.pack()
    _click(buyer, "Rest")
    await _until(func(): return world.stat(5) == 0, "stand from pack")
    buyer.game.book()
    var practice := buyer.find_child("PracticeCount", true, false) as Label
    if not practice or "4 / 75" not in practice.text:
        _fail("missing swing in ability book")
        return
    buyer.game.close()
    print("Journey east road  young rat, punch, retreat, shrine, rest, stand, practice")

func _nearby_rats(world: State) -> Dictionary:
    var rats := {}
    var here := Vector3(world.entities[State.SELF].pos)
    for row in world.entities.values():
        if row.kind == State.HOSTILE and row.proto in [1027, 1071] and here.distance_to(Vector3(row.pos)) <= 16000:
            rats[row.entity] = row.proto
    return rats

func _gate() -> void:
    _start_sample()
    buyer.player.rotation.y = PI / 2
    await create_timer(1.0).timeout
    Input.action_press("move_forward")
    Input.action_press("run")
    await _until(func(): return _x() < -190000, "west crossing", 35000)
    Input.action_release("move_forward")
    Input.action_release("run")
    await _until(_loaded, "vaults")
    await create_timer(0.3).timeout
    buyer.player.rotation.y = -PI / 2
    Input.action_press("move_forward")
    await _until(func(): return _x() > -190000, "return")
    Input.action_release("move_forward")
    await _until(_loaded, "return terrain")
    await create_timer(0.4).timeout
    if entries != 3 or jumps != [-224000, -80000]:
        _fail("portal continuity")
        return
    _report("gate")

func _watch(frame: Dictionary) -> void:
    if frame.opcode == 219:
        entries += 1
    if entries == 3 and frame.opcode == 205 and frame.payload.entity == State.SELF:
        var x := _x()
        if x in [-224000, -80000] and not x in jumps:
            jumps.append(x)

func _loaded() -> bool:
    var terrain = buyer.game.state.terrain
    return terrain.chunks.size() == terrain.cells.size() * 4 and buyer.view._queue.is_empty()

func _x() -> int:
    return buyer.game.state.entities[State.SELF].pos.x

func _players(main: Node) -> int:
    var n := 0
    for row in main.game.state.entities.values():
        n += int(row.kind == State.PLAYER)
    return n

func _logout(main: Node) -> void:
    main.account.logout.emit()
    await _until(func(): return _button(main, "SignIn") != null, "sign-out")
    if main.account.feedback.text != "Signed out.":
        _fail("revocation")

func _button(main: Node, key: String) -> Button:
    return main.find_child(key, true, false) as Button

func _click(main: Node, key: String) -> void:
    var button := _button(main, key)
    if not button or button.disabled or not button.is_visible_in_tree():
        _fail("button " + key)
        return
    button.pressed.emit()

func _start_sample() -> void:
    samples.clear()
    last_usec = Time.get_ticks_usec()

func _process(_delta: float) -> bool:
    if last_usec:
        var now := Time.get_ticks_usec()
        samples.append((now - last_usec) / 1000.0)
        last_usec = now
    return false

func _report(route: String) -> void:
    last_usec = 0
    samples.sort()
    var ms := ""
    if DisplayServer.get_name() != "headless":
        ms = "  %d frames  median %.2f ms  p95 %.2f ms  max %.2f ms" % [
            samples.size(), samples[samples.size() / 2], samples[int(samples.size() * 0.95)], samples.back()]
        # Linux process high-water mark, including the two-client viewport.
        var status := FileAccess.open("/proc/self/status", FileAccess.READ)
        if status:
            while not status.eof_reached():
                var line := status.get_line()
                if line.begins_with("VmHWM:"):
                    ms += "  RSS %.1f MiB" % (line.to_int() / 1024.0)
                    break
    print("Journey %s  entry %d ms  terrain %d bytes  corrections %d%s" % [
        route, accepted_ms, buyer.live.terrain_bytes - entry_bytes, buyer.player.prediction.corrections, ms])

func _until(check: Callable, stage: String, timeout := 15000) -> void:
    var deadline := Time.get_ticks_msec() + timeout
    while not check.call():
        await process_frame
        if Time.get_ticks_msec() > deadline:
            _fail("timeout during " + stage)
            await process_frame

func _fail(reason: String) -> void:
    print("Journey failed  ", reason)
    quit(1)
