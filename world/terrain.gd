extends RefCounted

# World v1 orders local coordinates X first, then Z, then Y.
const Generator := preload("res://world/generator.gd")
const MANIFEST := "res://backend/voxilian/world.toml"
const EDGE := 16
const CELL := EDGE * 2
const RADIUS := 96
const REACH := RADIUS / CELL
const MAX_CELLS := (2 * REACH + 1) * (2 * REACH + 1)
const FLOOR_Y := -1
const VOLUME := EDGE * EDGE * EDGE

var materials: Dictionary[int, String] = {}
var chunks: Dictionary[Vector2i, PackedByteArray] = {}
var valid := false
var generator: Generator
var _atlas: Generator
var _preview: Dictionary[Vector2i, PackedByteArray] = {}
var _seed := 0
var center: Vector2i
var cells: Dictionary[Vector2i, bool] = {}
var revision := 0
var _incoming: Dictionary[Vector2i, Dictionary] = {}

static func cell_at_mm(pos: Vector3i) -> Vector2i:
    return Vector2i(floori(pos.x / (CELL * 1000.0)), floori(pos.z / (CELL * 1000.0)))

# Server coverage uses whole, half-open district cells, in X then Z order.
static func coverage(center: Vector2i) -> Array[Vector2i]:
    var atlas := ConfigFile.new()
    var cells: Array[Vector2i] = []
    if atlas.load("res://backend/voxilian/seed/world/atlas.toml") != OK:
        return cells
    var districts: Array[Rect2i] = []
    for section in atlas.get_sections():
        if section.begins_with("district."):
            var low: Array = atlas.get_value(section, "min")
            var high: Array = atlas.get_value(section, "max")
            var begin := Vector2i(low[0], low[2])
            var end := Vector2i(high[0], high[2])
            districts.append(Rect2i(begin / CELL, (end - begin) / CELL))
    for x in range(center.x - REACH, center.x + REACH + 1):
        for z in range(center.y - REACH, center.y + REACH + 1):
            var cell := Vector2i(x, z)
            var same := true
            for district in districts:
                if district.has_point(cell) != district.has_point(center):
                    same = false
                    break
            if same:
                cells.append(cell)
    return cells

func _init() -> void:
    var config := ConfigFile.new()
    if config.load(MANIFEST) != OK:
        return
    var required := {
        "format": {"version": 1, "chunk_encoding": 1, "classic": 0, "procedural": 1},
        "geometry": {"chunk_edge": EDGE, "cell_size": CELL, "floor_y": FLOOR_Y,
            "aoi_radius": RADIUS, "voxel_size": 1},
    }
    for section in required:
        for key in required[section]:
            if config.get_value(section, key, null) != required[section][key]:
                return
    for name in config.get_section_keys("material"):
        var id: int = config.get_value("material", name)
        if id < 0 or id > 255 or materials.has(id):
            return
        materials[id] = name
    valid = materials.get(0) == "air"

func decode_chunk(data: PackedByteArray) -> PackedByteArray:
    var voxels := PackedByteArray()
    if not valid or data.size() < 4 or data[0] != 1 or (data.size() - 1) % 3 != 0:
        return voxels
    if data.size() > 1 + 3 * VOLUME:
        return voxels
    voxels.resize(VOLUME)
    var at := 0
    var previous := -1
    for i in range(1, data.size(), 3):
        var count := data.decode_u16(i)
        var material := data[i + 2]
        if count == 0 or count > VOLUME - at or material == previous or not materials.has(material):
            return PackedByteArray()
        for index in range(at, at + count):
            voxels[index] = material
        at += count
        previous = material
    return voxels if at == VOLUME else PackedByteArray()

func put_chunk(cell: Vector2i, index: int, data: PackedByteArray) -> bool:
    if index < 0 or index >= 4:
        return false
    var key := cell * 2 + Vector2i(index & 1, index >> 1)
    if chunks.has(key):
        return false
    var voxels := decode_chunk(data)
    if voxels.is_empty():
        return false
    chunks[key] = voxels
    return true

# A confirmed jump can precede its classic 218 stream by several ticks.
# Bridge just the landing using the verified, authored v1 layout, with
# procedural growth disabled. These bytes never count toward a baseline.
func preview_landing(at: Vector3) -> void:
    if generator or cells.is_empty() or not valid:
        return
    if not _atlas:
        var candidate := Generator.new()
        var config := ConfigFile.new()
        if config.load(MANIFEST) != OK or not candidate.read_layout(config):
            return
        _atlas = candidate
    _preview.clear()
    var corner := Vector2i(roundi(at.x / EDGE), roundi(at.z / EDGE))
    for x in range(-3, 3):
        for z in range(-3, 3):
            var key := corner + Vector2i(x, z)
            if not chunks.has(key) and cells.has(chunk_cell(key)):
                _preview[key] = _atlas.authored(key * EDGE)
    revision += 1

