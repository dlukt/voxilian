extends RefCounted

const State := preload("res://world/state.gd")
const Catalog := preload("res://world/catalog.gd")
const CHANNELS := {1: "Say", 2: "Yell", 6: "Emote", 4: "Group"}
const REACH := 3.0
const SIGHT := 96.0

static func say(channel: int, text: String) -> Array:
    var trimmed := text.strip_edges()
    if (not CHANNELS.has(channel) or trimmed.is_empty() or trimmed.begins_with("/")
            or text.to_utf8_buffer().size() > 512):
        return []
    for index in text.length():
        var code := text.unicode_at(index)
        if code < 32 or (code >= 127 and code < 160):
            return []
    if channel == 4:
        return [118, {"text": text}]
    return [117, {"channel": channel, "text": text}]

static func service(command: String) -> Array:
    return [117, {"channel": 0, "text": command}]

static func buy(state: State, vendor: int, listing: int, lots: int) -> Array:
    if lots <= 0 or not state.entities.has(vendor):
        return []
    for offer in state.shops.get(vendor, []):
        if offer.listing == listing and lots * offer.qty <= 65535:
            return [114, {"vendor": vendor, "listing": listing, "qty": lots}]
    return []

static func distance(state: State, handle: int) -> float:
    if not state.entities.has(handle):
        return INF
    return Vector3(state.entities[handle].pos).distance_to(Vector3(state.entities[State.SELF].pos)) / 1000.0

static func weapon(state: State) -> Dictionary:
    for item in state.inventory.values():
        if item.location == State.DIRECT and item.slot == "hand":
            return Catalog.ITEMS.get(item.proto, {})
    return {}

static func reach(state: State, handle: int) -> float:
    match state.entities[handle].kind:
        State.DROP, State.PLAYER: return 2.0
        State.HOSTILE:
            var gear := weapon(state)
            # The thrust family reaches 3 m. Explicit range is capped at 96 m.
            return mini(96, gear.get("range", 3 if gear.get("family") == 1 else 2))
    return REACH

static func in_range(state: State, handle: int) -> bool:
    if not state.entities.has(handle):
        return false
    var d := distance(state, handle)
    # Node melding is strictly inside the circle. Other contacts include its edge.
    return d < REACH if state.entities[handle].kind == State.NODE else d <= reach(state, handle)

static func pick(state: State, origin: Vector3, direction: Vector3) -> int:
    var closest := SIGHT
    var focus := 0
    for handle in state.entities:
        if handle == State.SELF or state.stat(14, handle) & 1:
            continue
        var item := state.entities[handle]
        var base := Vector3(item.pos) / 1000.0
        var look := state.appearance(handle)
        var size := Vector3(0.94, Catalog.height(look.kind, look.proto), 0.94)
        var box := AABB(base - Vector3(size.x, 0, size.z) * 0.5, size)
        if box.has_point(origin):
            continue
        var at: Variant = box.intersects_ray(origin, direction)
        if at == null:
            continue
        var meters := origin.distance_to(at)
        # A creature's drops and its remains can have identical bounds.
        if meters < closest or (meters == closest and focus and look.kind == State.DROP
                and state.entities[focus].kind == State.CARCASS):
            closest = meters
            focus = handle
    if focus:
        for i in range(1, ceili(closest * 8.0)):
            if state.terrain.block_at(origin + direction * (i * 0.125)) != 0:
                return 0
    return focus

static func take(state: State, handle: int) -> Array:
    if state.entities.get(handle, {}).get("kind") == State.DROP:
        return [106, {"entity": handle, "item": handle}]
    var row: Dictionary = state.inventory.get(handle, {})
    if row.get("location") == State.CONTAINED and handle in state.tree(State.DIRECT):
        return [106, {"entity": row.container, "item": handle}]
    return []

static func put(state: State, item: int, container: int) -> Array:
    if not state.direct(item) or container not in state.tree(State.DIRECT):
        return []
    var dest := state.inventory[container]
    if Catalog.ITEMS.get(dest.proto, {}).get("kind") != "container":
        return []
    var check := container
    for i in 16:
        if check == item:
            return []
        if state.direct(check):
            return [108, {"item": item, "container": container}]
        check = state.inventory[check].container
    return []

static func spell_target(state: State, data: Dictionary, target: int) -> bool:
    if not data:
        return false
    if not target:
        match data.target:
            "combatant", "corpse": return false
            "equipment": return data.effect in ["bond", "blood_inheritance"]
            "player":
                return not data.get("harmful", false) and data.get("effect") not in [
                    "breath_of_life", "mystic_touch", "relay"]
        return true
    if data.target == "equipment":
        return state.direct(target) and Catalog.gear(state.inventory[target])
    if target == State.SELF or not state.entities.has(target) or state.stat(14, target) & 1:
        return false
    var kind: int = state.entities[target].kind
    match data.target:
        "player": return kind == State.PLAYER
        "combatant": return kind in [State.PLAYER, State.HOSTILE]
        "corpse": return kind == State.REMAINS
    return false

static func use(state: State, item: int) -> Array:
    if not state.direct(item):
        return []
    var it := state.inventory[item]
    var info: Dictionary = Catalog.ITEMS.get(it.proto, {})
    if info.get("nutrition", 0):
        return [116, {"item": item}]
    if (info.has("slot") or info.get("kind") == "potion" or it.proto == 3060
            or (it.proto >= 4101 and it.proto <= 4110)
            or (it.get("hits", 0) > 0 and spell_target(state, Catalog.wand(it.proto), 0))):
        return [105, {"kind": 1, "id": item}]
    return []

static func attack(state: State, target: int) -> Array:
    if target == State.SELF or state.entities.get(target, {}).get("kind") not in [State.PLAYER, State.HOSTILE]:
        return []
    return [103, {"target": target}]

static func ability(state: State, skill: bool, id: int, target := 0) -> Array:
    var learned := state.abilities.skills if skill else state.abilities.spells
    if not learned.has(id) or not learned[id].curmax or not Catalog.activatable(skill, id):
        return []
    if skill:
        return [105, {"kind": 0, "id": id}]
    if not spell_target(state, Catalog.SPELLS[id], target):
        return []
    return [104, {"spell": id, "target": target}]

static func peer(state: State, handle: int) -> bool:
    return handle != State.SELF and state.entities.get(handle, {}).get("kind") == State.PLAYER

static func give(state: State, target: int, id: int, qty: int) -> Array:
    if not peer(state, target) or not state.direct(id) or qty < 1 or qty > state.inventory[id].qty:
        return []
    return [109, {"target": target, "item": id, "qty": qty}]

static func offer(state: State, target: int, items: Array) -> Array:
    if not peer(state, target) or items.size() > 32:
        return []
    for id in items:
        if not state.direct(id) or items.count(id) != 1:
            return []
    if state.trade:
        return [111, {"items": items}] if state.trade.peer == target else []
    return [110, {"target": target, "items": items}]
