extends RefCounted

const Session := preload("res://net/session.gd")
const Codec := preload("res://net/codec.gd")
const TRACE := "res://testdata/replay/saltwind.hex"

var packets: Array[PackedByteArray] = []
var ready := -1

func _init() -> void:
    for line in FileAccess.get_file_as_string(TRACE).split("\n", false):
        var bytes := line.hex_decode()
        if bytes.decode_u16(0) == 219:
            ready = packets.size()
        packets.append(bytes)

func _through(s: Session, index: int) -> bool:
    for i in index + 1:
        if not s.apply(packets[i], packets[i].decode_u16(0) >= 200):
            return false
    return true

func test_entry_is_invisible_until_ready() -> bool:
    var s := Session.new()
    if ready < 0 or not _through(s, ready - 1):
        return false
    if s.phase != Session.Phase.STAGING or s.world != null or s.loaded_chunks() != 196:
        return false
    if not s.apply(packets[ready]):
        return false
    return (s.phase == Session.Phase.PLAYING and s.world != null
        and s.world.terrain.chunks.size() == 196 and s.world.terrain.block_at(Vector3.ZERO) == 0
        and s.world.terrain.block_at(Vector3(-0.2, -1, 0)) == 25
        and s.world.entities[1].kind == 1 and s.world.entities[2].proto == 2022
        and s.world.shops[2][0].listing == 2201 and s.world.shops[2][0].price == 200
        and s.world.inventory.is_empty() and s.world.stats.is_empty()
        and s.client_seq == 3 and s.server_seq == packets[ready].decode_u32(4))

func test_disconnect_and_retry_discard_staged_world() -> bool:
    var s := Session.new()
    var halfway := ready - 99
    if not _through(s, halfway) or s.loaded_chunks() != 98:
        return false
    s.close()
    if s.phase != Session.Phase.CLOSED or s.world != null or s.loaded_chunks() != 0:
        return false
    s = Session.new()
    if not _through(s, halfway):
        return false
    var retry := Codec.encode(202, {"code": 6, "message": "retry"}, s.server_seq + 1, s.server_tick)
    if not s.apply(retry) or s.phase != Session.Phase.AUTHENTICATED:
        return false
    if s.loaded_chunks() != 0 or s.world != null or s.characters[0].name != "Mira":
        return false
    if not s.apply(Codec.encode(124, {"slot": 0}, s.client_seq + 1, s.server_tick), false):
        return false
    # The same connection keeps its sequence counters through a fresh entry.
    for i in range(4, ready + 1):
        var packet := packets[i].duplicate()
        packet.encode_u32(4, s.server_seq + 1)
        if not s.apply(packet):
            return false
    return s.world != null and s.world.entities.size() == 2 and s.world.terrain.chunks.size() == 196

func test_reject_invalid_coverage_order_and_early_play() -> bool:
    var first_chunk := ready - 196
    var first_shop := first_chunk - 1
    var bad_chunk := packets[first_chunk].duplicate()
    bad_chunk.encode_u16(26, 2)
    for change in [[first_chunk, bad_chunk], [first_chunk, packets[first_chunk + 1]],
            [first_chunk - 2, packets[first_shop]], [ready - 1, packets[ready]],
            [5, packets[ready + 1]]]:
        var s := Session.new()
        if not _through(s, change[0] - 1) or s.apply(change[1]) or s.world != null:
            return false
    # Correct count, wrong cell. Even a matching set of fragments can't fix it.
    var s := Session.new()
    if not _through(s, 4):
        return false
    for i in range(5, ready + 1):
        var packet := packets[i].duplicate()
        if i == 5 or (i >= first_chunk and i < first_chunk + 4):
            packet.encode_s32(12, -4)
        if not s.apply(packet):
            return s.world == null and s.loaded_chunks() == 0
    return false

func test_validate_descriptor_version_direction_and_serial_order() -> bool:
    for key in ["chunk", "aoi_radius", "mode", "seed", "world_version", "tick_rates"]:
        var p: Dictionary = Codec.decode(packets[0]).payload
        p[key] = [30] if key == "tick_rates" else 7
        if Session.new().apply(Codec.encode(200, p, 1, 0)):
            return false
    var bytes := packets[0].duplicate()
    bytes.encode_u16(2, 0)
    if Session.new().apply(bytes) or Session.new().apply(packets[0], false):
        return false
    var s := Session.new()
    bytes.encode_u16(2, 2)
    bytes.encode_u32(4, 0xffffffff)
    var list := packets[2].duplicate()
    list.encode_u32(4, 0)
    return (s.apply(bytes) and s.apply(list) and s.server_seq == 0 and not s.apply(list))

func _send(s: Session, opcode: int, p: Dictionary) -> bool:
    return s.apply(Codec.encode(opcode, p, (s.server_seq + 1) & 0xffffffff, s.server_tick))

