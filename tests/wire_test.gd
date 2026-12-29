extends RefCounted

const Wire := preload("res://net/wire.gd")

func test_wire_primitives_and_utf8_byte_length() -> bool:
    var writer := Wire.Writer.new()
    writer.number(Wire.U32, 0xfedcba98)
    writer.number(Wire.I32, -1000)
    writer.text("Zoë", 4)
    if writer.finish().hex_encode() != "98badcfe18fcffff04005a6fc3ab":
        return false
    var reader := Wire.Reader.new(writer.finish())
    return (reader.number(Wire.U32) == 0xfedcba98 and reader.number(Wire.I32) == -1000
        and reader.text(4) == "Zoë" and reader.ok)

func test_bad_lengths_invalid_utf8_and_integer_overflow_fail_closed() -> bool:
    for bad in ["0100ab", "0400f4908080", "0200c080", "0300eda080", "030061", "0200c36f", "010000"]:
        var reader := Wire.Reader.new(bad.hex_decode())
        reader.text(4)
        if reader.ok:
            return false
    for pair in [[Wire.U8, -1], [Wire.I32, 0x80000000], [Wire.U16, 65536], [Wire.U32, 0x100000000]]:
        var writer := Wire.Writer.new()
        writer.number(pair[0], pair[1])
        if not writer.finish().is_empty():
            return false
    var writer := Wire.Writer.new()
    writer.text("Zoë", 3)
    var valid := Wire.Reader.new("0700efbbbff09f98ba".hex_decode())
    return writer.finish().is_empty() and valid.text(7) == "\uFEFF😺" and valid.ok

func test_frame_ceiling_and_serial_wrap() -> bool:
    var writer := Wire.Writer.new()
    var bytes := PackedByteArray()
    bytes.resize(65536)
    writer.put(bytes)
    if writer.finish().size() != 65536:
        return false
    writer.number(Wire.U8, 0)
    bytes.append(0)
    return (writer.finish().is_empty() and not Wire.Reader.new(bytes).ok
        and Wire.after(0, 0xffffffff) and not Wire.after(0xffffffff, 0)
        and not Wire.after(9, 9) and not Wire.after(0x80000000, 0)
        and not Wire.after(0, 0x80000000))
