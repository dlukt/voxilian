extends RefCounted

const Terrain := preload("res://world/terrain.gd")
const WorldView := preload("res://view/world_view.gd")
const State := preload("res://world/state.gd")
const RAW := "res://testdata/world/chunk_v1.hex"

func test_mesh_queue_drops_departed_terrain_and_repairs_neighbor_edges() -> bool:
    var main := preload("res://app/main.tscn").instantiate()
    Engine.get_main_loop().root.add_child(main)
    var view: WorldView = main.view
    main.player.leave()
    view.clear()
    var state := State.new()
    var map := state.terrain
    var raw := FileAccess.get_file_as_string(RAW).strip_edges().hex_decode()
    map.track(Vector3i.ZERO)
    map.put_chunk(Vector2i.ZERO, 0, raw)
    view.display(map, Vector3.ZERO)
    var before := preload("res://tests/terrain_test.gd").area((view.ground.get_child(0) as MeshInstance3D).mesh)
    var p := {"cell": Vector2i.ZERO, "chunk": 1, "fragment": 0, "count": 1, "bytes": raw}
    map.fragment(p)
    view.sync(state)
    for i in 4:
        view._process(0.1)
    var after := preload("res://tests/terrain_test.gd").area((view.ground.get_child(0) as MeshInstance3D).mesh)
    var ok := before - after == 16 and view.ground.get_child_count() == 2
    for i in 14:
        map.track(Vector3i.ZERO)
        map.fragment(p)
        view.sync(state)
        map.track(Vector3i(-224000, 0, 0))
        view.sync(state)
        ok = ok and view.ground.get_child_count() == 0 and view._queue.is_empty()
    main.free()
    return ok

func test_classic_landing_is_immediate_and_replaced_by_streamed_chunks() -> bool:
    var main := preload("res://app/main.tscn").instantiate()
    Engine.get_main_loop().root.add_child(main)
    main._start(true)
    var view: WorldView = main.view
    var map := Terrain.new()
    map.track(Vector3i.ZERO)
    view.display(map, Vector3.ZERO)
    main.player.enter(map, Vector3.ZERO, 0, 0, true)
    var landing := Vector3(-224, 0, 0)
    map.track(Vector3i(-224000, 0, 0))
    main.player.relocate(landing)
    var key := Vector2i(-14, 0)
    var ok := (map.chunks.is_empty() and view._built.has(key)
        and map.block_at(landing) == 0 and map.block_at(landing + Vector3.DOWN) == 5)
    # A changed authoritative surface supersedes the visual prediction.
    var p := {"cell": Vector2i(-7, 0), "chunk": 0, "fragment": 0, "count": 1,
        "bytes": PackedByteArray([1, 0, 16, 4])}
    ok = ok and map.fragment(p) and map.block_at(landing) == 4
    map.track(Vector3i.ZERO)
    view._process(0.1)
    ok = ok and map.block_at(landing) == -1 and not view._built.has(key)
    main.free()
    return ok
