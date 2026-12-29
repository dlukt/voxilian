extends Node3D

signal relocated(at: Vector3)
signal sampled(payload: Dictionary)
signal capture_changed(active: bool)

const Terrain := preload("res://world/terrain.gd")
const Prediction := preload("res://world/prediction.gd")
const Move := preload("res://world/movement.gd")
const SENSITIVITY := 0.0025
const PITCH_LIMIT := deg_to_rad(85)
const TURN_RATE := deg_to_rad(120.0)
const EDGE_BAND := 14.0

@onready var eyes: Camera3D = $Eyes

var terrain: Terrain
var captured := false
var prediction: Prediction
var sensitivity := SENSITIVITY
var blocked := false
# Remote desktop sessions may only deliver absolute pointer positions.
# F2 chooses between right-drag and free look in either launcher.
var remote_session := false
var remote_look := false:
    set(enabled):
        if remote_look != enabled:
            remote_look = enabled
            _update_pointer()
var _dragging := false
var _anchor := Vector2.INF
var _edge_pan := Vector2.ZERO
var _wait_for_look_release := false
var _suppressed := 0
var _smooth := Vector3.ZERO
var _focused := true
var _feet := Vector3.ZERO
var _previous := Vector3.ZERO

func _ready() -> void:
    get_viewport().size_changed.connect(_fit_view)
    _fit_view()

func _fit_view() -> void:
    # Keep at least a right angle across the plaza on narrow windows.
    var size := get_viewport().get_visible_rect().size
    eyes.fov = clampf(rad_to_deg(2 * atan2(size.y, size.x)), 75.0, 120.0)
    _reset_pointer()

func enter(map: Terrain, start: Vector3, yaw: int, pitch: float, online := false) -> void:
    prediction = Prediction.new(map, start, yaw) if online else null
    _smooth = Vector3.ZERO
    blocked = false
    terrain = map
    _feet = start
    _previous = start
    position = start
    rotation.y = -yaw * TAU / Move.TURN
    eyes.rotation.x = pitch
    _capture(true)

func leave() -> void:
    terrain = null
    prediction = null
    _capture(false)

func release() -> void:
    _capture(false)

func resume() -> void:
    if terrain != null:
        _capture(true)

func _capture(active: bool) -> void:
    if active and not captured:
        # A movement key held while typing or switching windows must be
        # released before it can move the character again.
        _suppressed = _directions()
        _wait_for_look_release = not _look_keys().is_zero_approx()
    captured = active and _focused and not blocked
    _update_pointer()
    if not captured:
        _previous = _feet
        position = _feet
    capture_changed.emit(captured)

func _update_pointer() -> void:
    if not captured or remote_look:
        Input.mouse_mode = Input.MOUSE_MODE_VISIBLE
    elif remote_session:
        # Confinement keeps Windows' ordinary mouse messages enabled.
        # Avoid warping the cursor, which a remote peer may ignore.
        Input.mouse_mode = Input.MOUSE_MODE_CONFINED_HIDDEN
    else:
        Input.mouse_mode = Input.MOUSE_MODE_CAPTURED
    _reset_pointer()

func _reset_pointer() -> void:
    _dragging = false
    _edge_pan = Vector2.ZERO
    _anchor = Vector2.INF

func _notification(what: int) -> void:
    if what == NOTIFICATION_APPLICATION_FOCUS_OUT or what == NOTIFICATION_WM_WINDOW_FOCUS_OUT:
        _focused = false
        _capture(false)
    elif what == NOTIFICATION_APPLICATION_FOCUS_IN or what == NOTIFICATION_WM_WINDOW_FOCUS_IN:
        _focused = true
    elif what == NOTIFICATION_WM_MOUSE_EXIT:
        _reset_pointer()

func _exit_tree() -> void:
    Input.mouse_mode = Input.MOUSE_MODE_VISIBLE

func _unhandled_input(event: InputEvent) -> void:
    if terrain == null or blocked:
        return
    if event.is_action_pressed("release_mouse"):
        _capture(false)
    elif not captured and event.is_action_pressed("capture_mouse"):
        _capture(true)

