extends RefCounted

const Terrain := preload("res://world/terrain.gd")
const N := Terrain.EDGE
const NORMALS := [Vector3.UP, Vector3.DOWN, Vector3.LEFT, Vector3.RIGHT, Vector3.FORWARD, Vector3.BACK]
const UVS := [Vector2.ZERO, Vector2.RIGHT, Vector2.ONE, Vector2.DOWN]

# The palette belongs to the view. Terrain stores only server material IDs.
const PALETTE := {
    "grass": "679f54", "sand": "e5c084", "soil": "926348", "stone": "87919b",
    "slate": "52637a", "brick": "b66149", "cobble": "a9a29b", "water": "39a2bb",
    "planks": "c18148", "timber": "895338", "leaves": "49895b", "reed": "b7ad4d",
    "canvas": "f1d7a4", "terracotta": "c56241", "copper": "df9453", "glass": "91cfdb",
    "snow": "e1f4f4", "ice": "afd3f0", "basalt": "534b5c", "ash": "887677",
    "ember": "fb8054", "obsidian": "403b54", "crystal": "6ce1de", "portal": "af77e5",
    "limestone": "e1cba5", "moss": "628852", "iron": "617481", "cloth": "9b5051",
    "clay": "c48466", "gravel": "998d81", "shingle": "476585",
}

static func origin(key: Vector2i) -> Vector3:
    return Vector3(key.x * N, Terrain.FLOOR_Y, key.y * N)

const PLANE := N * N
const VOLUME := PLANE * N

# Layout for each axis is [face][plane][row][column]. Only the four
# horizontal borders need a lookup outside this chunk. A zero is a hidden face.
static func build(terrain: Terrain, key: Vector2i) -> ArrayMesh:
    var blocks := terrain.chunk(key)
    var west := terrain.chunk(key + Vector2i.LEFT)
    var east := terrain.chunk(key + Vector2i.RIGHT)
    var north := terrain.chunk(key + Vector2i.UP)
    var south := terrain.chunk(key + Vector2i.DOWN)
    var masks := PackedByteArray()
    masks.resize(VOLUME * 6)
    var active := PackedByteArray()
    active.resize(N * 6)
    for i in blocks.size():
        var id := blocks[i]
        if not id:
            continue
        var x := i % N
        var y := i / PLANE
        var z := (i / N) % N
        if y == N - 1 or not blocks[i + PLANE]:
            masks[i] = id
            active[y] = 1
        if y == 0 or not blocks[i - PLANE]:
            masks[VOLUME + i] = id
            active[N + y] = 1
        var across_x := x * PLANE + y * N + z
        if (x != 0 and not blocks[i - 1]) or (x == 0 and (west.is_empty() or not west[i + N - 1])):
            masks[2 * VOLUME + across_x] = id
            active[2 * N + x] = 1
        if (x != N - 1 and not blocks[i + 1]) or (x == N - 1 and (east.is_empty() or not east[i - N + 1])):
            masks[3 * VOLUME + across_x] = id
            active[3 * N + x] = 1
        var across_z := z * PLANE + y * N + x
        if (z != 0 and not blocks[i - N]) or (z == 0 and (north.is_empty() or not north[i + PLANE - N])):
            masks[4 * VOLUME + across_z] = id
            active[4 * N + z] = 1
        if (z != N - 1 and not blocks[i + N]) or (z == N - 1 and (south.is_empty() or not south[i - PLANE + N])):
            masks[5 * VOLUME + across_z] = id
            active[5 * N + z] = 1
    var batch := Batch.new()
    for layer in active.size():
        if active[layer]:
            batch.rectangles(masks, layer, terrain.materials)
    return batch.finish()

class Batch:
    var vertices := PackedVector3Array()
    var normals := PackedVector3Array()
    var colors := PackedColorArray()
    var indices := PackedInt32Array()

    # Greedily combine only coplanar faces of the same material. World-space
    # shading keeps the texture density independent of the rectangle size.
    func rectangles(mask: PackedByteArray, layer: int, materials: Dictionary) -> void:
        var base := layer * PLANE
        for row in N:
            for column in N:
                var start := base + row * N + column
                var id := mask[start]
                if not id:
                    continue
                var width := 1
                while column + width < N and mask[start + width] == id:
                    width += 1
                var height := 1
                while row + height < N:
                    var end := start + height * N
                    var run := 0
                    while run < width and mask[end + run] == id:
                        run += 1
                    if run < width:
                        break
                    height += 1
                for y in height:
                    for x in width:
                        mask[start + y * N + x] = 0
                var ink := Color(PALETTE.get(materials[id], "ff00ff"))
                ink.a = float(id) / 255.0
                quad(layer, column, row, width, height, ink)

    func quad(layer: int, x: int, y: int, w: int, h: int, color: Color) -> void:
        var normal: Vector3 = NORMALS[layer / N]
        var offset := layer % N + 0.5
        var a := x + w * 0.5
        var b := y + h * 0.5
        var center := Vector3(a, b, offset)
        if normal.y:
            center = Vector3(a, offset, b)
        elif normal.x:
            center = Vector3(offset, b, a)
        center += normal * 0.5
        # The two in-plane axes wind clockwise when viewed from outside.
        var u := Vector3.RIGHT if normal.x == 0.0 else Vector3.BACK
        var v := u.cross(normal)
        var first := vertices.size()
        for corner: Vector2 in UVS:
            vertices.append(center + u * ((corner.x - 0.5) * w) + v * ((corner.y - 0.5) * h))
            normals.append(normal)
            colors.append(color)
        for index in [0, 1, 2, 0, 2, 3]:
            indices.append(first + index)

    func finish() -> ArrayMesh:
        var mesh := ArrayMesh.new()
        if not vertices.is_empty():
            var arrays := []
            arrays.resize(Mesh.ARRAY_MAX)
            arrays[Mesh.ARRAY_VERTEX] = vertices
            arrays[Mesh.ARRAY_NORMAL] = normals
            arrays[Mesh.ARRAY_COLOR] = colors
            arrays[Mesh.ARRAY_INDEX] = indices
            mesh.add_surface_from_arrays(Mesh.PRIMITIVE_TRIANGLES, arrays)
        return mesh
