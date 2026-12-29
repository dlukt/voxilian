extends "res://view/voxels.gd"

const TINT := ["", "e5f6ff", "ffbc57", "ff7c54", "96bcff", "cab4e4", "a091fd", "dc85ba", "75ecbb"]
var _age := 0.0
var _inwards := false

func place(id: int, at: Vector3) -> void:
    position = at
    _inwards = id == 4
    for i in 9:
        var a := TAU * i / 9
        var r := 8 if i % 2 else 12
        box(r * cos(a), (i % 3 - 1) * 5, r * sin(a), 1.5, 3.5, 1.5, TINT[id], a)
    build()
    cast_shadow = GeometryInstance3D.SHADOW_CASTING_SETTING_OFF

func _process(delta: float) -> void:
    _age += delta
    if _age >= 0.34:
        queue_free()
        return
    var t := _age / 0.34
    position.y += delta * 0.6
    scale = Vector3.ONE * (1.0 - t if _inwards else 0.22 + 0.78 * t)
    rotation.y = t * 1.3
