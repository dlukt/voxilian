extends RefCounted

# World format v1. The seed occupies all 64 bits of a signed Godot int.
const ROOT := "res://backend/voxilian/seed/world/"
const MASK := 0xffffffff

var manifest: ConfigFile
var atlas := ConfigFile.new()
var growth := ConfigFile.new()
var extent: Rect2i
var brushes: Array = []
var fixed: Array[Rect2i] = []
var seen := 0

func read_layout(constants: ConfigFile) -> bool:
    manifest = constants
    for path in preload("res://world/layout.gd").FILES:
        if FileAccess.get_sha256(path) != preload("res://world/layout.gd").FILES[path]:
            return false
    if atlas.load(ROOT + "atlas.toml") != OK or growth.load(ROOT + "growth.toml") != OK:
        return false
    if atlas.get_value("atlas", "version") != 1 or growth.get_value("growth", "version") != 1:
        return false
    extent = xz_rect(atlas.get_value("atlas", "min"), atlas.get_value("atlas", "max"))
    for layer_name in atlas.get_value("atlas", "layers"):
        var layer := ConfigFile.new()
        if layer.load(ROOT + layer_name + ".toml") != OK:
            return false
        var names := layer.get_sections()
        names.sort()
        for key in names:
            var id := material(layer.get_value(key, "material"))
            for box in layer.get_value(key, "boxes"):
                brushes.append([xz_rect(box, box.slice(3)), box[1], box[4], id])
    for key in atlas.get_sections():
        var group := key.get_slice(".", 0)
        if group in ["volume", "district", "portal"]:
            var low: Array = atlas.get_value(key, "min")
            var high: Array = atlas.get_value(key, "max")
            if low[1] <= 0 and high[1] > 0:
                fixed.append(xz_rect(low, high))
        if group in ["site", "node", "portal"]:
            var v: Array = atlas.get_value(key, "destination" if group == "portal" else "position")
            fixed.append(Rect2i(v[0], v[2], 1, 1))
    for disc in growth.get_value("growth", "encounters"):
        var radius: int = disc[2]
        fixed.append(Rect2i(disc[0]-radius, disc[1]-radius, radius*2+1, radius*2+1))
    return true

func material(key: String) -> int:
    return manifest.get_value("material", key)

func xz_rect(a: Array, b: Array) -> Rect2i:
    return Rect2i(a[0], a[2], b[0]-a[0], b[2]-a[2])

func authored(origin: Vector2i) -> PackedByteArray:
    var voxels := PackedByteArray()
    voxels.resize(4096)
    # Coverage can reach past the atlas. Go supplies solid stone there
    # in both modes. A stone floor also prevents procedural growth.
    if not extent.has_point(origin):
        voxels.fill(material("stone"))
        return voxels
    var floor_id := material(atlas.get_value("atlas", "floor"))
    for i in 256:
        voxels[i] = floor_id
    var bounds := Rect2i(origin, Vector2i(16, 16))
    for row in brushes:
        var area: Rect2i = bounds.intersection(row[0])
        if not area.has_area():
            continue
        area.position -= origin
        for y in range(row[1], row[2]):
            for z in range(area.position.y, area.end.y):
                for x in range(area.position.x, area.end.x):
                    voxels[x + 16*z + 256*(y+1)] = row[3]
    return voxels

func generate(origin: Vector2i, seed: int) -> PackedByteArray:
    var voxels := authored(origin)
    var base := mix_word(mix_word((seed & MASK) ^ 0x9e3779b9) ^ ((seed >> 32) & MASK))
    var region := draw_word(base, origin.x >> 5, origin.y >> 5, 0x243f6a88) & 3
    var accent := material(["moss", "soil", "gravel", "sand"][region])
    for q in 4:
        var corner := Vector2i((q & 1) * 8, (q >> 1) * 8)
        var at := origin + corner
        if eligible(at, corner.x + 16*corner.y, voxels):
            populate(corner, draw_word(base, at.x, at.y, 0), accent, voxels)
    return voxels

func eligible(at: Vector2i, offset: int, voxels: PackedByteArray) -> bool:
    var area := Rect2i(at, Vector2i(8, 8))
    for reserve in fixed:
        if area.intersects(reserve):
            return false
    var grass := material("grass")
    for x in 8:
        for z in 8:
            var index := offset + x + 16*z
            if voxels[index] != grass:
                return false
            for y in range(1, 16):
                if voxels[index + y*256] != 0:
                    return false
    return true

func mix_word(word: int) -> int:
    var value := word & MASK
    for _i in 2:
        value = ((value ^ (value >> 16)) * 0x045d9f3b) & MASK
    return value ^ (value >> 16)

func draw_word(base: int, x: int, z: int, salt: int) -> int:
    return mix_word(mix_word(base ^ salt ^ x) ^ z)

func populate(corner: Vector2i, roll: int, accent: int, voxels: PackedByteArray) -> void:
    var center := corner + Vector2i(3 + ((roll >> 3) & 1), 3 + ((roll >> 4) & 1))
    var h := 4 + ((roll >> 5) & 3)
    var kind := roll & 7
    seen |= 1 << kind
    for z in range(-2, 3):
        for x in range(-2, 3):
            var d := maxi(absi(x), absi(z))
            if absi(x) + absi(z) == 4:
                continue
            var column := center.x + x + (center.y + z) * 16
            voxels[column] = accent
            for y in range(0, h + 2):
                var name := ""
                match kind:
                    3, 4:
                        if d == 0 and y < h:
                            name = "timber"
                        elif (h-2 <= y and y < h) or (y >= h and d <= 1):
                            name = "leaves"
                    5:
                        if d <= 1 and y == 0:
                            name = "slate"
                        elif d == 0 and y < h:
                            name = "limestone"
                        elif d == 0 and y == h:
                            name = "copper"
                    6:
                        if d <= 1 and (y < 2 or (x >= 0 and z >= 0 and y < h-1)):
                            name = "stone"
                    7:
                        if d <= 1 and y == 0:
                            name = "water"
                            voxels[column] = material(name)
                if name != "":
                    voxels[column + 256*(y+1)] = material(name)
