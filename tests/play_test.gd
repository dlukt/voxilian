extends RefCounted

const Main := preload("res://app/main.tscn")
const State := preload("res://world/state.gd")

func _learned(id: int, value: int, skill := true, cap := 99) -> Array:
    return [{"stat_id": 10 if skill else 9, "value": id},
        {"stat_id": 11, "min": 1, "max": 99, "value": value, "curmax": cap}]

func _receive_stats(game: Node, rows: Array) -> bool:
    var payload := {"entity": State.SELF, "stats": rows}
    if not game.state.apply(208, payload):
        return false
    game.receive(208, payload)
    return true

func _practice(prof: int, count: int, threshold := 75) -> Array:
    return [{"stat_id": State.PRACTICE_PROFICIENCY, "value": prof},
        {"stat_id": State.PRACTICE_SWINGS, "value": count, "max": threshold, "curmax": threshold}]

func test_a_punch_and_an_incoming_hit_have_distinct_targets_and_hp() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": State.SELF, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    s.create({"entity": 9, "kind": State.HOSTILE, "pos": Vector3i(0, 0, -1500), "proto": 1071})
    s.focus(9)
    var hp := {"entity": State.SELF, "stat_id": 1, "value": 20, "max": 20, "curmax": 20}
    s.apply(207, hp)
    main.live.session.phase = preload("res://net/session.gd").Phase.PLAYING
    main.live.session.world = s
    main.game.begin(s)
    main.hud.live(s, "Walker")
    main.player.enter(s.terrain, Vector3.ZERO, 0, 0.0, true)
    var bar := main.hud.get_node("%Vitals/HP/Value") as Label
    var punch := {"id": 2, "target": 9, "pos": s.entities[9].pos}
    main._packet({"opcode": 210, "payload": punch})
    var ok: bool = bar.text == "20 / 20" and main.game.lines.back() == "Young Rat was hit."
    # The server updates the victim's HP before announcing the rat's hit.
    hp = hp.duplicate()
    hp.value = 18
    s.apply(207, hp)
    main._packet({"opcode": 207, "payload": hp})
    main._packet({"opcode": 210, "payload": {"id": 2, "target": State.SELF, "pos": Vector3i.ZERO}})
    ok = ok and bar.text == "18 / 20" and "You were hit" in main.game.lines.back()
    ok = ok and "18 / 20 HP" in main.game.lines.back() and s.stat(1) == 18
    main.game.receive(210, {"id": 1, "target": 9, "pos": punch.pos})
    ok = ok and main.game.lines.back() == "An attack missed Young Rat."
    main.game.receive(210, {"id": 1, "target": State.SELF, "pos": Vector3i.ZERO})
    ok = ok and "no damage" in main.game.lines.back()
    main.game.receive(210, {"id": 3, "target": 9, "pos": punch.pos})
    ok = ok and main.game.lines.back() == "Young Rat took a lethal hit." and bar.text == "18 / 20"
    main.game.chat()
    var history := main.game.find_child("History", true, false) as RichTextLabel
    ok = ok and "Young Rat was hit." in history.text and "18 / 20 HP" in history.text
    main.free()
    return ok

func test_weapon_readiness_announced_once_without_a_false_gain() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": State.SELF, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    var game = main.game
    game.begin(s)
    var n: int = game.lines.size()
    var ok := _receive_stats(game, _practice(450, 0))
    ok = ok and _receive_stats(game, _practice(450, 14))
    ok = ok and _receive_stats(game, _practice(450, 15))
    ok = ok and _receive_stats(game, _practice(450, 74))
    # A different proficiency, updated threshold or immediate gain
    # must not leave a prompt to keep hitting with a full counter.
    ok = ok and _receive_stats(game, _practice(452, 75))
    ok = ok and _receive_stats(game, _practice(452, 14, 15))
    ok = ok and _receive_stats(game, _practice(452, 75))
    ok = ok and _receive_stats(game, _practice(452, 74))
    ok = ok and _receive_stats(game, _practice(452, 0))
    ok = ok and game.lines.size() == n
    ok = ok and _receive_stats(game, _practice(450, 74))
    game.begin(s)
    ok = ok and _receive_stats(game, _practice(450, 75))
    ok = ok and _receive_stats(game, _practice(450, 75))
    ok = ok and game.lines.size() == n + 1 and "75 swings" in game.lines.back()
    var gain := game.find_child("Improvement", true, false) as Label
    ok = ok and not gain.visible
    game.chat()
    var history := game.find_child("History", true, false) as RichTextLabel
    ok = ok and "Practice ready" in history.text and "Each hit" in history.text
    game.begin(s)
    ok = ok and _receive_stats(game, _practice(450, 75)) and game.lines.size() == n
    game.book()
    var practice := game.find_child("PracticeCount", true, false) as Label
    ok = ok and "75 / 75" in practice.text and "Ready" in practice.text and "Each hit" in practice.text
    ok = ok and _receive_stats(game, _practice(450, 0))
    ok = ok and "0 / 75" in practice.text and "Ready" not in practice.text and game.lines.size() == n
    main.free()
    return ok

