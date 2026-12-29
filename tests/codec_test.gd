extends RefCounted

const Codec := preload("res://net/codec.gd")
const ROOT := "res://testdata/protocol/"

func _fixture(filename: String) -> PackedByteArray:
    var hex := FileAccess.get_file_as_string(ROOT + filename)
    return hex.replace(" ", "").replace("\t", "").replace("\n", "").replace("\r", "").hex_decode()

func test_hello_welcome_and_characters() -> bool:
    var hello := Codec.decode(_fixture("100_hello.hex"))
    var welcome := Codec.decode(_fixture("200_welcome.hex"))
    var create := Codec.decode(_fixture("122_character_create.hex"))
    var list := Codec.decode(_fixture("216_character_list_result.hex"))
    var enter := Codec.encode(124, {"slot": 1}, 0xffffffff, 42)
    return (hello.payload.access_token == "tok-é" and hello.payload.client_version == 0x11223344
        and welcome.tick == 0x05060708 and welcome.payload.server_time_ms == 0x0102030405060708
        and welcome.payload.tick_rates == [20, 10] and welcome.payload.seed == 0x1112131415161718
        and create.payload.name == "Zoë" and create.payload.skills == [0x3333]
        and list.payload.characters[1].level == 42
        and enter.hex_encode() == "7c000100ffffffff2a00000001")

func test_shared_fixtures_round_trip_and_reject_every_truncation() -> bool:
    var pending := range(100, 128) + range(200, 222)
    if Codec.LAYOUT.size() != pending.size():
        return false
    for name in DirAccess.get_files_at(ROOT):
        if name.begins_with("_") or not name.ends_with(".hex"):
            continue
        var opcode := name.get_slice("_", 0).to_int()
        if not pending.has(opcode):
            return false
        var bytes := _fixture(name)
        var frame := Codec.decode(bytes)
        if (frame.is_empty() or frame.opcode != opcode or frame.version != 0
                or frame.seq != 0x01020304 or frame.tick != 0x05060708
                or Codec.encode(opcode, frame.payload, frame.seq, frame.tick, 0) != bytes):
            push_error("Golden packet mismatch in " + name)
            return false
        for size in bytes.size():
            if not Codec.decode(bytes.slice(0, size)).is_empty():
                push_error("Accepted %s truncated to %d bytes" % [name, size])
                return false
        pending.erase(opcode)
    return pending.is_empty()

func test_entities_and_private_deltas() -> bool:
    var cell := Codec.decode(_fixture("203_cell_snapshot.hex"))
    var move := Codec.decode(_fixture("205_entity_move.hex"))
    var stat := Codec.decode(_fixture("207_stat.hex"))
    var pack := Codec.decode(_fixture("211_inventory_delta.hex"))
    var chunk := Codec.decode(_fixture("218_chunk_fragment.hex"))
    return (cell.payload.cell == Vector2i(-2, 3)
        and cell.payload.entities[0].pos == Vector3i(-1000, 2000, -3000)
        and move.payload.last_input == 0xa1b2c3d4 and stat.payload.value == -123
        and pack.payload.items[0].hits == -1 and pack.payload.items[1].container == 0x01020304
        and chunk.payload.bytes == "aabbcc".hex_decode())

func test_newer_fields_are_skipped_within_each_entry_and_frame() -> bool:
    var list := _fixture("216_character_list_result.hex")
    list.encode_u16(2, 4)
    list.encode_u16(14, 10)
    list.insert(24, 0x11)
    list.insert(25, 0x22)
    list.append(0x33)
    var frame := Codec.decode(list)
    if (frame.version != 4 or frame.payload.characters[0].name != "Ada"
            or frame.payload.characters[1].name != "Zoë"):
        return false
    list.encode_u16(14, 7) # Can't borrow the level's second byte from outside the entry.
    if not Codec.decode(list).is_empty():
        return false
    list.encode_u16(14, 65535)
    return Codec.decode(list).is_empty()

func test_caps_and_field_types() -> bool:
    var angle := _fixture("102_move.hex")
    angle.encode_u16(18, 4096)
    var count := _fixture("203_cell_snapshot.hex")
    count.encode_u16(20, 1025)
    var frame := _fixture("218_chunk_fragment.hex")
    var payload: Dictionary = Codec.decode(frame).payload
    payload.bytes.resize(61440)
    var largest := Codec.encode(218, payload, 0, 0)
    payload.bytes.append(0)
    var token := "à".repeat(4096)
    return (Codec.decode(angle).is_empty() and Codec.decode(count).is_empty()
        and largest.size() == 61470 and Codec.decode(largest).payload.bytes.size() == 61440
        and Codec.encode(218, payload, 0, 0).is_empty()
        and Codec.encode(101, {"access_token": token}, 0, 0).size() == 8206
        and Codec.encode(101, {"access_token": token + "a"}, 0, 0).is_empty()
        and Codec.encode(124, {"slot": 1.0}, 0, 0).is_empty()
        and Codec.encode(124, {}, 0, 0).is_empty()
        and Codec.encode(202, {"code": 6, "message": "a".repeat(1025)}, 0, 0).is_empty())

func test_runtime_trace_matches_the_go_encoder() -> bool:
    var path := "res://testdata/replay/saltwind.hex"
    if not FileAccess.file_exists(path):
        return false
    var cells := 0
    var chunks := 0
    for line in FileAccess.get_file_as_string(path).split("\n", false):
        var bytes := line.hex_decode()
        var frame := Codec.decode(bytes)
        if (frame.is_empty() or frame.version != 1
                or Codec.encode(frame.opcode, frame.payload, frame.seq, frame.tick) != bytes):
            return false
        cells += int(frame.opcode == 203)
        chunks += int(frame.opcode == 218)
    return cells == 49 and chunks == 196

func test_chat_limits_skill_ids_and_operator_compatibility() -> bool:
    var chat := "é".repeat(256)
    var valid := Codec.encode(117, {"channel": 1, "text": chat}, 15, 20)
    if valid.size() != 527 or Codec.decode(valid).payload.text != chat:
        return false
    var use := Codec.encode(105, {"kind": 1, "id": 65536}, 15, 20)
    use[12] = 0
    var args := [{"arg":"test"}]
    return (Codec.encode(118, {"text": chat + "x"}, 1, 0).is_empty()
        and Codec.decode(use).is_empty()
        and Codec.encode(105, {"kind": 0, "id": 65536}, 1, 0).is_empty()
        and Codec.encode(127, {"args": args + args + args + args + args + args}, 1, 0).is_empty()
        and Codec.encode(127, {"args": [{"arg": "a".repeat(257)}]}, 1, 0).is_empty())