# Read look events before HUD controls can consume a drag over a status panel.
func _input(event: InputEvent) -> void:
    if not captured or blocked or terrain == null:
        return
    if remote_look and event.is_action_pressed("drag_look"):
        _anchor = event.position if event is InputEventMouse else get_viewport().get_mouse_position()
        _dragging = true
    elif remote_look and event.is_action_released("drag_look"):
        _dragging = false
    elif event is InputEventMouseMotion:
        if remote_look and not _dragging:
            return
        if not remote_look and not remote_session:
            _look(event.screen_relative * sensitivity)
        elif not _anchor.is_finite():
            # The pointer can be anywhere after changing focus or closing
            # a panel. Only measure travel between actual in-game events.
            _anchor = event.position
        else:
            _look((event.position - _anchor) * sensitivity)
            _anchor = event.position
            if not remote_look:
                # The remote pointer has finite travel. Continue turning at
                # an edge until it moves back, even if motion events stop.
                var rect := get_viewport().get_visible_rect()
                var inset := rect.grow(-EDGE_BAND)
                var inner := _anchor.clamp(inset.position, inset.end)
                _edge_pan = ((_anchor - inner) / EDGE_BAND).limit_length()
    else:
        return
    get_viewport().set_input_as_handled()

func _look(motion: Vector2) -> void:
    rotation.y = wrapf(rotation.y - motion.x, -PI, PI)
    eyes.rotation.x = clampf(eyes.rotation.x - motion.y, -PITCH_LIMIT, PITCH_LIMIT)

func _look_keys() -> Vector2:
    return Input.get_vector("look_left", "look_right", "look_up", "look_down")

func _directions() -> int:
    var held := 0
    if Input.is_action_pressed("move_forward"):
        held |= Move.FORWARD
    if Input.is_action_pressed("move_back"):
        held |= Move.BACK
    if Input.is_action_pressed("move_left"):
        held |= Move.LEFT
    if Input.is_action_pressed("move_right"):
        held |= Move.RIGHT
    return held

func held() -> int:
    if not captured or blocked:
        return 0
    var dirs := _directions()
    _suppressed &= dirs
    return dirs & ~_suppressed

func _physics_process(_delta: float) -> void:
    if terrain == null or (not captured and prediction == null):
        return
    var directions := held()
    var yaw := roundi(-rotation.y * Move.TURN / TAU) & (Move.TURN - 1)
    var running := Input.is_action_pressed("run")
    _previous = _feet
    if prediction == null:
        _feet = Move.step(terrain, _feet, directions, yaw, running)
        return
    var sample := prediction.step(directions, yaw, running, Time.get_ticks_msec())
    _feet = prediction.feet
    if sample:
        sampled.emit(sample)

func correct(anchor: int, actual: Vector3, tick := -1) -> void:
    var snap := prediction.correct(anchor, actual, tick)
    var shift := prediction.feet - _feet
    if not snap and shift.is_zero_approx():
        return
    _feet = prediction.feet
    if snap:
        _previous = _feet
        _smooth = Vector3.ZERO
        position = _feet
        relocated.emit(position)
    else:
        _previous += shift
        _smooth = (_smooth - shift).limit_length(1.0)

func relocate(at: Vector3) -> void:
    prediction.relocate(at)
    _feet = at
    _previous = at
    _smooth = Vector3.ZERO
    position = at
    relocated.emit(at)

# Camera settling is visual only. It never feeds back into prediction.
func _process(delta: float) -> void:
    if captured and not blocked:
        var keys := _look_keys()
        var turn := TURN_RATE * minf(delta, 0.1)
        if keys.is_zero_approx():
            _wait_for_look_release = false
            if not _edge_pan.is_zero_approx():
                _look(_edge_pan * turn * (sensitivity / SENSITIVITY))
        elif not _wait_for_look_release:
            _look(keys * turn)
    if captured or prediction != null:
        _smooth *= exp(-delta * 18.0)
        position = _previous.lerp(_feet, Engine.get_physics_interpolation_fraction()) + _smooth
