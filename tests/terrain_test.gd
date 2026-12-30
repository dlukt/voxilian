extends RefCounted

const Terrain := preload("res://world/terrain.gd")
const FIXTURE := "res://testdata/world/chunk_v1.hex"

func test_classic_chunk() -> bool:
    var terrain := Terrain.new()
    var bytes := FileAccess.get_file_as_string(FIXTURE).strip_edges().hex_decode()
    var voxels := terrain.decode_chunk(bytes)
    if voxels.size() != 4096:
        return false
    for i in voxels.size():
        var expected := 0
        if i < 256:
            expected = 1
        elif i == 259 or i == 260:
            expected = 9
        elif i == 511:
            expected = 10
        if voxels[i] != expected:
            return false
    return true

func test_non_canonical_chunks_are_rejected() -> bool:
    var terrain := Terrain.new()
    for bad in ["", "02001000", "010010ff", "01ff0f01", "01011001",
            "01000001001000", "01000801000801", "0100100100", "01001001010000"]:
        if not terrain.decode_chunk(bad.hex_decode()).is_empty():
            push_error("Accepted invalid terrain %s" % bad)
            return false
    return true

func test_floor_negative_coordinates_before_chunk_lookup() -> bool:
    var terrain := Terrain.new()
    var bytes := FileAccess.get_file_as_string(FIXTURE).strip_edges().hex_decode()
    if not terrain.put_chunk(Vector2i(-2, 3), 3, bytes):
        return false
    return (terrain.block_at(Vector3(-45, 0, 112)) == 9
        and terrain.block_at(Vector3(-45.01, 0, 112)) == 0
        and terrain.block_at(Vector3(-33, 0, 127)) == 10
        and terrain.block_at(Vector3(-48, -0.01, 112)) == 1
        and terrain.block_at(Vector3(-32, 0, 112)) == -1
        and not terrain.put_chunk(Vector2i(-2, 3), 3, bytes)
        and not terrain.put_chunk(Vector2i.ZERO, 4, bytes))

func test_only_exposed_faces_are_batched() -> bool:
    var terrain := Terrain.new()
    var bytes := FileAccess.get_file_as_string(FIXTURE).strip_edges().hex_decode()
    terrain.put_chunk(Vector2i(-2, 3), 3, bytes)
    var mesh := preload("res://view/chunk_mesh.gd").build(terrain, Vector2i(-3, 7))
    # 576 floor faces minus three covered ones, plus eight planks and five timber.
    return (mesh.get_surface_count() == 1
        and area(mesh) == 586
        and mesh.get_aabb().size == Vector3(16, 2, 16))

func test_announced_edge_disambiguates_positions_rounded_to_zero() -> bool:
    var map := Terrain.new()
    map.track_cell(Vector2i(-3, 0))
    for x in range(-6, 1):
        map.announce(Vector2i(x, -4))
    # Walking east from z=0 can produce a tiny negative Z in double precision.
    # A 205 still says zero mm, but the server has subscribed us to row -4.
    for i in 3:
        map.track(Vector3i(-80000 + 175 * i, 0, 0))
        if map.center != Vector2i(-3, -1):
            return false
    for x in range(-6, 1):
        map.announce(Vector2i(x, 3))
    map.track(Vector3i(-79000, 0, 0))
    return map.center == Vector2i(-3, 0)

func test_flat_chunk_is_six_quads_with_the_same_surface_area() -> bool:
    var terrain := Terrain.new()
    var bytes := PackedByteArray([1, 0, 1, 1, 0, 15, 0])
    if not terrain.put_chunk(Vector2i.ZERO, 0, bytes):
        return false
    var mesh := preload("res://view/chunk_mesh.gd").build(terrain, Vector2i.ZERO)
    return mesh.surface_get_array_index_len(0) == 36 and area(mesh) == 576

static func area(mesh: ArrayMesh) -> float:
    var vertices := mesh.get_faces()
    var total := 0.0
    for i in range(0, vertices.size(), 3):
        var a := vertices[i + 1] - vertices[i]
        var b := vertices[i + 2] - vertices[i]
        total += a.cross(b).length() * 0.5
    return total

func test_rectangles_match_voxels_on_both_sides_of_every_seam() -> bool:
    var terrain := Terrain.new()
    if not terrain.procedural(-1):
        return false
    for z in range(-2, 2):
        for x in range(-2, 2):
            var key := Vector2i(x, z)
            terrain.chunks[key] = terrain.generator.generate(key * Terrain.EDGE, -1)
    for key in [Vector2i(-1, -1), Vector2i.ZERO, Vector2i(1, 0), Vector2i(-1, 1)]:
        if not _matches(terrain, key):
            return false
    return true

static func _matches(terrain: Terrain, key: Vector2i) -> bool:
    var builder := preload("res://view/chunk_mesh.gd")
    var offset := builder.origin(key)
    var expected := {}
    for i in Terrain.VOLUME:
        var mat := terrain.chunks[key][i]
        if mat == 0:
            continue
        var voxel := Vector3(i % 16, i / 256, (i / 16) % 16)
        for normal: Vector3 in builder.NORMALS:
            if terrain.block_at(offset + voxel + normal) <= 0:
                # A doubled integer face center identifies a unit square.
                expected[Vector3i(2 * voxel + Vector3.ONE + normal)] = [normal, mat]
    var mesh := builder.build(terrain, key)
    if mesh.get_surface_count() == 0:
        return expected.is_empty()
    var arrays := mesh.surface_get_arrays(0)
    var vertices: PackedVector3Array = arrays[Mesh.ARRAY_VERTEX]
    for i in range(0, vertices.size(), 4):
        var u := vertices[i + 1] - vertices[i]
        var v := vertices[i + 3] - vertices[i]
        var normal := v.cross(u).normalized()
        var material := roundi(arrays[Mesh.ARRAY_COLOR][i].a * 255)
        if normal.dot(arrays[Mesh.ARRAY_NORMAL][i]) < 0.99:
            return false
        for row in roundi(v.length()):
            for col in roundi(u.length()):
                var face := Vector3i(2 * vertices[i] + u.normalized() * (2 * col + 1)
                    + v.normalized() * (2 * row + 1))
                if expected.get(face) != [normal, material]:
                    return false
                expected.erase(face)
    return expected.is_empty()

func test_v1_atlas_exterior_matches_server_stone() -> bool:
    var terrain := Terrain.new()
    if not terrain.procedural(-1):
        return false
    for origin in [Vector2i(-592, 0), Vector2i(576, 0), Vector2i(0, -272), Vector2i(0, 256)]:
        if terrain.generator.authored(origin).count(4) != 4096:
            return false
        if terrain.generator.generate(origin, -1).count(4) != 4096:
            return false
    # The outer row of a valid mainland view can cross the atlas edge.
    terrain.track_cell(Vector2i(0, -8))
    return terrain.block_at(Vector3(0, 0, -257)) == 4
