extends Node3D

const Move := preload("res://world/movement.gd")
const State := preload("res://world/state.gd")
const Catalog := preload("res://world/catalog.gd")
const Figure := preload("res://view/figure.gd")

var reduced_motion := false
var _from: Vector3
var _to: Vector3
var _stride := 0.0
var _swing := 0.0
var _phase := 0.0
var _figure: Figure
var _label := Label3D.new()
var _look := {}
var _selected := false
var _shadow := MeshInstance3D.new()

func setup(entry: Dictionary) -> void:
    _to = Vector3(entry.pos) / 1000.0
    position = _to
    _phase = entry.entity * 0.87
    _label.billboard = BaseMaterial3D.BILLBOARD_ENABLED
    _label.font_size = 48
    _label.outline_size = 12
    _label.fixed_size = true
    _label.pixel_size = 0.00094
    _label.outline_modulate = Color("122230")
    add_child(_label)
    var disc := CylinderMesh.new()
    disc.top_radius = 0.43
    disc.bottom_radius = 0.43
    disc.height = 0.003
    disc.radial_segments = 12
    var ink := StandardMaterial3D.new()
    ink.shading_mode = BaseMaterial3D.SHADING_MODE_UNSHADED
    ink.transparency = BaseMaterial3D.TRANSPARENCY_ALPHA
    ink.albedo_color = Color(0.055, 0.04, 0.09, 0.29)
    disc.material = ink
    _shadow.mesh = disc
    _shadow.position.y = 0.004
    _shadow.cast_shadow = GeometryInstance3D.SHADOW_CASTING_SETTING_OFF
    _shadow.visibility_range_end = 24
    add_child(_shadow)

func sync(entry: Dictionary, look: Dictionary, selected: bool, observer: Vector3) -> void:
    _from = _to
    _to = Vector3(entry.pos) / 1000.0
    var offset := observer - _to
    if look.kind == State.NPC and offset.length_squared() < 36.0:
        rotation.y = -atan2(offset.x, -offset.z)
    else:
        rotation.y = -entry.angle * TAU / Move.TURN
    if _look != look or selected != _selected:
        if (_figure == null or _look.kind != look.kind or _look.proto != look.proto
                or _look.get("traveler") != look.get("traveler")):
            if _figure:
                _figure.free()
            _figure = Figure.new()
            add_child(_figure)
            _figure.build(look, entry.entity)
        _look = look
        _selected = selected
        _tag()
    visible = not (look.flags & 1) and not (Catalog.height(look.kind, look.proto) >= 1.6
        and absf(offset.x) < 0.47 and absf(offset.z) < 0.47 and absf(offset.y) < 1.65)

func _tag() -> void:
    var height := Catalog.height(_look.kind, _look.proto)
    _label.position.y = height + 0.26
    var size := 0.57 if _look.kind == State.DROP else 1.0
    _shadow.scale = Vector3(size, 1, size * 0.84)
    var prefix := ""
    var color := "d3eeff"
    match _look.kind:
        State.NPC: color = "ffe398"
        State.HOSTILE:
            prefix = "!  "
            color = "ffab91"
        State.DROP, State.NODE:
            prefix = "+  "
            color = "8df3ce"
        State.WALL, State.RIFT: color = "d1b3ff"
    if _look.flags & 2:
        prefix += "Detected · "
        color = "b3f4ff"
    if _look.flags & 4:
        prefix += "Evil · "
        color = "f788ae"
    if _look.flags & 8:
        prefix += "Good · "
        color = "ffffb4"
    _label.modulate = Color(color)
    _label.text = prefix + Catalog.entity(_look)
    _label.visibility_range_end = 10.0 if _look.kind == State.NPC else 7.5
    # A kill can leave several items on the same spot. Show one compact
    # marker there. The crosshair and Nearby list still name each item.
    _label.visible = _selected or _look.kind != State.CARCASS
    if _look.kind == State.DROP and not _selected:
        _label.text = "+"
    if _selected:
        _label.text = "›  " + _label.text + "  ‹"
        _label.visibility_range_end = 48.0

func _process(delta: float) -> void:
    var next := _from.lerp(_to, Engine.get_physics_interpolation_fraction())
    var travel := position.distance_to(next)
    position = next
    if not visible or _figure == null:
        return
    _phase += delta
    _stride += travel * TAU / 1.65
    _swing = move_toward(_swing, 0.54 if travel > 0 else 0.0, delta * 5.0)
    _figure.pose(0.0 if reduced_motion else _phase, sin(_stride) * _swing)