func test_live_handles_move_then_retire_with_dependent_views() -> bool:
    var s := Session.new()
    if not _through(s, ready):
        return false
    var guest := {"entity": 3, "kind": 1, "proto": 0, "pos": Vector3i.ZERO, "angle": 0, "speed": 0}
    var move := {"entity": 3, "pos": Vector3i(1000, 0, -2500),
        "angle": 1024, "speed": 35, "last_input": 0x11223344}
    if not _send(s, 204, guest) or not _send(s, 205, move):
        return false
    if s.world.entities[3].kind != 1 or s.world.entities[3].pos != move.pos:
        return false
    if not s.world.focus(2) or s.world.focus(2022):
        return false
    if not _send(s, 206, {"entity": 2}) or s.world.target != 0 or s.world.shops.has(2):
        return false
    if not s.world.focus(3) or not _send(s, 206, {"entity": 3}) or s.world.target != 0:
        return false
    if s.world.entities.has(3) or s.world.focus(3) or _send(s, 204, guest):
        return false
    s = Session.new()
    return _through(s, ready) and _send(s, 204, guest) and s.world.entities.has(3)

func test_private_and_public_frames_interleave() -> bool:
    var s := Session.new()
    if not _through(s, ready):
        return false
    var moved := false
    for i in range(ready + 1, packets.size()):
        if not s.apply(packets[i]):
            return false
        if s.world.entities.has(3) and s.world.entities[3].pos.x > 0:
            moved = true
    if not moved or s.world.entities.size() != 2 or s.world.entities.has(3):
        return false
    var vitals: Dictionary = s.world.stats[1]
    if vitals[1].value != 20 or vitals[2].value != 19 or vitals[3].value != 100:
        return false
    if (s.world.inventory[4].slot != "hand" or s.world.inventory[5].qty != 500
            or s.world.inventory[5].proto != 2 or s.world.abilities.spells[32].value != 10
            or s.world.abilities.skills[452].value != 10):
        return false
    var coins: Dictionary = s.world.inventory[5].duplicate()
    coins.qty = 300
    if not _send(s, 211, {"items": [coins]}) or s.world.inventory[5].qty != 300:
        return false
    if not s.world.focus(5) or not _send(s, 206, {"entity": 5}):
        return false
    return (s.world.target == 0 and not s.world.inventory.has(5)
        and s.world.shops.has(2) and not _send(s, 211, {"items": [coins]}))

func _stat(id: int, value: int, enabled: bool = true) -> Dictionary:
    var pct := id == 11
    return {"stat_id": id, "value": value, "min": int(pct), "max": 99 if pct else 0,
        "curmax": 99 if pct and enabled else 0}

func test_empty_pack_and_atomic_ability_replacements_across_batches() -> bool:
    var s := Session.new()
    if not _through(s, ready):
        return false
    var original := [_stat(8, 1), _stat(9, 600), _stat(11, 42)]
    if not _send(s, 208, {"entity": 1, "stats": original}):
        return false
    var abilities = s.world.abilities
    var batch := [_stat(8, 512)]
    for id in range(1, 512):
        batch.append(_stat(9, id))
        batch.append(_stat(11, 25))
    if not _send(s, 208, {"entity": 1, "stats": batch}) or not s.world.inventory.is_empty():
        return false
    if abilities.spells.size() != 1 or not abilities.spells.has(600):
        return false
    if not _send(s, 207, {"entity": 1, "stat_id": 1, "value": 18, "min": 0, "max": 20, "curmax": 20}):
        return false
    if not _send(s, 208, {"entity": 1, "stats": [_stat(10, 1), _stat(11, 47, false)]}):
        return false
    if (abilities.spells.size() != 511 or abilities.spells.has(600)
            or abilities.spells[1].value != 25 or abilities.skills[1].curmax != 0
            or s.world.stats[1][1].value != 18):
        return false
    return (_send(s, 208, {"entity": 1, "stats": [_stat(8, 0)]})
        and abilities.spells.is_empty() and abilities.skills.is_empty())

func _request(s: Session, opcode: int, p: Dictionary = {}) -> bool:
    return s.apply(Codec.encode(opcode, p, (s.client_seq + 1) & 0xffffffff, s.server_tick), false)

func test_gap_invalidates_session_and_requires_new_hello() -> bool:
    var s := Session.new()
    if not _through(s, ready):
        return false
    var gap := Codec.encode(205, {"entity": 1, "pos": Vector3i.ZERO, "angle": 0,
        "speed": 0, "last_input": 0}, s.server_seq + 2, 0)
    if s.apply(gap) or s.world != null or s.phase != Session.Phase.CLOSED:
        return false
    s = Session.new()
    s.client_seq = 0
    return (_request(s, 100, {"client_version": 1, "proto_version": 1, "access_token": "fixture"})
        and _through(s, ready) and _request(s, 125, {"ack_seq": s.server_seq}))

