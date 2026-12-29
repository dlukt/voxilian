extends "res://view/voxels.gd"

const State := preload("res://world/state.gd")
const Catalog := preload("res://world/catalog.gd")
const REST := Vector3(0, 0, -1.85)
const GUARD := Vector3(-0.49, -0.38, 0.36)
const IRON := "364365"
const STEEL := "7392b3"
const EDGE := "dceef2"
const GOLD := "ffc25f"
const COPPER := "b56939"
const WOOD := "663832"
const HIDE_HAND := 1 | 32 | 128 # invisible, feigning death, morphed

var enabled := true:
    set(value):
        enabled = value
        _update_visibility()

var reduced_motion := false:
    set(value):
        reduced_motion = value
        if value:
            _settle()
var _revision := -1
var _weapon := 0
var _captured := false
var _stowed := false
var _motion: Tween

func _ready() -> void:
    var finish := ShaderMaterial.new()
    finish.shader = preload("res://view/hand.gdshader")
    material_override = finish
    cast_shadow = GeometryInstance3D.SHADOW_CASTING_SETTING_OFF
    reset()

func reset() -> void:
    hide()
    _revision = -1
    _weapon = 0
    multimesh = null
    _settle()

func capture(active: bool) -> void:
    _captured = active
    _update_visibility()

func _update_visibility() -> void:
    visible = enabled and _captured and _weapon != 0 and not _stowed
    if not visible and _motion:
        _settle()

func sync(state: State) -> void:
    if state.pack_revision != _revision:
        _revision = state.pack_revision
        var proto := 0
        for item in state.inventory.values():
            if item.location == State.DIRECT and item.slot == "hand":
                proto = item.proto
                break
        if proto != _weapon:
            _weapon = proto
            _settle()
            if proto:
                _model()
    _stowed = state.dead or state.stat(5) or state.stat(14) & HIDE_HAND
    _update_visibility()

func _settle() -> void:
    if _motion:
        _motion.kill()
        _motion = null
    rotation = _guard()
    position = REST

func _guard() -> Vector3:
    if _weapon == 2107:
        return Vector3(0.39, 0.65, -0.09)
    if _weapon >= 2101 and _weapon <= 2106:
        return Vector3(-0.34, 0.95, 0.05)
    return GUARD

# A sent attack is a gesture. A hit is a separate, server-authored effect.
func swing() -> void:
    if not visible or reduced_motion or (_motion and _motion.is_running()):
        return
    _motion = create_tween().set_trans(Tween.TRANS_QUAD)
    var shot: bool = Catalog.ITEMS.get(_weapon, {}).has("range")
    if shot:
        _pose(Vector3(-0.25, 0.08, 0.14), _guard() + Vector3(0.15, 0.15, 0), 0.11)
        _pose(Vector3(-0.15, 0.09, -0.20), _guard(), 0.09)
    else:
        _pose(Vector3(0.08, 0.06, 0.15), Vector3(-0.18, -0.33, -0.15), 0.07)
        _pose(Vector3(-0.59, 0.10, -0.22), Vector3(-0.76, 0.10, 1.03), 0.14)
    _pose(Vector3.ZERO, _guard(), 0.27)

func _pose(shift: Vector3, angles: Vector3, duration: float) -> void:
    _motion.tween_property(self, "position", REST + shift, duration).set_ease(Tween.EASE_OUT)
    _motion.parallel().tween_property(self, "rotation", angles, duration).set_ease(Tween.EASE_IN_OUT)

func _model() -> void:
    # Leather glove, layered cuff and a wrapped haft.
    box(0.7, -8.6, 0.7, 4.5, 13.4, 4.6, "25304c")
    box(0.5, -2.3, 0.4, 4.7, 1.25, 4.6, COPPER)
    box(0.5, -1.9, 0.4, 4.8, 0.52, 4.7, GOLD)
    box(0.55, 0, 0, 3.8, 3.55, 3.9, "633932")
    for i in 3:
        box(-0.2, 1.12 - 1.12 * i, 1.33, 3.0, 1.02, 1.5, "a45d3c")
    box(-1.2, 1, 1.5, 1.25, 1.95, 1.55, "c2804b", 0.25)
    box(0, 0, 0, 1.5, 5.5, 1.5, WOOD)
    box(0, 2.45, 0, 1.75, 0.6, 1.75, GOLD)
    var accent := GOLD
    if _weapon in [2006, 2009, 2010, 2104]:
        accent = "6aeeef"
    elif _weapon in [2007, 2105, 2013]:
        accent = "ae91f5"
    match _weapon:
        1: _mace()
        2001: _axe()
        2002, 2010: _hammer(accent)
        2107: _crossbow()
        2101, 2102, 2103, 2104, 2105, 2106: _bow(accent)
        _: _sword(accent)
    build()

