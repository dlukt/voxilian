extends Camera3D

# The welcome scene is a small, local cutout of the actual town. No
# accounts, server handles or staged network data feed this camera.
const Terrain := preload("res://world/terrain.gd")
const Figure := preload("res://view/figure.gd")
const Part := preload("res://view/voxels.gd")
const State := preload("res://world/state.gd")

var traveler := Figure.new()
var _scarf := Part.new()
var _time := 0.0
var reduced_motion := false

func _ready() -> void:
    position = Vector3(8.9, 6.1, -9.6)
    look_at(Vector3(-11, 0.7, 1))
    add_child(traveler)
    traveler.top_level = true
    traveler.position = Vector3(5.55, 4, -9.55)
    traveler.rotation.y = 2.49
    traveler.build({"kind": State.PLAYER, "proto": 0}, 4)
    _equipment()
    get_viewport().size_changed.connect(_fit)
    _fit()

func _fit() -> void:
    var size := get_viewport().get_visible_rect().size
    fov = clampf(rad_to_deg(2 * atan2(0.9 * size.y, size.x)), 56, 112)

func _equipment() -> void:
    var pack := Part.new()
    traveler.add_child(pack)
    # Bedroll, straps and brass edging.
    pack.box(0, 22.2, 6.0, 11, 3.8, 3.8, "477464")
    pack.box(0, 22.2, 6.0, 11.5, 2.3, 2.3, "91b270")
    for s in [-1, 1]:
        pack.box(s * 3.3, 22.2, 6.0, 1.15, 4.1, 4.1, "653939")
        pack.box(s * 3.3, 16.8, 6.8, 0.85, 6.1, 1.1, "914727")
        pack.box(s * 2.9, 27, 4.5, 2, 4.0, 1, "482632")
    pack.box(0, 32, 0, 11, 1.4, 10, "a9322d")
    pack.box(0, 33.3, 0, 10.5, 1.3, 9.5, "ef7043")
    pack.box(0, 34, 0, 9, 3, 9, "4c2b33")
    pack.box(2, 36, 0, 6, 2, 6, "4c2b33")
    pack.box(4.5, 37, 1.5, 3, 2, 4, "4c2b33", -0.5)
    pack.box(0, 25, 0, 12, 2.5, 11, "de442b")
    pack.box(-6.5, 13, 3.5, 3, 16, 3, "203354", 0.22)
    pack.box(-8, 21, 3.5, 5, 1.5, 5, "f3b84d", 0.22)
    pack.box(-9, 25, 3.5, 2, 7, 2, "512b2d", 0.22)
    pack.box(-10, 29, 3.5, 2.8, 2, 2.8, "ffcb6b", 0.22)
    pack.build()
    traveler.add_child(_scarf)
    _scarf.position = Vector3(4, 25, 5.4) * Part.UNIT
    _scarf.box(4, 0, 0, 9, 3.2, 1.3, "ee5635", 0.10)
    _scarf.box(12, 1, 0, 8, 3.4, 1.3, "f7773c", 0.16)
    _scarf.box(17, 1, 0, 4, 3, 1.3, "f25a28", -0.2)
    _scarf.box(19, 0, 0, 2.5, 1.5, 1.3, "ffb154", -0.2)
    _scarf.build()

func terrain() -> Terrain:
    var map := Terrain.new()
    if map.procedural(0):
        for x in range(-3, 2):
            for z in range(-2, 3):
                var key := Vector2i(x, z)
                # This camera never turns. Omit the back of the diorama.
                var middle := Vector3(x + 0.5, 0, z + 0.5) * Terrain.EDGE
                if is_position_behind(middle):
                    continue
                map.chunks[key] = map.generator.generate(key * Terrain.EDGE, 0)
    return map

func _process(delta: float) -> void:
    if current and not reduced_motion:
        _time += delta
        traveler.pose(_time, sin(_time * 1.5) * 0.045)
        _scarf.rotation.z = sin(_time * 3.4) * 0.053
        _scarf.rotation.y = -0.16 - cos(_time * 1.5) * 0.10
