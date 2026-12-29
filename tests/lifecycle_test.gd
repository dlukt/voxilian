extends RefCounted

const State := preload("res://world/state.gd")
const Action := preload("res://world/actions.gd")

func world() -> State:
    var s := State.new()
    for handle in [1, 2]:
        s.create({"entity": handle, "kind": 1, "proto": 0, "pos": Vector3i.ZERO})
    return s

func stack(id: int, proto: int, location := 0, parent := 0) -> Dictionary:
    return {"item": id, "proto": proto, "location": location, "container": parent,
        "hits": 1, "qty": 1, "slot": "pack"}

func test_nested_inventory_does_not_leak_trade_or_vault_items() -> bool:
    var s := world()
    if not s.apply(211, {"items": [stack(3, 3101), stack(4, 3102, 1, 3), stack(5, 1, 1, 4),
            stack(6, 2, 2), stack(7, 2, 3), stack(8, 3)]}):
        return false
    return (s.tree(0) == [3, 4, 5, 8] and s.tree(2) == [6] and s.tree(3) == [7]
        and s.count(2) == 0 and not Action.put(s, 3, 4) and not Action.put(s, 6, 3)
        and Action.put(s, 8, 4) == [108, {"item": 8, "container": 4}]
        and Action.take(s, 5) == [106, {"entity": 4, "item": 5}]
        and Action.use(s, 8) == [116, {"item": 8}] and not Action.use(s, 7))

func test_drop_corpse_and_new_pickup_handle() -> bool:
    var s := world()
    s.apply(211, {"items": [stack(5, 1)]})
    if not s.apply(206, {"entity": 5}):
        return false
    s.create({"entity": 6, "kind": 4, "proto": 1, "pos": Vector3i.ZERO})
    s.create({"entity": 7, "kind": 6, "proto": 0, "pos": Vector3i.ZERO})
    if Action.take(s, 6) != [106, {"entity": 6, "item": 6}] or not Action.take(s, 7).is_empty():
        return false
    return (s.apply(206, {"entity": 6}) and s.apply(211, {"items": [stack(8, 1)]})
        and s.tree(0) == [8] and s.entities.has(7) and Action.take(s, 6).is_empty())

func test_appearance_changes_only_affect_the_view() -> bool:
    var s := world()
    s.apply(208, {"entity": 2, "stats": [{"stat_id": 14, "value": 128},
        {"stat_id": 15, "value": 1007}, {"stat_id": 16, "value": 2}]})
    if s.appearance(2) != {"kind": 2, "proto": 1007, "flags": 128} or s.entities[2].kind != 1:
        return false
    s.apply(207, {"entity": 2, "stat_id": 16, "value": 0})
    return s.appearance(2).kind == 1

func test_respawn_only_acknowledges_after_victim_relocation() -> bool:
    var s := world()
    if not s.apply(214, {"victim": 2}) or s.dead:
        return false
    s.focus(2)
    if not s.apply(214, {"victim": 1}) or not s.dead or s.target:
        return false
    var dest := Vector3i(512000, 0, 0)
    return (s.apply(215, {"pos": dest}) and not s.dead and s.entities[1].pos == dest
        and s.terrain.center == Vector2i(16, 0) and not s.apply(215, {"pos": dest}))

func test_trade_is_read_only_until_replaced_or_committed() -> bool:
    var s := world()
    s.apply(211, {"items": [stack(3, 1), stack(4, 3101, 2), stack(5, 3, 2, 4)]})
    if not s.apply(212, {"with": 2, "state": 1, "items": [{"item": 3, "qty": 1}, {"item": 4, "qty": 1}]}):
        return false
    if not s.trade.mine or s.trade.theirs or s.trade.give != [3] or s.trade.receive != [4]:
        return false
    if Action.offer(s, 2, [4]) or Action.offer(s, 2, [3, 3]):
        return false
    if Action.offer(s, 2, []) != [111, {"items": []}]:
        return false
    s.apply(206, {"entity": 5})
    s.apply(206, {"entity": 4})
    s.apply(212, {"with": 2, "state": 0, "items": [{"item": 3, "qty": 1}]})
    if s.trade.mine or s.trade.theirs or s.trade.receive:
        return false
    return (s.apply(213, {"ok": 0}) and not s.trade and s.direct(3)
        and Action.offer(s, 2, [3]) == [110, {"target": 2, "items": [3]}])

func test_vault_items_cannot_be_gifted_or_inspected_as_owned() -> bool:
    var s := world()
    s.apply(211, {"items": [stack(3, 1), stack(4, 1, 3), stack(5, 1, 2)]})
    return (Action.give(s, 2, 3, 1) == [109, {"target": 2, "item": 3, "qty": 1}]
        and Action.give(s, 2, 4, 1).is_empty() and Action.give(s, 2, 5, 1).is_empty()
        and Action.give(s, 1, 3, 1).is_empty() and Action.give(s, 2, 3, 2).is_empty())