func _shaft() -> void:
    box(0, 5, 0, 1.5, 6, 1.5, "985638")
    box(0, 3.5, 0, 1.7, 0.45, 1.7, COPPER)
    box(0, 7.7, 0, 2, 0.65, 2, IRON)
    box(0, 8.2, 0, 2.5, 0.6, 2.5, GOLD)

func _mace() -> void:
    _shaft()
    box(0, 10.85, 0, 3.7, 4.8, 3.7, IRON)
    for side in [-1, 1]:
        box(side * 2.1, 10.9, 0, 1.15, 4.1, 2.1, STEEL)
        box(side * 2.86, 11.2, 0, 0.48, 2.75, 1.48, EDGE)
        box(0, 10.9, side * 2.1, 2.1, 4.1, 1.15, STEEL)
        box(0, 11.2, side * 2.86, 1.48, 2.75, 0.48, EDGE)
    box(0, 13.35, 0, 3.1, 0.7, 3.1, GOLD)
    box(0, 14.15, 0, 1.65, 1.22, 1.65, STEEL)

func _axe() -> void:
    _shaft()
    box(0, 10, 0, 2.3, 3.8, 2.3, IRON)
    box(-2.2, 10.5, 0, 3.0, 3.2, 1.5, STEEL)
    box(-4, 10.35, 0, 1.8, 5, 1.25, STEEL)
    box(-5, 10.25, 0, 0.6, 5.85, 1, EDGE)
    box(1.7, 10.35, 0, 1.7, 1.9, 1.7, STEEL)

func _hammer(accent: String) -> void:
    _shaft()
    box(0, 10.55, 0, 6.7, 4.0, 3.75, IRON)
    box(0, 10.55, 0, 2.8, 4.4, 4, STEEL)
    box(0, 10.55, 2.05, 1.4, 1.4, 0.3, accent, PI / 4)
    for side in [-1, 1]:
        box(3.35 * side, 10.55, 0, 0.65, 4.3, 4.1, accent)
        box(4.10 * side, 10.55, 0, 1.1, 4.45, 4.2, STEEL)

func _sword(accent: String) -> void:
    var steel := "273149" if _weapon == 2013 else (GOLD if _weapon == 2011 else STEEL)
    var length := 7 if _weapon in [2004, 2013] else 11
    box(0, 3.2, 0, 1.4, 1.6, 1.4, WOOD)
    box(0, 3.8, 0, 6.2, 1, 1.5, accent)
    box(0, 4.2, 0, 2.75, 1.4, 1.9, IRON)
    box(0, 4.2, 1, 0.87, 0.87, 0.22, accent, PI / 4)
    for i in length:
        var dx := -floorf(i / 4.0) * 0.5 if _weapon == 2005 else 0.0
        var width := 1.25 if i == length - 1 else 2.2
        box(dx, 5.4 + i, 0, width, 1, 0.82, steel)
        box(dx - width * 0.5, 5.4 + i, 0, 0.38, 1, 0.63, EDGE)

func _bow(accent: String) -> void:
    for side in [-1, 1]:
        box(0, side * 4.55, 0, 1.75, 4, 1.75, WOOD)
        box(0, side * 6.6, 0, 1.85, 0.64, 1.85, accent)
        for i in 6:
            box(0, side * (7.5 + 1.3 * i), 0.55 * i, 1.4, 1.4, 1.4, "ae5731")
        box(0, side * 14.6, 3.55, 1.15, 1.8, 1.25, accent)
    box(0, 0, 3.8, 0.11, 29, 0.11, EDGE)

func _crossbow() -> void:
    box(0, 2.7, -4.4, 2.55, 2.15, 15, "87422f")
    box(0, 3.85, -4.4, 1.8, 0.33, 15.1, IRON)
    box(0, 4.3, -6.8, 0.44, 0.5, 13, EDGE)
    for side in [-1, 1]:
        for i in 6:
            box(side * (0.9 + 1.7 * i), 3.75, -9 + i * 0.84, 1.8, 0.9, 1.25, STEEL)
        box(side * 9.5, 3.75, -4.1, 1.9, 1.1, 1.6, GOLD)
