extends "res://world/generator.gd"

func verify(constants: ConfigFile) -> int:
    var vectors := ConfigFile.new()
    if vectors.load("res://testdata/world/procedural.toml") != OK:
        return -1
    if not read_layout(constants):
        return -1
    for key in vectors.get_sections():
        var seed: Array = vectors.get_value(key, "seed")
        var chunk: Array = vectors.get_value(key, "chunk")
        var origin := Vector2i(32 * chunk[0] + 16 * (chunk[2] & 1), 32 * chunk[1] + 16 * (chunk[2] >> 1))
        var bytes: String = vectors.get_value(key, "bytes")
        var actual := generate(origin, seed[0] | (seed[1] << 32))
        if not compare_runs(actual, bytes.hex_decode()):
            push_error("Generated terrain mismatch at %s, chunk %s" % [key, chunk])
            return -1
    if seen != 255:
        push_error("Missing feature types in fixture %d" % seen)
        return -1
    return vectors.get_sections().size()

func compare_runs(voxels: PackedByteArray, raw: PackedByteArray) -> bool:
    if raw.size() < 4 or raw[0] != 1 or (raw.size() - 1) % 3 != 0:
        return false
    var index := 0
    var previous := -1
    for i in range(1, raw.size(), 3):
        var count := raw.decode_u16(i)
        var value := raw[i + 2]
        if count == 0 or value == previous or index + count > 4096:
            return false
        previous = value
        for _j in count:
            if voxels[index] != value:
                push_error("Material at %d expected %d got %d" % [index, value, voxels[index]])
                return false
            index += 1
    return index == 4096
