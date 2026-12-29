extends RefCounted

const Terrain := preload("res://world/terrain.gd")
const Move := preload("res://world/movement.gd")
const START := Vector3(-44.5, 0, 116.5)

func _island() -> Terrain:
    var terrain := Terrain.new()
    var bytes := FileAccess.get_file_as_string("res://testdata/world/chunk_v1.hex")
    terrain.put_chunk(Vector2i(-2, 3), 3, bytes.strip_edges().hex_decode())
    return terrain

func test_walk_run_yaw_and_stop() -> bool:
    var terrain := _island()
    var walk := Move.step(terrain, START, Move.FORWARD, 0, false)
    var run := Move.step(terrain, START, Move.FORWARD, 1024, true)
    var diagonal := Move.step(terrain, START, Move.FORWARD | Move.RIGHT, 0, true)
    return (Engine.physics_ticks_per_second == 20
        and walk.is_equal_approx(START + Vector3.FORWARD * 0.175)
        and run.is_equal_approx(START + Vector3.RIGHT * 0.35)
        and absf(START.distance_to(diagonal) - 0.35) < 0.00001
        and diagonal.x > START.x and diagonal.z < START.z
        and Move.step(terrain, walk, 0, 197, true) == walk
        and Move.step(terrain, walk, Move.BACK | Move.FORWARD, 0, true) == walk
        and Move.step(terrain, walk, Move.LEFT | Move.RIGHT, 2130, false) == walk)

func test_walk_around_planks_and_stop_at_unloaded_terrain() -> bool:
    var terrain := _island()
    var at := Vector3(-44.5, 0, 113.25)
    # First half of a run tick is clear. The next 0.175 m would enter a plank.
    at = Move.step(terrain, at, Move.FORWARD, 0, true)
    if not at.is_equal_approx(Vector3(-44.5, 0, 113.075)):
        return false
    for i in 4:
        at = Move.step(terrain, at, Move.LEFT, 0, false)
    for i in 10:
        at = Move.step(terrain, at, Move.FORWARD, 0, true)
    return at.x < -45.0 and at.z >= 112.0 and at.z < 112.175
