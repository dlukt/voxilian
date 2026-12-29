extends RefCounted

# Fixed-width little-endian fields. U64 keeps all bits in Godot's signed int.
const U8 := 1
const U16 := 2
const U32 := 4
const I32 := -4
const U64 := 8
const FRAME_LIMIT := 65536
const HEADER := 12
const COUNT_LIMIT := 1024
const TEXT_LIMIT := 1024
const TOKEN_LIMIT := 8192
const CHUNK_LIMIT := 61440

static func after(value: int, previous: int) -> bool:
    var gap := (value - previous) & 0xffffffff
    return gap > 0 and gap < 0x80000000

# Fail closed on the first error. No partially decoded message leaves the codec.
class Reader:
    var data: PackedByteArray
    var offset := 0
    var ok := true

    func _init(bytes: PackedByteArray) -> void:
        data = bytes
        ok = data.size() <= FRAME_LIMIT

    func number(kind: int) -> int:
        var start := offset
        offset += absi(kind)
        if not ok or offset > data.size():
            ok = false
            return 0
        match kind:
            U8: return data[start]
            U16: return data.decode_u16(start)
            U32: return data.decode_u32(start)
            I32: return data.decode_s32(start)
            U64: return data.decode_s64(start)
        ok = false
        return 0

    func take(length: int) -> PackedByteArray:
        if not ok or length < 0 or length > data.size() - offset:
            ok = false
            return PackedByteArray()
        offset += length
        return data.slice(offset - length, offset)

    func blob(limit: int) -> PackedByteArray:
        var size := number(U16)
        if size > limit:
            ok = false
        return take(size)

    func text(limit: int) -> String:
        var bytes := blob(limit)
        if not _valid_utf8(bytes):
            ok = false
            return ""
        # A leading BOM is part of a length-prefixed value, not a file marker.
        if bytes.size() >= 3 and bytes[0] == 0xef and bytes[1] == 0xbb and bytes[2] == 0xbf:
            bytes.insert(0, 0x20)
            return bytes.get_string_from_utf8().substr(1)
        return bytes.get_string_from_utf8()

    # Godot substitutes invalid sequences and truncates strings on NUL.
    # Reject both before passing untrusted data to get_string_from_utf8().
    func _valid_utf8(bytes: PackedByteArray) -> bool:
        var left := 0
        var low := 0x80
        var high := 0xbf
        for b in bytes:
            if left > 0:
                if b < low or b > high:
                    return false
                left -= 1
                low = 0x80
                high = 0xbf
            elif b == 0:
                return false
            elif b < 0x80:
                continue
            elif b < 0xc2 or b > 0xf4:
                return false
            elif b < 0xe0:
                left = 1
            elif b < 0xf0:
                left = 2
                low = 0xa0 if b == 0xe0 else 0x80
                high = 0x9f if b == 0xed else 0xbf
            else:
                left = 3
                low = 0x90 if b == 0xf0 else 0x80
                high = 0x8f if b == 0xf4 else 0xbf
        return left == 0

class Writer:
    var data := PackedByteArray()
    var ok := true

    func number(kind: int, value: Variant) -> void:
        var start := data.size()
        if not ok or value is not int or start + absi(kind) > FRAME_LIMIT:
            ok = false
            return
        data.resize(start + absi(kind))
        match kind:
            U8:
                ok = value >= 0 and value <= 0xff
                if ok:
                    data[start] = value
            U16:
                ok = value >= 0 and value <= 0xffff
                if ok:
                    data.encode_u16(start, value)
            U32:
                ok = value >= 0 and value <= 0xffffffff
                if ok:
                    data.encode_u32(start, value)
            I32:
                ok = value >= -0x80000000 and value <= 0x7fffffff
                if ok:
                    data.encode_s32(start, value)
            U64: data.encode_s64(start, value)
            _: ok = false

    func put(bytes: PackedByteArray) -> void:
        if not ok or bytes.size() > FRAME_LIMIT - data.size():
            ok = false
            return
        data.append_array(bytes)

    func blob(bytes: PackedByteArray, limit: int) -> void:
        if bytes.size() > limit:
            ok = false
            return
        number(U16, bytes.size())
        put(bytes)

    func text(value: String, limit: int) -> void:
        if value.length() > limit:
            ok = false
            return
        blob(value.to_utf8_buffer(), limit)

    func finish() -> PackedByteArray:
        return data if ok else PackedByteArray()
