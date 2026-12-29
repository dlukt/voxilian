extends RefCounted

const Terrain := preload("res://world/terrain.gd")
const Abilities := preload("res://world/abilities.gd")
const DIRECT := 0
const CONTAINED := 1
const PREVIEW := 2
const VAULT := 3
const SELF := 1
const PLAYER := 1
const HOSTILE := 2
const NPC := 3
const DROP := 4
const REMAINS := 5
const CARCASS := 6
const NODE := 7
const WALL := 8
const RIFT := 9
const PRACTICE_PROFICIENCY := 17
const PRACTICE_SWINGS := 18

var terrain := Terrain.new()
var entities: Dictionary[int, Dictionary] = {}
var shops: Dictionary[int, Array] = {}
var stats: Dictionary[int, Dictionary] = {}
var pack_revision := 0
var inventory: Dictionary[int, Dictionary] = {}
var abilities := Abilities.new()
var target := 0
var dead := false
var trade := {}
var last_input := 0
var _retired: Dictionary[int, bool] = {}
var _travelers: Dictionary[int, int] = {}
var _next_traveler := 0

func apply(opcode: int, p: Dictionary) -> bool:
    match opcode:
        203: return _snapshot(p)
        204: return create(p)
        205: return _move(p)
        206: return _remove(p.entity)
        207: return _stats(p.entity, [p], false)
        208: return _stats(p.entity, p.stats, true)
        209, 210: return true
        212: return _offer(p)
        213:
            trade = {}
            return p.ok <= 1
        214:
            if p.victim == SELF:
                dead = true
                target = 0
            elif target == p.victim:
                target = 0
            return true
        215:
            if not dead:
                return false
            dead = false
            entities[SELF].pos = p.pos
            entities[SELF].speed = 0
            terrain.track(p.pos)
            return true
        211: return _inventory(p.items)
        218: return terrain.fragment(p)
        220: return shop(p)
    return false

func focus(handle: int) -> bool:
    if handle != 0 and not entities.has(handle) and not inventory.has(handle):
        return false
    target = handle
    return true

func create(entry: Dictionary) -> bool:
    var handle: int = entry.entity
    if (handle == 0 or entry.kind == 0 or _retired.has(handle)
            or entities.has(handle) or inventory.has(handle)):
        return false
    entities[handle] = entry
    if entry.kind == PLAYER and handle != SELF:
        # The server gives us a handle, never the character's name. Keep a
        # local visual identifier stable for the lifetime of this encounter.
        _travelers[handle] = _next_traveler
        _next_traveler += 1
    return true

func shop(payload: Dictionary) -> bool:
    var vendor: int = payload.vendor
    if not entities.has(vendor) or entities[vendor].kind != NPC or shops.has(vendor):
        return false
    if payload.listings.is_empty():
        return false
    shops[vendor] = payload.listings
    return true

func _move(p: Dictionary) -> bool:
    if not entities.has(p.entity):
        return false
    var entry := entities[p.entity]
    entry.pos = p.pos
    entry.angle = p.angle
    entry.speed = p.speed
    if p.entity == SELF:
        last_input = p.last_input
        terrain.track(p.pos)
    return true

func _remove(handle: int) -> bool:
    if handle == SELF or (not entities.has(handle) and not inventory.has(handle)):
        return false
    if trade and (trade.peer == handle or handle in trade.give
            or inventory.get(handle, {}).get("location") == PREVIEW):
        trade = {}
    _retired[handle] = true
    _travelers.erase(handle)
    entities.erase(handle)
    if inventory.has(handle) and inventory[handle].location in [DIRECT, CONTAINED]:
        pack_revision += 1
    inventory.erase(handle)
    stats.erase(handle)
    shops.erase(handle)
    if target == handle:
        target = 0
    return true

func _stats(handle: int, rows: Array, group: bool) -> bool:
    if not entities.has(handle) or rows.is_empty():
        return false
    for row in rows:
        if row.stat_id >= Abilities.COUNT and row.stat_id <= Abilities.PROFICIENCY:
            return group and handle == SELF and abilities.apply(rows)
    if not stats.has(handle):
        stats[handle] = {}
    for row in rows:
        stats[handle][row.stat_id] = row
    return true