func test_field_guide_shows_the_weapon_practice_threshold() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": State.SELF, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    var game = main.game
    game.begin(s)
    var ok := true
    # Show the normal rule before a first swing. Honor a server-supplied
    # threshold afterwards, just like the live count in the ability book.
    for threshold in [75, 50]:
        if threshold != 75:
            ok = ok and _receive_stats(game, _practice(450, 1, threshold))
        game.navigation.guide()
        var found := false
        for label in game.menu.body.find_children("*", "Label", true, false):
            if "swing %d" % threshold in label.text and "each hit" in label.text and "Misses" in label.text:
                found = true
        ok = ok and found
        game.close()
    main.free()
    return ok

func test_combat_log_does_not_orphan_a_fragment_of_an_older_message() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": State.SELF, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    var game = main.game
    game.begin(s)
    game.feedback("First line\nSecond line")
    game.feedback("Hit")
    game.feedback("Miss")
    var log_label := game.find_child("Messages", true, false) as Label
    var ok := log_label.text == "Hit\nMiss" and log_label.lines_skipped == 0
    game.chat()
    var history := game.find_child("History", true, false) as RichTextLabel
    ok = ok and "First line\nSecond line" in history.text
    main.free()
    return ok

func test_improvements_only_after_complete_personal_updates() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var game = main.game
    var s := State.new()
    s.create({"entity": State.SELF, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    game.begin(s)
    var n: int = game.lines.size()
    var two := [{"stat_id": 8, "value": 2}]
    var ok := _receive_stats(game, two + _learned(1, 21, false) + _learned(401, 10))
    ok = ok and _receive_stats(game, two + _learned(1, 22, false))
    ok = ok and game.lines.size() == n
    ok = ok and _receive_stats(game, _learned(401, 11))
    var gain := game.find_child("Improvement", true, false) as Label
    ok = ok and game.lines.size() == n + 2 and "Dodge" in game.lines.back()
    ok = ok and "10%" in game.lines.back() and "11%" in game.lines.back()
    ok = ok and gain != null and gain.visible and "Dodge" in gain.text
    # Suppression, a newly acquired skill and re-entering are not gains.
    ok = ok and _receive_stats(game, two + _learned(401, 11, true, 0) + _learned(430, 10))
    ok = ok and _receive_stats(game, two + _learned(401, 11) + _learned(430, 9))
    ok = ok and game.lines.size() == n + 2
    for i in 5:
        game.feedback("Hit", false)
    ok = ok and gain.visible and "Dodge" in gain.text
    game.chat()
    var history := game.find_child("History", true, false) as RichTextLabel
    ok = ok and "Dodge" in history.text
    game.begin(s)
    ok = ok and game.lines.size() == n and not gain.visible
    main.free()
    return ok

func test_ability_book_shows_current_attack_and_unlearned_proficiency() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": State.SELF, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    var game = main.game
    game.begin(s)
    var ok := _receive_stats(game, [{"stat_id": 8, "value": 3}] + _learned(401, 11)
        + _learned(421, 10) + _learned(430, 10))
    game.book()
    var attack := game.find_child("AttackSkills", true, false) as Label
    ok = ok and attack != null and "Punch 10%" in attack.text and "Brawling unlearned" in attack.text
    var practice := game.find_child("PracticeCount", true, false) as Label
    ok = ok and practice != null and "75 swings" in practice.text and "15" not in practice.text
    ok = ok and _receive_stats(game, _practice(450, 25))
    ok = ok and "25 / 75" in practice.text
    for label in game.menu.body.find_children("*", "Label", true, false):
        ok = ok and not "Level " in label.text
    var item := {"item": 33, "proto": 1, "qty": 1, "hits": 200,
        "location": State.DIRECT, "container": 0, "slot": "hand"}
    ok = ok and s.apply(211, {"items": [item]})
    game.receive(211, {"items": [item]})
    await Engine.get_main_loop().process_frame
    attack = game.find_child("AttackSkills", true, false)
    ok = ok and "Slash 10%" in attack.text and "Mace unlearned" in attack.text
    practice = game.find_child("PracticeCount", true, false)
    ok = ok and "Brawling" in practice.text and "25 / 75" in practice.text
    ok = ok and _receive_stats(game, _practice(452, 1))
    ok = ok and "1 / 75" in practice.text and "Brawling" not in practice.text
    main.free()
    return ok

func test_base_hp_gain_excludes_healing_and_temporary_hp() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": State.SELF, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    var game = main.game
    game.begin(s)
    var n: int = game.lines.size()
    var ok := _receive_stats(game, [{"stat_id": 1, "value": 15, "max": 20, "curmax": 20}])
    ok = ok and _receive_stats(game, [{"stat_id": 1, "value": 20, "max": 20, "curmax": 25}])
    ok = ok and game.lines.size() == n
    var p := {"entity": State.SELF, "stat_id": 1, "value": 21, "max": 21, "curmax": 21}
    ok = ok and s.apply(207, p)
    game.receive(207, p)
    game.receive(207, p)
    ok = ok and game.lines.size() == n + 1 and "Base HP" in game.lines.back()
    main.free()
    return ok

func test_trainer_explains_unarmed_lesson_and_updates_after_learning() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": State.SELF, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    s.create({"entity": 5, "kind": State.NPC, "pos": Vector3i.ONE, "proto": 2007})
    s.shop({"vendor": 5, "listings": [{"listing": 33218, "qty": 1, "price": 0}]})
    main.game.begin(s)
    main.game.market(5)
    var offer := main.find_child("Price33218", true, false) as Label
    var learn := main.find_child("Buy33218", true, false) as Button
    var ok := offer != null and not learn.disabled and "Tier 2" in offer.text and "Unarmed" in offer.text
    ok = ok and _receive_stats(main.game, [{"stat_id": 8, "value": 1}] + _learned(450, 15))
    ok = ok and "Learned 15%" in offer.text and learn.disabled
    main.free()
    return ok

func test_chat_keeps_focus_without_movement_or_local_echo() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := Main.instantiate()
    tree.root.add_child(main)
    var ok := await _exercise(tree, main)
    main.free()
    Input.action_release("move_forward")
    return ok

func _exercise(tree: SceneTree, main: Node) -> bool:
    var game = main.get("game")
    if not game:
        return false
    var input := []
    var sample := []
    main.player.sampled.connect(func(p): sample.append(p))
    game.request.connect(func(code, data): input.append([code, data]))
    var state := State.new()
    var air := PackedByteArray()
    air.resize(4096)
    state.terrain.chunks[Vector2i(0, -1)] = air
    state.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    state.create({"entity": 6, "kind": 3, "pos": Vector3i(0, 0, -2000), "proto": 2022})
    state.shop({"vendor": 6, "listings": [{"listing": 2201, "price": 200, "qty": 20}]})
    main.player.enter(state.terrain, Vector3.ZERO, 0, 0.0, true)
    game.begin(state)
    Input.action_press("move_forward")
    for tick in 3:
        await tree.physics_frame
    main.player.prediction._next_sample = 0
    game.chat()
    for tick in 3:
        await tree.physics_frame
    var at: Vector3 = main.player.prediction.feet
    for tick in 3:
        await tree.physics_frame
    if main.player.captured or at != main.player.prediction.feet or sample.back().held_dirs != 0:
        return false
    Input.action_release("move_forward")
    var n: int = game.lines.size()
    game.submit("Walk [url] west")
    if input != [[117, {"channel": 1, "text": "Walk [url] west"}]] or n != game.lines.size():
        return false
    game.receive(209, {"channel": 1, "from": 1, "text": "Walk [url] west"})
    if game.lines.size() != n + 1 or not game.lines.back().contains("[url]"):
        return false
    game.interact(6)
    var buy: Button = game.find_child("Buy2201", true, false)
    if not buy:
        return false
    buy.pressed.emit()
    if input.back() != [114, {"vendor": 6, "listing": 2201, "qty": 1}] or state.inventory.size():
        return false
    game.feedback("Denied")
    game.end()
    return not game.visible and not game.menu.visible and game.lines.is_empty()

func test_live_pack_abilities_and_context_actions_use_wire_ids() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var ok := _pack(main.game)
    main.free()
    return ok

func _pack(game: Node) -> bool:
    if not game.has_method("pack"):
        return false
    var state := State.new()
    var input := []
    game.request.connect(func(code, data): input.append([code, data]))
    state.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    state.create({"entity": 6, "kind": 2, "pos": Vector3i(0, 0, -1800), "proto": 1007})
    state.apply(211, {"items": [{"item": 77, "proto": 1, "qty": 1, "hits": 200,
        "location": 0, "container": 0, "slot": "hand"}]})
    state.abilities.spells[32] = {"value": 10, "curmax": 99}
    state.abilities.skills[452] = {"value": 20, "curmax": 0}
    game.begin(state)
    game.pack()
    game.find_child("Item77", true, false).pressed.emit()
    game.find_child("UseItem", true, false).pressed.emit()
    if input.back() != [105, {"kind": 1, "id": 77}] or state.inventory[77].slot != "hand":
        return false
    game.book()
    if not game.find_child("Skill452", true, false).disabled:
        return false
    game.find_child("Spell32", true, false).pressed.emit()
    if input.back() != [104, {"spell": 32, "target": 0}]:
        return false
    game.interact(6)
    return input.back() == [103, {"target": 6}]

func test_private_services_use_visible_contacts_and_vault_view() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var ok := _bank(main.game)
    main.free()
    return ok

func _bank(game: Node) -> bool:
    var s := State.new()
    var input := []
    game.request.connect(func(code, data): input.append([code, data]))
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    s.create({"entity": 20, "kind": 3, "pos": Vector3i.ZERO, "proto": 2011})
    game.begin(s)
    game.interact(20)
    var check := game.find_child("Balance", true, false) as Button
    if check == null:
        return false
    check.pressed.emit()
    if input.back() != [117, {"channel": 0, "text": "/bank 20 balance"}]:
        return false
    game.find_child("Vault", true, false).pressed.emit()
    if input.back() != [117, {"channel": 0, "text": "/vault 20 list"}]:
        return false
    var item := {"item": 77, "proto": 1, "qty": 1, "hits": 200,
        "location": 3, "container": 0, "slot": "vault"}
    s.apply(211, {"items": [item]})
    game.receive(211, {"items": [item]})
    game.receive(209, {"from": 1, "text": "Vault items 1", "channel": 0})
    var take := game.find_child("Retrieve77", true, false) as Button
    if take == null:
        return false
    take.pressed.emit()
    return input.back() == [117, {"channel": 0, "text": "/vault 20 retrieve 77"}]

func test_trade_ui_replaces_the_revision_and_keeps_previews_out_of_the_pack() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var ok := _trade(main.game)
    main.free()
    return ok

func _trade(game: Node) -> bool:
    var s := State.new()
    var input := []
    game.request.connect(func(code, data): input.append([code, data]))
    for id in [1, 2]:
        s.create({"entity": id, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    s.apply(211, {"items": [{"item": 3, "proto": 2, "qty": 9, "hits": 0,
        "location": 2, "container": 0, "slot": "pack"}]})
    game.begin(s)
    game.interact(2)
    if not game.find_child("Offer", true, false):
        return false
    game.find_child("Offer", true, false).pressed.emit()
    game.find_child("SendOffer", true, false).pressed.emit()
    if input.back() != [110, {"target": 2, "items": []}]:
        return false
    var terms := {"with": 2, "state": 1, "items": [{"item": 3, "qty": 9}]}
    s.apply(212, terms)
    game.receive(212, terms)
    if not game.find_child("Accept", true, false).disabled:
        return false
    terms.state = 0
    s.apply(212, terms)
    game.receive(212, terms)
    game.find_child("Accept", true, false).pressed.emit()
    if input.back() != [112, {}]:
        return false
    s.apply(213, {"ok": 1})
    game.receive(213, {"ok": 1})
    return not game.menu.visible and not s.trade and s.tree(0).is_empty()

func test_rest_key_and_pack_share_the_confirmed_server_state() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    s.apply(207, {"entity": 1, "stat_id": 3, "value": 50, "max": 200, "curmax": 75})
    var game = main.game
    var sent := []
    game.request.connect(func(code, data): sent.append([code, data]))
    game.begin(s)
    var key := InputEventKey.new()
    key.physical_keycode = KEY_V
    key.pressed = true
    var ok: bool = game.handle_input(key) and sent == [[115, {"state": 1}]] and s.stat(5) == 0
    game.pack()
    var button := game.find_child("Rest", true, false) as Button
    var note := game.find_child("RestHelp", true, false) as Label
    ok = ok and note != null and "75" in note.text and "Rest" in button.text
    var update := {"entity": 1, "stat_id": 5, "value": 1}
    s.apply(207, update)
    game.receive(207, update)
    ok = ok and "Stand" in button.text
    button.pressed.emit()
    ok = ok and sent == [[115, {"state": 1}], [115, {"state": 0}]]
    main.free()
    return ok

func test_map_offers_the_shrine_in_saltwind_and_tracks_the_actual_rest_area() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    var game = main.game
    game.begin(s)
    game.navigation.open()
    var shrine := game.find_child("TrackShrine", true, false) as Button
    var ok := shrine != null
    if shrine:
        shrine.pressed.emit()
        var goal: Vector2 = game.navigation.destination
        ok = ok and "Shrine" in game.navigation.waypoint and not game.busy()
        ok = ok and game.navigation.atlas.rest_multiplier(goal) == 3
    s.entities[1].pos = Vector3i(512000, 0, 0)
    game.navigation.open()
    ok = ok and game.find_child("TrackShrine", true, false) == null
    main.free()
    return ok

func test_map_directions_use_the_current_district_and_clear_on_leave() -> bool:
    if not InputMap.has_action("map"):
        return false
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    var game = main.game
    game.begin(s)
    var event := InputEventAction.new()
    event.action = "map"
    event.pressed = true
    var ok: bool = game.handle_input(event) and game.busy()
    var exit := game.find_child("GateWesternVaults", true, false) as Button
    ok = ok and exit != null and not game.find_child("GateSaltwind", true, false)
    if exit:
        exit.pressed.emit()
        game.update(main.player.eyes, true)
        ok = ok and not game.busy() and game.find_child("Compass", true, false).text.contains("Western Vaults")
    game.end()
    s.entities[1].pos = Vector3i(512000, 0, 0)
    game.begin(s)
    game.update(main.player.eyes, true)
    ok = ok and not game.find_child("Compass", true, false).text.contains("Western Vaults")
    game.handle_input(event)
    ok = ok and game.find_child("GateSaltwind", true, false) != null
    main.free()
    return ok

func test_context_respects_two_meter_pickup_and_node_inside_three() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    s.create({"entity": 2, "kind": State.DROP, "pos": Vector3i(0, 0, -2001), "proto": 3})
    s.create({"entity": 3, "kind": State.NODE, "pos": Vector3i(0, 0, -3000), "proto": 1})
    var sent := []
    main.game.request.connect(func(code, data): sent.append([code, data]))
    main.game.begin(s)
    main.game.interact(2)
    main.game.interact(3)
    var ok := sent.is_empty()
    s.entities[2].pos.z = -2000
    s.entities[3].pos.z = -2999
    main.game.interact(2)
    main.game.interact(3)
    main.free()
    return ok and sent == [[106, {"entity": 2, "item": 2}], [105, {"kind": 2, "id": 3}]]

func test_forget_potion_needs_confirmation_and_invalidates_with_the_item() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    s.apply(211, {"items": [{"item": 3, "proto": 7002, "qty": 1, "hits": 0,
        "location": 0, "container": 0, "slot": "pack"}]})
    var sent := []
    main.game.request.connect(func(code, data): sent.append([code, data]))
    main.game.begin(s)
    main.game.adventurer.item(3)
    main.game.find_child("UseItem", true, false).pressed.emit()
    var confirm := main.game.find_child("ConfirmForget", true, false) as Button
    var ok := sent.is_empty() and confirm != null
    if ok:
        s.apply(206, {"entity": 3})
        confirm.pressed.emit()
        ok = sent.is_empty()
    main.free()
    return ok

func test_unrelated_updates_keep_keyboard_focus_inside_the_pack() -> bool:
    var main := Main.instantiate()
    var tree := Engine.get_main_loop() as SceneTree
    tree.root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    s.create({"entity": 2, "kind": 2, "pos": Vector3i.ONE, "proto": 1027})
    s.apply(211, {"items": [{"item": 3, "proto": 2, "qty": 500, "hits": 0,
        "location": 0, "container": 0, "slot": "pack"}]})
    main.game.begin(s)
    main.game.pack()
    var details := main.game.find_child("Item3", true, false) as Button
    details.grab_focus()
    for event in [[206, {"entity": 2}], [207, {"entity": 1, "stat_id": 3, "value": 32}]]:
        s.apply(event[0], event[1])
        main.game.receive(event[0], event[1])
    await tree.process_frame
    await tree.process_frame
    var ok := is_instance_valid(details) and details.has_focus()
    s.apply(206, {"entity": 3})
    main.game.receive(206, {"entity": 3})
    await tree.process_frame
    await tree.process_frame
    ok = ok and not main.game.find_child("Item3", true, false)
    main.free()
    return ok

func test_losing_focus_while_typing_keeps_chat_and_stops_movement_until_release() -> bool:
    var main := Main.instantiate()
    var tree := Engine.get_main_loop() as SceneTree
    tree.root.add_child(main)
    main._start(true)
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    main.game.begin(s)
    main.game.chat()
    var edit := main.game.find_child("ChatText", true, false) as LineEdit
    tree.root.propagate_notification(Node.NOTIFICATION_APPLICATION_FOCUS_OUT)
    tree.root.propagate_notification(Node.NOTIFICATION_APPLICATION_FOCUS_IN)
    var ok: bool = not main.hud.resume.visible and edit.has_focus()
    Input.action_press("move_forward")
    main.game.close()
    await tree.physics_frame
    var before: Vector3 = main.player.position
    for i in 3:
        await tree.physics_frame
    ok = ok and main.player.position == before
    Input.action_release("move_forward")
    await tree.physics_frame
    Input.action_press("move_forward")
    for i in 3:
        await tree.physics_frame
    Input.action_release("move_forward")
    ok = ok and main.player.position.z < before.z
    main.free()
    return ok

func test_chat_history_scrolls_full_plain_messages_without_covering_the_shop() -> bool:
    var main := Main.instantiate()
    var tree := Engine.get_main_loop() as SceneTree
    tree.root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    main.game.begin(s)
    main.game.pack()
    main.game.feedback("Service unavailable.")
    var text := "[b]" + "W".repeat(505) + "[/b]"
    for i in 12:
        main.game.receive(209, {"channel": 1, "from": 2, "text": text})
    var ok: bool = main.game.menu.feedback.text == "Service unavailable."
    main.game.close()
    main.game.chat()
    for i in 4:
        await tree.process_frame
    var history := main.game.find_child("History", true, false) as RichTextLabel
    ok = ok and history != null and history.visible and not history.bbcode_enabled
    if history:
        ok = ok and history.get_parsed_text().ends_with(text) and history.get_content_height() > history.size.y
        main.game.close()
        await tree.process_frame
        await tree.process_frame
        var toast := main.game.find_child("Messages", true, false) as Label
        ok = ok and toast != null and toast.visible and toast.get_visible_line_count() == 3
        main.game.end()
        ok = ok and history.get_parsed_text().is_empty()
    main.free()
    return ok

func test_shop_totals_follow_the_lot_selector_and_confirmed_pack_only() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    s.create({"entity": 6, "kind": 3, "pos": Vector3i(0, 0, -2000), "proto": 2022})
    s.shop({"vendor": 6, "listings": [{"listing": 2201, "price": 200, "qty": 20}]})
    main.game.begin(s)
    main.game.interact(6)
    var qty := main.game.find_child("Lots2201", true, false) as SpinBox
    var price := main.game.find_child("Price2201", true, false) as Label
    var ok := qty != null and price != null
    if ok:
        qty.value = 2
        main.game.find_child("Buy2201", true, false).pressed.emit()
        ok = price.text.contains("40 for 400 coins") and price.text.contains("0 in pack")
        var data := {"items": [{"item": 77, "proto": 2201, "qty": 40, "hits": 0,
            "location": 0, "container": 0, "slot": "pack"}]}
        s.apply(211, data)
        main.game.receive(211, data)
        ok = ok and price.text.contains("40 in pack") and qty.value == 2
    main.free()
    return ok

func test_pack_exposes_base_hp_growth_separately_from_modified_maximum() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    main.game.begin(s)
    main.game.pack()
    var status := main.game.find_child("PackStatus", true, false) as Label
    var ok := status != null
    for level in [20, 21]:
        var data := {"entity": 1, "stat_id": 1, "value": 15, "max": level, "curmax": level + 3}
        s.apply(207, data)
        main.game.receive(207, data)
        ok = ok and status.text.contains("Base HP %d" % level)
    main.free()
    return ok

func test_nearby_chat_and_gift_recipient_share_neutral_labels() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    for handle in [1, 23, 29]:
        s.create({"entity": handle, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    main.game.begin(s)
    main.game.nearby()
    var labels := PackedStringArray()
    for handle in [23, 29]:
        var row: Node = main.game.find_child("Near%d" % handle, true, false).get_parent()
        var title: String = row.get_child(0).text.get_slice("    ·", 0)
        labels.append(title)
        main.game.receive(209, {"from": handle, "text": "Good day", "channel": 1})
    var ok: bool = labels[0] != labels[1] and main.game.lines.back().contains(labels[1])
    main.game.interact(29)
    main.game.find_child("Give", true, false).pressed.emit()
    ok = ok and main.game.menu.header.get_child(1).text.contains(labels[1])
    s.apply(207, {"entity": 29, "stat_id": 14, "value": 16})
    main.game.receive(209, {"from": 29, "text": "Welcome", "channel": 1})
    ok = ok and main.game.lines.back().contains("Stranger")
    main.free()
    return ok

func test_passive_skills_and_legacy_spells_cannot_be_activated_or_pinned() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    for id in [405, 452]:
        s.abilities.skills[id] = {"value": 20, "curmax": 99}
    for id in [32, 88, 139, 170, 171, 172, 173, 174]:
        s.abilities.spells[id] = {"value": 50, "curmax": 99}
    main.game.begin(s)
    main.game.book()
    var ok: bool = main.game.find_child("Skill452", true, false).disabled
    for id in [88, 139, 170, 171, 172, 173, 174]:
        var button := main.game.find_child("Spell%d" % id, true, false) as Button
        ok = ok and button.disabled and button.text != "Cast"
    var all_pins: Array = main.game.find_children("*", "Button", true, false).filter(func(b): return b.text == "Pin")
    ok = ok and all_pins.size() == 2
    var requests := []
    main.game.request.connect(func(code, data): requests.append([code, data]))
    main.game.find_child("Skill405", true, false).pressed.emit()
    ok = ok and requests == [[105, {"kind": 0, "id": 405}]]
    main.free()
    return ok

func test_prism_helpers_join_without_sending_the_leaders_gear_handle() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    for id in [80, 145, 146]:
        s.abilities.spells[id] = {"value": 60, "curmax": 99}
    for proto in [1, 2201]:
        s.apply(211, {"items": [{"item": proto + 20, "proto": proto, "qty": 1, "hits": 100,
            "location": 0, "container": 0, "slot": "pack"}]})
    var sent := []
    main.game.request.connect(func(code, data): sent.append([code, data]))
    main.game.begin(s)
    var ok := true
    for id in [145, 146]:
        main.game.book()
        var join := main.game.find_child("Join%d" % id, true, false) as Button
        if not join or main.game.find_child("Join80", true, false):
            ok = false
            break
        join.pressed.emit()
        main.game.book()
        main.game.find_child("Spell%d" % id, true, false).pressed.emit()
        var gear := main.game.find_child("Gear21", true, false) as Button
        if not gear or main.game.find_child("Gear2221", true, false):
            ok = false
            break
        gear.pressed.emit()
        ok = ok and sent == [[104, {"spell": id, "target": 0}], [104, {"spell": id, "target": 21}]]
        sent.clear()
    main.free()
    return ok

func test_pack_limits_actions_to_food_gear_and_valid_wand_targets() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    s.create({"entity": 6, "kind": State.HOSTILE, "pos": Vector3i.ONE, "proto": 1027})
    s.create({"entity": 7, "kind": State.PLAYER, "pos": Vector3i.ONE, "proto": 0})
    var sent := []
    main.game.request.connect(func(code, data): sent.append([code, data]))
    main.game.begin(s)
    s.focus(6)
    var ok := true
    for proto in [1, 2, 4, 1022, 2201, 3060, 3101, 3103, 4001, 4101, 4201, 4202, 4205,
            4207, 4209, 4211, 4213, 4214, 4215]:
        s.apply(211, {"items": [{"item": proto + 10, "proto": proto, "qty": 1, "hits": 3,
            "location": 0, "container": 0, "slot": "pack"}]})
        main.game.adventurer.item(proto + 10)
        var use := main.game.find_child("UseItem", true, false) as Button
        var apply := main.game.find_child("ApplyWand", true, false) as Button
        ok = ok and (use != null) == (proto in [1, 1022, 2201, 3060, 4001, 4101, 4207, 4211, 4215])
        ok = ok and (apply != null) == (proto in [4201, 4205, 4213, 4214])
        ok = ok and (main.game.find_child("Inspect", true, false) != null) == (proto == 1)
        if use and proto == 1022:
            use.pressed.emit()
        if apply and proto == 4205:
            apply.pressed.emit()
    s.focus(7)
    main.game.adventurer.item(4217)
    var heal := main.game.find_child("ApplyWand", true, false) as Button
    if heal:
        heal.pressed.emit()
        s.apply(206, {"entity": 7})
        heal.pressed.emit()
    main.free()
    return ok and sent == [[116, {"item": 1032}], [117, {"channel": 0, "text": "/apply 4215 6"}],
        [117, {"channel": 0, "text": "/apply 4217 7"}]]

func test_book_distinguishes_self_other_player_combatant_and_corpse() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    for kind in [State.PLAYER, State.HOSTILE, State.REMAINS, State.CARCASS]:
        s.create({"entity": kind + 10, "kind": kind, "pos": Vector3i.ONE, "proto": 0})
    s.create({"entity": 1, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    for id in [1, 2, 32, 49, 148]:
        s.abilities.spells[id] = {"value": 20, "curmax": 99}
    main.game.begin(s)
    var sent := []
    main.game.request.connect(func(code, data): sent.append([code, data]))
    var ok := true
    for target in [0, 11, 12, 15, 16]:
        s.focus(target)
        main.game.book()
        for id in [1, 2, 32, 49, 148]:
            var cast := main.game.find_child("Spell%d" % id, true, false) as Button
            var enabled: bool = id in [2, 32] or (id == 1 and target in [11, 12]) or (
                id == 49 and target == 15) or (id == 148 and target == 11)
            ok = ok and cast != null and cast.disabled != enabled
        if ok and target == 12:
            main.game.find_child("Spell1", true, false).pressed.emit()
    main.free()
    return ok and sent == [[104, {"spell": 1, "target": 12}]]

func test_pinned_action_on_hud_tracks_cast_target_and_replaced_ability_list() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    s.create({"entity": 9, "kind": State.HOSTILE, "pos": Vector3i.ONE, "proto": 1030})
    s.abilities.spells[1] = {"value": 55, "curmax": 99}
    var sent := []
    main.game.request.connect(func(code, data): sent.append([code, data]))
    main.game.begin(s)
    main.game.book()
    var pin := main.game.find_child("PinSpell1", true, false) as Button
    var ok := pin != null
    if pin:
        pin.pressed.emit()
        main.game.close()
        main.game.update(main.player.eyes, false)
        var compass := main.game.find_child("Compass", true, false) as Label
        ok = compass.text.contains("Lightning Bolt")
        main.game.adventurer.quick(0)
        main.game.adventurer.quick(9)
        ok = ok and sent == [[104, {"spell": 1, "target": 9}]]
        var clear := {"entity": 1, "stats": [{"stat_id": 8, "value": 0}]}
        s.apply(208, clear)
        main.game.receive(208, clear)
        main.game.update(main.player.eyes, false)
        main.game.adventurer.quick(9)
        ok = ok and not compass.text.contains("Lightning Bolt") and sent.size() == 1 and main.game.busy()
    main.free()
    return ok

func test_refitting_a_small_book_and_long_private_reply_keeps_controls_visible() -> bool:
    var main := Main.instantiate()
    var tree := Engine.get_main_loop() as SceneTree
    tree.root.add_child(main)
    var s := State.new()
    s.create({"entity": 1, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    for id in [1, 2, 32, 49, 145, 146, 148]:
        s.abilities.spells[id] = {"value": 20, "curmax": 99}
    main.game.begin(s)
    main.game.set_anchors_preset(Control.PRESET_TOP_LEFT)
    main.game.size = Vector2(960, 540)
    var menu = main.game.menu
    main.game.book()
    for i in 5:
        await tree.process_frame
    main.game.find_child("PinSpell1", true, false).pressed.emit()
    for i in 5:
        await tree.process_frame
    var ok: bool = menu.get_global_rect().encloses(menu.card.get_global_rect()) and (
        menu.card.get_global_rect().encloses(menu.footer.get_global_rect()))
    var message := "W".repeat(512)
    main.game.receive(209, {"from": 1, "channel": 0, "text": message})
    for i in 5:
        await tree.process_frame
    ok = ok and menu.scroll.size.y >= 120 and menu.get_global_rect().encloses(menu.card.get_global_rect())
    ok = ok and main.game.lines.back().ends_with(message)
    main.free()
    return ok