func surfaces() -> Dictionary:
    return chunks if _preview.is_empty() else _preview.merged(chunks, true)

func chunk(key: Vector2i) -> PackedByteArray:
    return chunks[key] if chunks.has(key) else _preview.get(key, PackedByteArray())

# Unknown terrain is solid for walking but leaves its neighbour's faces visible.
func block_at(point: Vector3) -> int:
    var x := floori(point.x)
    var z := floori(point.z)
    var y := floori(point.y) - FLOOR_Y
    var key := Vector2i(floori(point.x / EDGE), floori(point.z / EDGE))
    if y < 0 or y >= EDGE:
        return -1
    var index := posmod(x, EDGE) + EDGE * (posmod(z, EDGE) + EDGE * y)
    if chunks.has(key):
        return chunks[key][index]
    return _preview[key][index] if _preview.has(key) else -1

# A live 203 can beat the coalescible owner 205 to the client. Hold only
# announced chunks until the authoritative center brings them into view.
static func chunk_cell(key: Vector2i) -> Vector2i:
    return Vector2i(key.x >> 1, key.y >> 1)

# The gateway determines the cell before rounding metres to millimetres.
# So the integer wire position can lie exactly on the upper boundary.
static func contains_mm(cell: Vector2i, pos: Vector3i) -> bool:
    var origin := cell * (CELL * 1000)
    return (pos.x >= origin.x and pos.x <= origin.x + CELL * 1000
        and pos.z >= origin.y and pos.z <= origin.y + CELL * 1000)

func procedural(seed: int) -> bool:
    generator = Generator.new()
    _seed = seed
    var config := ConfigFile.new()
    return valid and config.load(MANIFEST) == OK and generator.read_layout(config)

func track(pos: Vector3i) -> void:
    var next := cell_at_mm(pos)
    if not cells.is_empty():
        # A rounded 205 exactly on an edge admits two possible centers.
        # The outer row of 203 introductions resolves which side is live.
        for axis in 2:
            var value := pos.x if axis == 0 else pos.z
            if value % (CELL * 1000) != 0:
                continue
            var high := next[axis]
            if center[axis] == high - 1:
                next[axis] -= 1
            for cell in _incoming:
                if cell[axis] == high - 1 - REACH:
                    next[axis] = high - 1
                elif cell[axis] == high + REACH:
                    next[axis] = high
    track_cell(next)

func track_cell(next: Vector2i) -> void:
    if next == center and not cells.is_empty():
        return
    center = next
    cells.clear()
    for cell in coverage(center):
        cells[cell] = true
    for key in _preview.keys():
        if not cells.has(chunk_cell(key)):
            _preview.erase(key)
    for key in chunks.keys():
        if not cells.has(chunk_cell(key)):
            chunks.erase(key)
    for cell in _incoming:
        if cells.has(cell):
            chunks.merge(_incoming[cell])
            for key in _incoming[cell]:
                _preview.erase(key)
    _incoming.clear()
    if generator:
        for cell in cells:
            for index in 4:
                var key := cell * 2 + Vector2i(index & 1, index >> 1)
                if not chunks.has(key):
                    chunks[key] = generator.generate(key * EDGE, _seed)
    revision += 1

func announce(cell: Vector2i) -> void:
    if cells.has(cell) or _incoming.has(cell):
        return
    if _incoming.size() >= MAX_CELLS:
        _incoming.erase(_incoming.keys().front())
    _incoming[cell] = {}

func fragment(p: Dictionary) -> bool:
    if generator or p.chunk >= 4 or p.fragment != 0 or p.count != 1:
        return false
    var cell: Vector2i = p.cell
    if not cells.has(cell) and not _incoming.has(cell):
        return true
    var key := cell * 2 + Vector2i(p.chunk & 1, p.chunk >> 1)
    var data := decode_chunk(p.bytes)
    if data.is_empty():
        return false
    if cells.has(cell):
        if chunks.has(key):
            return chunks[key] == data
        _preview.erase(key)
        chunks[key] = data
        revision += 1
    else:
        _incoming[cell][key] = data
    return true
