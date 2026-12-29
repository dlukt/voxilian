extends RefCounted

const State := preload("res://world/state.gd")
const Action := preload("res://world/actions.gd")

func test_speech_preserves_text_and_never_promotes_private_commands() -> bool:
    var line := "é".repeat(256)
    return (Action.say(1, line) == [117, {"channel": 1, "text": line}]
        and Action.say(1, line + "x").is_empty() and Action.say(2, " ").is_empty()
        and Action.say(4, "meet") == [118, {"text": "meet"}]
        and Action.say(6, "waves") == [117, {"channel": 6, "text": "waves"}]
        and Action.say(1, "hello\nworld").is_empty() and Action.say(1, "/bank 2 balance").is_empty()
        and Action.say(2, " /trial 3 qor").is_empty() and Action.say(4, "/gifts on").is_empty()
        and Action.service("/bank 2 balance") == [117, {"channel": 0, "text": "/bank 2 balance"}])

func test_ray_picks_visible_entity_and_live_offer_only() -> bool:
    var state := State.new()
    var air := PackedByteArray()
    air.resize(4096)
    state.terrain.chunks[Vector2i(0, -1)] = air
    state.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    state.create({"entity": 6, "kind": 3, "pos": Vector3i(0, 0, -2000), "proto": 2022})
    state.shop({"vendor": 6, "listings": [{"listing": 2201, "price": 200, "qty": 20}]})
    var eye := Vector3(0, 1.6, -0.1)
    if Action.pick(state, eye, Vector3.FORWARD) != 6:
        return false
    var request := Action.buy(state, 6, 2201, 2)
    if request != [114, {"vendor": 6, "listing": 2201, "qty": 2}] or state.inventory.size():
        return false
    state.terrain.chunks[Vector2i(0, -1)][16 * 15 + 256 * 2] = 4
    if Action.pick(state, eye, Vector3.FORWARD) != 0:
        return false
    state.apply(206, {"entity": 6})
    return Action.buy(state, 6, 2201, 1).is_empty()

func test_player_sharing_my_spawn_does_not_cover_the_fletcher() -> bool:
    var s := State.new()
    var air := PackedByteArray()
    air.resize(4096)
    s.terrain.chunks[Vector2i(0, -1)] = air
    for id in [1, 2]:
        s.create({"entity": id, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    s.create({"entity": 3, "kind": 3, "pos": Vector3i(2000, 0, -2000), "proto": 2022})
    return Action.pick(s, Vector3(0, 1.6, 0), Vector3(1, 0, -1).normalized()) == 3

func test_aim_at_a_drop_on_a_carcass_picks_it_up_first() -> bool:
    var s := State.new()
    var air := PackedByteArray()
    air.resize(4096)
    s.terrain.chunks[Vector2i(0, -1)] = air
    s.create({"entity": 1, "kind": State.PLAYER, "pos": Vector3i.ZERO, "proto": 0})
    var spot := Vector3i(0, 0, -1900)
    s.create({"entity": 2, "kind": State.CARCASS, "pos": spot, "proto": 0})
    s.create({"entity": 3, "kind": State.DROP, "pos": spot, "proto": 3})
    var eye := Vector3(0, 1.6, -0.1)
    var ray := eye.direction_to(Vector3(0, 0.3, -1.9))
    if Action.pick(s, eye, ray) != 3:
        return false
    s.apply(206, {"entity": 3})
    return Action.pick(s, eye, ray) == 2

func test_context_uses_melee_family_and_caps_bow_reach() -> bool:
    var s := State.new()
    s.create({"entity": 1, "kind": 1, "pos": Vector3i.ZERO, "proto": 0})
    s.create({"entity": 2, "kind": 2, "pos": Vector3i(0, 0, -2500), "proto": 1027})
    s.inventory[3] = {"item": 3, "location": 0, "slot": "hand", "proto": 1}
    if Action.in_range(s, 2):
        return false
    s.inventory[3].proto = 2003
    if not Action.in_range(s, 2):
        return false
    s.inventory[3].proto = 2101
    return Action.reach(s, 2) == 96
