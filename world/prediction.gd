extends RefCounted

const Terrain := preload("res://world/terrain.gd")
const Move := preload("res://world/movement.gd")
const Wire := preload("res://net/wire.gd")
const MAX_HISTORY := 80
const SAMPLE_MS := 100
const CORRECTION := 0.5
const TELEPORT := 12.0

var feet: Vector3
var seq := 0
var history: Array[Dictionary] = []
var corrections := 0
var moving := false
var can_run := true
var _terrain: Terrain
var _last_yaw: int
var _next_sample := 0
var _matched_tick := -1
var _control := {}
var _matched_at := Vector3.ZERO

func _init(map: Terrain, start: Vector3, yaw: int) -> void:
    _terrain = map
    feet = start
    _last_yaw = yaw

# The wire carries held controls. Each 20 Hz sample records the sequence
# active at that step, including steps between two sends.
func step(held: int, yaw: int, run: bool, now: int) -> Dictionary:
    var request := {}
    if now >= _next_sample and (moving or held or _last_yaw != yaw):
        seq = (seq + 1) & 0xffffffff
        moving = held != 0
        _last_yaw = yaw
        _next_sample = now + SAMPLE_MS
        request = {"input_seq": seq, "held_dirs": held, "yaw": yaw, "run_flag": int(run and moving)}
    feet = Move.step(_terrain, feet, held, yaw, run and can_run)
    if moving or held or request:
        history.append({"seq": seq, "held": held, "yaw": yaw, "run": run and can_run, "at": feet})
        if history.size() > MAX_HISTORY:
            history.pop_front()
    return request

# Returns true on a discontinuity. Never interpolate across a portal.
func correct(anchor: int, actual: Vector3, tick := -1) -> bool:
    if feet.distance_to(actual) >= TELEPORT:
        relocate(actual)
        return true
    var last := history.size() - 1
    while last >= 0 and Wire.after(history[last].seq, anchor):
        last -= 1
    if last < 0 or history[last].seq != anchor:
        if feet.distance_to(actual) > CORRECTION:
            corrections += 1
            relocate(actual)
        return false

    # A single held input can drive several server steps. Use the elapsed
    # server ticks to locate the matching sample within that sequence.
    var first := last
    while first > 0 and history[first - 1].seq == anchor:
        first -= 1
    var index := last
    if tick >= 0:
        var elapsed := (tick - _matched_tick) & 0xffffffff
        if _matched_tick < 0 or elapsed > MAX_HISTORY:
            index = first
        else:
            index = clampi(elapsed, first, last)
        if _matched_tick >= 0 and _control.seq == anchor and elapsed <= MAX_HISTORY:
            # Even without a new sequence, a blocked or denied run can
            # diverge. Advance the last accepted control, never a later one.
            for i in elapsed:
                _matched_at = _advance(_matched_at, _control)
        else:
            _control = history[first]
            _matched_at = history[index].at
    else:
        _matched_at = history[index].at
    _matched_tick = tick
    var error := actual.distance_to(_matched_at)
    if error > CORRECTION or (not moving and anchor == seq):
        corrections += int(error > CORRECTION)
        feet = actual
        _matched_at = actual
        index = last
        history[index].at = actual
        for i in range(index + 1, history.size()):
            feet = _advance(feet, history[i])
            history[i].at = feet
    history = history.slice(index)
    return false

func _advance(at: Vector3, sample: Dictionary) -> Vector3:
    return Move.step(_terrain, at, sample.held, sample.yaw, sample.run)

func relocate(at: Vector3) -> void:
    feet = at
    history.clear()
    _matched_tick = -1
    _control = {}
