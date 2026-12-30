extends SceneTree

const MANIFEST := "res://backend/voxilian/world.toml"

var failed := false

func check(value: bool, detail: String) -> void:
    if not value:
        push_error(detail)
        failed = true
        return

func _init() -> void:
    var manifest := ConfigFile.new()
    check(manifest.load(MANIFEST) == OK, "world manifest")
    check(manifest.get_value("geometry", "chunk_edge") == 16, "chunk edge")
    check(manifest.get_value("geometry", "cell_size") == 32, "cell edge")
    check(manifest.get_value("geometry", "aoi_radius") == 96, "sight")
    check(manifest.get_value("geometry", "floor_y") == -1, "floor")
    check(manifest.get_value("volume", "interior") == 1024, "interior bit")
    check(manifest.get_value("material", "air") == 0, "air")
    check(manifest.get_value("format", "version") == 1, "version")
    var portals := ConfigFile.new()
    check(portals.load("res://testdata/world/portal.toml") == OK, "portal table")
    var targets := {"portal.west_gate": Vector3(-306, 0, 7), "portal.east_gate": Vector3(-15, 0, -2)}
    check(portals.get_sections().size() == targets.size(), "portal count")
    for key in targets:
        var low := point(portals.get_value(key, "min"))
        var high := point(portals.get_value(key, "max"))
        var gate := AABB(low, high - low)
        check(contains(gate, low) and contains(gate, high - Vector3.ONE * 0.001), "inside")
        for axis in 3:
            var sample := low
            sample[axis] -= 0.001
            check(not contains(gate, sample), "below minimum")
            sample[axis] = high[axis]
            check(not contains(gate, sample), "exclusive edge")
        check(point(portals.get_value(key, "destination")) == targets[key], "destination")
    check_chunk(manifest)
    check_atlas(manifest)
    var parity := preload("res://testdata/world/procedural.gd").new()
    check(parity.verify(manifest) == 88, "procedural chunk parity")
    if failed:
        quit(1)
        return
    print("world manifest, portal, chunk and 88 generated terrain vectors passed")
    quit()

func point(v: Array) -> Vector3:
    return Vector3(v[0], v[1], v[2])

# Godot includes the far plane in AABB.has_point. Match the server
# exactly where one trigger ends and another can begin.
func contains(box: AABB, p: Vector3) -> bool:
    return box.has_point(p) and p.x < box.end.x and p.y < box.end.y and p.z < box.end.z

func check_atlas(manifest: ConfigFile) -> void:
    var root := "res://backend/voxilian/seed/world/"
    var atlas := ConfigFile.new()
    check(atlas.load(root + "atlas.toml") == OK, "world atlas")
    var home: String = atlas.get_value("atlas", "home")
    check(point(atlas.get_value("site." + home, "position")) == Vector3.ZERO, "home")
    for layer_name in atlas.get_value("atlas", "layers"):
        var layer := ConfigFile.new()
        check(layer.load(root + layer_name + ".toml") == OK, layer_name)
        var brushes := layer.get_sections()
        brushes.sort()
        check(brushes.size() > 0, layer_name)
        for brush in brushes:
            var mat: String = layer.get_value(brush, "material")
            check(manifest.has_section_key("material", mat), mat)
            for box in layer.get_value(brush, "boxes"):
                check(box.size() == 6 and box[0] < box[3] and box[1] < box[4] and box[2] < box[5], brush)

func check_chunk(manifest: ConfigFile) -> void:
    var raw := FileAccess.get_file_as_string("res://testdata/world/chunk_v1.hex")
    var bytes := raw.strip_edges().hex_decode()
    if bytes.is_empty():
        check(false, "chunk fixture not found")
        return
    check(bytes[0] == manifest.get_value("format", "chunk_encoding"), "encoding")
    var terrain := preload("res://world/terrain.gd").new()
    var result := terrain.decode_chunk(bytes)
    check(result.size() == 4096, "voxel count")
    var cell := Vector2i(-2, 3)
    var idx := 3
    var first := Vector3i(32 * cell.x + 16 * (idx & 1), -1, 32 * cell.y + 16 * (idx >> 1))
    var local := Vector3i(-45, 0, 112) - first
    var offset := local.x + 16 * local.z + 256 * local.y
    check(offset == 259, "negative cell offset")
    for j in result.size():
        var name := "air"
        if j < 256:
            name = "grass"
        elif j == offset or j == offset + 1:
            name = "planks"
        elif j == 511:
            name = "timber"
        check(result[j] == manifest.get_value("material", name), "wrong material")