func test_leave_list_barrier_handles_flush_failure() -> bool:
    var s := Session.new()
    if not _through(s, ready):
        return false
    var before := s.world
    var roster := {"characters": s.characters}
    if not (_request(s, 126) and _request(s, 121)
            and _send(s, 202, {"code": 6, "message": "arbitrary"}) and _send(s, 216, roster)):
        return false
    if s.world != before or s.phase != Session.Phase.PLAYING:
        return false
    return (_request(s, 126) and _request(s, 121) and _send(s, 216, roster)
        and s.phase == Session.Phase.AUTHENTICATED and s.world == null
        and _request(s, 124, {"slot": 0}) and _send(s, 217, {"op": 3, "ok": 0})
        and s.phase == Session.Phase.AUTHENTICATED)

func test_character_operations_retry_and_renew_without_new_connection() -> bool:
    var s := Session.new()
    if not _through(s, 2):
        return false
    var draft := {"slot": 1, "name": "New", "gender": 0, "hair_style": 0, "skin_tone": 0,
        "hair_color": 0, "parts": PackedByteArray([0, 0, 0, 0, 0]),
        "stats": PackedByteArray([34, 34, 33, 33, 33, 33]), "skills": [], "spells": []}
    return (_request(s, 122, draft) and _send(s, 202, {"code": 7, "message": "unchanged"})
        and _request(s, 122, draft) and _send(s, 217, {"op": 1, "ok": 1})
        and _request(s, 101, {"access_token": "renew"}) and _send(s, 201, {})
        and _request(s, 123, {"slot": 1}) and _send(s, 217, {"op": 2, "ok": 1})
        and not _request(s, 127, {"args": []}))

func test_live_cells_retain_handles_and_ignore_departed_chunks() -> bool:
    var s := Session.new()
    if not _through(s, ready):
        return false
    var w := s.world
    var incoming := Vector2i(-4, 0)
    var entry := {"entity": 8, "kind": 2, "proto": 123, "pos": Vector3i(-100000, 0, 1000),
        "angle": 0, "speed": 0}
    var chunk: Dictionary = Codec.decode(packets[ready - 196]).payload
    chunk.cell = incoming
    var key := incoming * 2
    if not (_send(s, 203, {"cell": incoming, "entities": [entry]})
            and _send(s, 218, chunk) and not w.terrain.chunks.has(key)):
        return false
    var self_move := {"entity": 1, "pos": Vector3i(-1, 0, 0), "angle": 0, "speed": 0, "last_input": 7}
    if not _send(s, 205, self_move) or not w.terrain.chunks.has(key) or w.terrain.chunks.size() != 169:
        return false
    if not w.focus(8) or not _send(s, 203, {"cell": incoming, "entities": [entry]}):
        return false
    self_move.pos = Vector3i(1, 0, 0)
    if not _send(s, 205, self_move) or w.terrain.chunks.has(key):
        return false
    return (_send(s, 206, {"entity": 8}) and w.target == 0 and _send(s, 218, chunk)
        and not w.terrain.chunks.has(key) and _send(s, 203, {"cell": Vector2i(3, 0), "entities": []})
        and w.terrain.chunks.size() == 168 and w.shops.has(2))

func test_portal_snapshot_changes_center_without_implicitly_acknowledging_inputs() -> bool:
    var s := Session.new()
    if not _through(s, ready):
        return false
    var owner := s.world.entities[1].duplicate()
    owner.pos = Vector3i(-224000, 0, 0)
    return (_send(s, 203, {"cell": Vector2i(-7, 0), "entities": [owner]})
        and s.world.entities[1].pos == owner.pos and s.world.terrain.chunks.is_empty()
        and s.world.last_input == 0)

func test_snapshot_can_round_to_upper_edge_in_millimeters() -> bool:
    var s := Session.new()
    if not _through(s, ready):
        return false
    var e := {"entity": 9, "kind": 2, "proto": 1, "pos": Vector3i(0, 0, 32000),
        "speed": 0, "angle": 0}
    if not _send(s, 203, {"cell": Vector2i(-1, 0), "entities": [e]}):
        return false
    e.pos.x = 1
    return not _send(s, 203, {"cell": Vector2i(-1, 0), "entities": [e]})

func test_procedural_reuses_entry_barrier_without_waiting_for_terrain() -> bool:
    var s := Session.new()
    var p: Dictionary = Codec.decode(packets[0]).payload
    p.mode = 1
    p.seed = -1
    if not s.apply(Codec.encode(200, p, 1, 0)):
        return false
    for i in range(1, ready - 196):
        if not s.apply(packets[i], packets[i].decode_u16(0) >= 200):
            return false
    if not _send(s, 219, {}) or s.world == null:
        return false
    var map := s.world.terrain
    return (s.welcome.seed == -1 and map.chunks.size() == 196
        and map.block_at(Vector3(-0.2, -1, 0)) == 25
        and not _send(s, 218, Codec.decode(packets[ready - 1]).payload))
