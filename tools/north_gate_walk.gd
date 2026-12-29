extends "res://tools/world_preview.gd"

# Only the North Gate fixture has this route. Keep the general draft
# walkthrough usable with other pins, terrain and building layouts.
const STOPS := [Vector2i(0, -26), Vector2i(0, -31), Vector2i(7, -31), Vector2i(9, -31)]

func _verify() -> bool:
    if not super() or pins.size() < STOPS.size() or not _check_movement():
        return false
    for i in STOPS.size():
        if _xz(pins[i].position) != STOPS[i]:
            push_error("North Gate stop %s moved or changed order." % "ABCD"[i])
            return false
    _jump(STOPS[0], "North gate")
    var origin := Vector3(0.5, 0, -25.5)
    if client.player.position != origin or not _check_plan():
        return false

    # Walking covers 0.175 m per tick. Start once at A and use the actual
    # offline controls for the entire return trip, including the failed step.
    Input.action_press("move_forward")
    var passed := _round_trip()
    Input.action_release("move_forward")
    if not passed or not client.player._feet.is_equal_approx(origin):
        push_error("North Gate walk failed at %s." % client.player._feet)
        return false
    print("North Gate OK — A → B → C → D, blocked at (10, -31), D → C → B → A")
    return true

func _check_movement() -> bool:
    var file := FileAccess.get_file_as_string("res://testdata/world/north_gate_movement.json")
    var vectors: Variant = JSON.parse_string(file)
    if not vectors is Array or vectors.size() != 20 or Move.TICKS != 20:
        return false
    for v: Dictionary in vectors:
        var feet := Vector3(v.start[0], 0, v.start[1])
        if not _cover(Vector2i(floori(feet.x), floori(feet.z))) or terrain.block_at(feet) != 0:
            return false
        for tick in int(v.ticks):
            feet = Move.step(terrain, feet, int(v.held), int(v.yaw), v.run != 0 and v.allow)
        var cell := Terrain.cell_at_mm(Vector3i((feet * 1000).floor()))
        # Godot Vector3 stores single-precision components. Keep the error below 0.1 mm.
        if feet.distance_to(Vector3(v.end[0], 0, v.end[1])) > 0.0001 or cell != Vector2i(v.cell[0], v.cell[1]):
            push_error("Movement %s ended at %s in %s" % [v.name, feet, cell])
            return false
    print("North Gate movement OK — %d cases" % vectors.size())
    return true

func _round_trip() -> bool:
    if not _walk(0, 29, STOPS[1]) or not _walk(1, 40, STOPS[2]) or not _walk(1, 14, STOPS[3]):
        return false
    var limit := client.player._feet
    if limit.x < 9.9 or not _walk(1, 4, STOPS[3]) or client.player._feet != limit:
        return false
    return _walk(3, 14, STOPS[2]) and _walk(3, 40, STOPS[1]) and _walk(2, 29, STOPS[0])

func _walk(quarter_turns: int, ticks: int, target: Vector2i) -> bool:
    client.player.rotation.y = -quarter_turns * PI / 2.0
    for tick in ticks:
        client.player._physics_process(1.0 / Move.TICKS)
    var feet := client.player._feet
    return Vector2i(floori(feet.x), floori(feet.z)) == target

func _check_plan() -> bool:
    # A, the fork and the entire approach fit in the loaded neighbourhood.
    for z in range(-84, -24):
        for x in range(-5, 0):
            if not _expect(x, z, "air"):
                return false
    for z in range(-35, -27):
        if not _expect(4, z, "timber" if z in [-35, -28] else "air"):
            return false
    for x in [3, 4, 5]:
        if not _expect(x, -31, "air"):
            return false
    for z in range(-33, -29):
        if not _expect(10, z, "planks"):
            return false
    return true

func _expect(x: int, z: int, expected: String) -> bool:
    var actual: String = terrain.materials.get(terrain.block_at(Vector3(x + 0.5, 0, z + 0.5)), "unknown")
    if actual != expected:
        push_error("North Gate (%d, %d) expected %s, got %s." % [x, z, expected, actual])
        return false
    return true
