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
    var key := "portal.west_gate"
    var low := point(portals.get_value(key, "min"))
    var high := point(portals.get_value(key, "max"))
    var gate := AABB(low, high - low)
    check(contains(gate, low) and contains(gate, Vector3(-17.01, 2, -3)), "inside")
    check(not contains(gate, Vector3(-17, 0, -2)), "exclusive edge")
    check(point(portals.get_value(key, "destination")) == Vector3(-306, 0, 7), "destination")
    if failed:
        quit(1)
        return
    print("world manifest and portal vectors passed")
    quit()

func point(v: Array) -> Vector3:
    return Vector3(v[0], v[1], v[2])

# Godot includes the far plane in AABB.has_point. Match the server
# exactly where one trigger ends and another can begin.
func contains(box: AABB, p: Vector3) -> bool:
    return box.has_point(p) and p.x < box.end.x and p.y < box.end.y and p.z < box.end.z
