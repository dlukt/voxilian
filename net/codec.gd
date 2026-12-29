extends RefCounted

const Wire := preload("res://net/wire.gd")
const U8 := Wire.U8
const U16 := Wire.U16
const U32 := Wire.U32
const I32 := Wire.I32
const U64 := Wire.U64
enum { TEXT = 10, TOKEN, PARTS, ATTRIBUTES, IDS, RATES, CELL, POS, ANGLE, CHUNK, CHAT, ARGUMENT, HANDLES }

# Dictionary insertion order is wire order. A nested layout describes a
# repeated field whose entries have independent u16 byte lengths (§6).
const HEADER := {"opcode": U16, "version": U16, "seq": U32, "tick": U32}
const ENTITY := {"entity": U32, "kind": U8, "proto": U16, "pos": POS, "angle": ANGLE, "speed": U8}
const STAT := {"stat_id": U8, "value": I32, "min": I32, "max": I32, "curmax": I32}
const ITEM := {"item": U32, "proto": U16, "qty": U16, "hits": I32,
    "location": U8, "container": U32, "slot": TEXT}
const TEXT_LIMITS := {TEXT: Wire.TEXT_LIMIT, TOKEN: Wire.TOKEN_LIMIT, CHAT: 512, ARGUMENT: 256}
const LAYOUT := {
    100: {"client_version": U32, "proto_version": U16, "access_token": TOKEN},
    101: {"access_token": TOKEN},
    102: {"input_seq": U32, "held_dirs": U8, "run_flag": U8, "yaw": ANGLE},
    103: {"target": U32},
    104: {"spell": U16, "target": U32},
    105: {"kind": U8, "id": U32},
    106: {"entity": U32, "item": U32},
    107: {"item": U32},
    108: {"item": U32, "container": U32},
    109: {"target": U32, "item": U32, "qty": U16},
    110: {"target": U32, "items": HANDLES},
    111: {"items": HANDLES},
    112: {},
    113: {},
    114: {"vendor": U32, "listing": U16, "qty": U16},
    115: {"state": U8},
    116: {"item": U32},
    117: {"channel": U8, "text": CHAT},
    118: {"text": CHAT},
    119: {},
    120: {},
    121: {},
    122: {"slot": U8, "name": TEXT, "gender": U8, "hair_style": U8, "hair_color": U8,
        "skin_tone": U8, "parts": PARTS, "stats": ATTRIBUTES, "spells": IDS, "skills": IDS},
    123: {"slot": U8},
    124: {"slot": U8},
    125: {"ack_seq": U32},
    126: {},
    127: {"args": {"arg": ARGUMENT}},
    200: {"server_time_ms": U64, "chunk": U8, "aoi_radius": U16, "tick_rates": RATES,
        "mode": U8, "seed": U64, "world_version": U32},
    201: {},
    202: {"code": U16, "message": TEXT},
    203: {"cell": CELL, "entities": ENTITY},
    204: ENTITY,
    205: {"entity": U32, "pos": POS, "angle": ANGLE, "speed": U8, "last_input": U32},
    206: {"entity": U32},
    207: {"entity": U32, "stat_id": U8, "value": I32, "min": I32, "max": I32, "curmax": I32},
    208: {"entity": U32, "stats": STAT},
    209: {"from": U32, "channel": U8, "text": CHAT},
    210: {"id": U16, "target": U32, "pos": POS},
    211: {"items": ITEM},
    212: {"with": U32, "state": U8, "items": {"item": U32, "qty": U16}},
    213: {"ok": U8},
    214: {"victim": U32},
    215: {"pos": POS},
    216: {"characters": {"slot": U8, "name": TEXT, "level": U16}},
    217: {"op": U8, "ok": U8},
    218: {"cell": CELL, "chunk": U32, "fragment": U16, "count": U16, "bytes": CHUNK},
    219: {},
    220: {"vendor": U32, "listings": {"listing": U16, "price": U32, "qty": U16}},
    221: {"request_seq": U32, "status": U8},
}

# The transport supplies exactly one binary frame. Unknown suffixes are
# skipped by discarding each bounded reader after decoding its known prefix.
static func decode(bytes: PackedByteArray) -> Dictionary:
    if bytes.size() < Wire.HEADER or bytes.size() > Wire.FRAME_LIMIT:
        return {}
    var reader := Wire.Reader.new(bytes)
    var frame := _read_fields(reader, HEADER)
    if not LAYOUT.has(frame.opcode):
        return {}
    frame.payload = _read_fields(reader, LAYOUT[frame.opcode])
    return frame if reader.ok and _valid(frame.opcode, frame.payload) else {}