func _inventory(items: Array) -> bool:
    var changed := {}
    for item in items:
        var handle: int = item.item
        if (handle == 0 or item.qty == 0 or item.proto == 0 or changed.has(handle)
                or _retired.has(handle) or entities.has(handle)
                or (inventory.has(handle) and inventory[handle].proto != item.proto)):
            return false
        changed[handle] = item
    for handle in changed:
        var old := inventory.get(handle, {}) as Dictionary
        if changed[handle] != old and (changed[handle].location in [DIRECT, CONTAINED]
                or old.get("location") in [DIRECT, CONTAINED]):
            pack_revision += 1
            break
    inventory.merge(changed, true)
    return true

func _snapshot(p: Dictionary) -> bool:
    terrain.announce(p.cell)
    var seen := {}
    for entry in p.entities:
        var handle: int = entry.entity
        if not Terrain.contains_mm(p.cell, entry.pos) or seen.has(handle):
            return false
        seen[handle] = true
        if entities.has(handle):
            var previous := entities[handle]
            if previous.kind != entry.kind or previous.proto != entry.proto:
                return false
            entities[handle] = entry
        elif not create(entry):
            return false
        if handle == SELF:
            terrain.track_cell(p.cell)
    return true

func stat(id: int, handle := SELF, fallback := 0) -> int:
    return stats.get(handle, {}).get(id, {}).get("value", fallback)

# Vigor's curmax is the server's current rest threshold. Its maximum
# stays independent because food and other effects can raise it higher.
func rest_limit() -> int:
    return stats.get(SELF, {}).get(3, {}).get("curmax", 0)

# The server supplies the threshold with the first counted swing.
func practice_threshold() -> int:
    return stats.get(SELF, {}).get(PRACTICE_SWINGS, {}).get("max", 75)

func count(proto: int) -> int:
    var total := 0
    for item in inventory.values():
        if item.location == 0 and item.proto == proto and item.slot == "pack":
            total += item.qty
    return total

func appearance(handle: int) -> Dictionary:
    var row := entities[handle]
    var kind := stat(16, handle)
    var proto := stat(15, handle)
    var look := {"kind": kind if kind else row.kind, "proto": proto if proto else row.proto,
        "flags": stat(14, handle)}
    if look.kind == PLAYER and _travelers.has(handle) and not (look.flags & (1 | 16 | 32 | 64 | 128)):
        look.traveler = _travelers[handle]
    return look

func direct(handle: int) -> bool:
    return inventory.has(handle) and inventory[handle].location == DIRECT

# Parent-first rows for the pack, one vault, or a read-only trade preview.
# A partially received subtree stays hidden until its parent arrives.
func tree(location: int) -> Array[int]:
    var children := {}
    for id in inventory:
        var it := inventory[id]
        var parent: int = it.container
        if location == DIRECT:
            if it.location == DIRECT:
                parent = 0
            elif it.location != CONTAINED or not parent:
                continue
        elif it.location != location:
            continue
        if not children.has(parent):
            children[parent] = []
        children[parent].append(id)
    var list: Array[int] = []
    _append_tree(children, 0, list, 0)
    return list

func _append_tree(children: Dictionary, parent: int, list: Array[int], depth: int) -> void:
    if depth > 16:
        return
    for id in children.get(parent, []):
        list.append(id)
        _append_tree(children, id, list, depth + 1)

func depth(handle: int) -> int:
    var n := 0
    while inventory.has(handle) and inventory[handle].container and n < 16:
        handle = inventory[handle].container
        n += 1
    return n

func _offer(p: Dictionary) -> bool:
    if (p.with == SELF or entities.get(p.with, {}).get("kind") != PLAYER
            or p.state > 3 or p.items.size() > 64):
        return false
    var give := []
    var receive := []
    for row in p.items:
        if not inventory.has(row.item) or row.item in give or row.item in receive:
            return false
        var item := inventory[row.item]
        if item.qty != row.qty or item.container != 0:
            return false
        if item.location == DIRECT and receive.is_empty():
            give.append(row.item)
        elif item.location == PREVIEW:
            receive.append(row.item)
        else:
            return false
    if give.size() > 32 or receive.size() > 32:
        return false
    # Replace the entire offer. Confirmations are never carried to new terms.
    trade = {"peer": p.with, "mine": bool(p.state & 1), "theirs": bool(p.state & 2),
        "give": give, "receive": receive}
    return true
