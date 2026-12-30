extends SceneTree

# Observe the real Godot session at both packet and presentation boundaries.
# The shared recording contains no credentials. Never trace a live session.
const Replay := preload("res://net/replay.gd")
const Session := preload("res://net/session.gd")
const Terrain := preload("res://world/terrain.gd")

func _init() -> void:
    if not _run():
        push_error("Could not replay the Saltwind arrival")
        quit(1)
        return
    print("Saltwind observations complete")
    quit()

func _run() -> bool:
    var session := Session.new()
    var lines := FileAccess.get_file_as_string(Replay.PATH).split("\n", false)
    if lines.size() != 303:
        return false
    for i in lines.size():
        var packet := lines[i].strip_edges().hex_decode()
        if packet.size() < 12 or not session.apply(packet, packet.decode_u16(0) >= 200):
            return false
        _observe("F%d" % (i + 1), session)

    var replay := Replay.new()
    replay.start()
    for tick in 20:
        replay.advance()
    _observe("partial", replay.session)
    replay.stop()
    replay.advance()
    _observe("stopped", replay.session)
    if (replay.status != Replay.Status.STOPPED or replay.session.world != null
            or replay.session.expected_chunks() or replay.session.loaded_chunks()):
        return false
    replay.start()
    for tick in 95:
        replay.advance()
    _observe("visit", replay.session)
    replay.start()
    for tick in 145:
        if tick:
            replay.advance()
        _observe("T%d" % tick, replay.session)
        if (replay.session.world == null) != (tick < 49):
            return false
        if replay.status != (Replay.Status.COMPLETE if tick == 144 else Replay.Status.RUNNING):
            return false
    replay.stop()
    _observe("left", replay.session)
    return true

func _observe(label: String, session: Session) -> void:
    var state := session.world
    var prefix := "SALTWIND %s %d" % [label, session.server_tick]
    if state == null:
        print("%s hidden %d %d" % [prefix, session.expected_chunks() >> 2, session.loaded_chunks()])
        return
    var rows: Array[String] = []
    for e in state.entities.values():
        rows.append("actor=%d,%d,%d,%d,%d,%d,%d,%d" % [
            e.entity, e.kind, e.proto, e.pos.x, e.pos.y, e.pos.z, e.angle, e.speed])
    for it in state.inventory.values():
        rows.append("item=%d,%d,%d,%d,%d,%d,%s" % [
            it.item, it.proto, it.qty, it.hits, it.location, it.container, it.slot])
    for vendor in state.shops:
        for offer in state.shops[vendor]:
            rows.append("offer=%d,%d,%d,%d" % [vendor, offer.listing, offer.price, offer.qty])
    for handle in state.stats:
        _stats(rows, "stat%d" % handle, state.stats[handle])
    _stats(rows, "spell", state.abilities.spells)
    _stats(rows, "skill", state.abilities.skills)
    rows.sort()
    var terrain := state.terrain
    print("%s visible %d %d %s %s" % [prefix, terrain.cells.size(), terrain.chunks.size(),
        _terrain(terrain), " ".join(rows)])

func _stats(rows: Array[String], kind: String, stats: Dictionary) -> void:
    for key in stats:
        var s: Dictionary = stats[key]
        rows.append("%s=%d,%d,%d,%d,%d" % [kind, key, s.value, s.min, s.max, s.curmax])

func _terrain(terrain: Terrain) -> String:
    var checksum := HashingContext.new()
    checksum.start(HashingContext.HASH_SHA1)
    var cells: Array = terrain.cells.keys()
    var chunks: Array = terrain.chunks.keys()
    cells.sort()
    chunks.sort()
    for p in cells:
        checksum.update(("C%d,%d|" % [p.x, p.y]).to_ascii_buffer())
    for p in chunks:
        checksum.update(("T%d,%d|" % [p.x, p.y]).to_ascii_buffer())
        checksum.update(terrain.chunks[p])
    return checksum.finish().hex_encode()