static func _valid(opcode: int, payload: Dictionary) -> bool:
    # Skill IDs use the low 16 bits of the same field that holds item handles.
    if opcode == 105 and payload.get("kind") == 0:
        return payload.get("id") is int and payload.id <= 65535
    return true

# Version zero is reserved for re-encoding shared fixtures.
static func encode(opcode: int, payload: Dictionary, seq: int, tick: int,
        version: int = 1) -> PackedByteArray:
    if not LAYOUT.has(opcode) or not _valid(opcode, payload):
        return PackedByteArray()
    var writer := Wire.Writer.new()
    _write_fields(writer, HEADER, {"opcode": opcode, "version": version, "seq": seq, "tick": tick})
    _write_fields(writer, LAYOUT[opcode], payload)
    return writer.finish()

static func _read_fields(reader: Wire.Reader, layout: Dictionary) -> Dictionary:
    var fields := {}
    for key in layout:
        if not reader.ok:
            break
        var kind: Variant = layout[key]
        if kind is Dictionary:
            fields[key] = _read_entries(reader, kind)
        else:
            fields[key] = _read_value(reader, kind)
    return fields

static func _read_entries(reader: Wire.Reader, layout: Dictionary) -> Array:
    var count := reader.number(U16)
    var entries := []
    if count > (5 if layout.has("arg") else Wire.COUNT_LIMIT):
        reader.ok = false
        return entries
    for i in count:
        var entry := Wire.Reader.new(reader.blob(0xffff))
        entries.append(_read_fields(entry, layout))
        if not reader.ok or not entry.ok:
            reader.ok = false
            break
    return entries

static func _read_value(reader: Wire.Reader, kind: int) -> Variant:
    match kind:
        CELL:
            return Vector2i(reader.number(I32), reader.number(I32))
        POS:
            return Vector3i(reader.number(I32), reader.number(I32), reader.number(I32))
        ANGLE:
            var angle := reader.number(U16)
            if angle > 4095:
                reader.ok = false
            return angle
        CHUNK:
            return reader.blob(Wire.CHUNK_LIMIT)
        TEXT, TOKEN, CHAT, ARGUMENT:
            return reader.text(TEXT_LIMITS[kind])
        PARTS, ATTRIBUTES:
            return reader.take(5 if kind == PARTS else 6)
        IDS, RATES, HANDLES:
            var width := U32 if kind == HANDLES else U16
            var count := reader.number(U8 if kind == RATES else U16)
            if count > Wire.COUNT_LIMIT or count * width > reader.data.size() - reader.offset:
                reader.ok = false
                return []
            var values := []
            for i in count:
                values.append(reader.number(width))
            return values
        _:
            return reader.number(kind)

static func _write_fields(writer: Wire.Writer, layout: Dictionary, fields: Dictionary) -> void:
    for key in layout:
        if not writer.ok or not fields.has(key):
            writer.ok = false
            return
        var kind: Variant = layout[key]
        var value: Variant = fields[key]
        if kind is Dictionary:
            if value is not Array or value.size() > (5 if key == "args" else Wire.COUNT_LIMIT):
                writer.ok = false
                return
            writer.number(U16, value.size())
            for entry in value:
                if entry is not Dictionary or not writer.ok:
                    writer.ok = false
                    return
                var child := Wire.Writer.new()
                _write_fields(child, kind, entry)
                if not child.ok:
                    writer.ok = false
                    return
                writer.blob(child.finish(), 0xffff)
        else:
            _write_value(writer, kind, value)

static func _write_value(writer: Wire.Writer, kind: int, value: Variant) -> void:
    match kind:
        CELL, POS:
            if (kind == CELL and value is not Vector2i) or (kind == POS and value is not Vector3i):
                writer.ok = false
                return
            writer.number(I32, value.x)
            writer.number(I32, value.y)
            if kind == POS:
                writer.number(I32, value.z)
        ANGLE:
            if value is not int or value > 4095:
                writer.ok = false
                return
            writer.number(U16, value)
        CHUNK:
            if value is not PackedByteArray:
                writer.ok = false
                return
            writer.blob(value, Wire.CHUNK_LIMIT)
        TEXT, TOKEN, CHAT, ARGUMENT:
            if value is not String:
                writer.ok = false
                return
            writer.text(value, TEXT_LIMITS[kind])
        PARTS, ATTRIBUTES:
            if value is not PackedByteArray or value.size() != (5 if kind == PARTS else 6):
                writer.ok = false
                return
            writer.put(value)
        IDS, RATES, HANDLES:
            if value is not Array or value.size() > Wire.COUNT_LIMIT:
                writer.ok = false
                return
            writer.number(U8 if kind == RATES else U16, value.size())
            for id in value:
                writer.number(U32 if kind == HANDLES else U16, id)
        _:
            writer.number(kind, value)
