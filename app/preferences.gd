extends RefCounted

const FILE := "user://preferences.cfg"
const ACTIONS := {
    "move_forward": "Move forward", "move_back": "Move back", "move_left": "Strafe left",
    "move_right": "Strafe right", "run": "Run", "interact": "Interact", "nearby": "Nearby", "map": "Map",
    "attack": "Attack", "pickup": "Pick up", "abilities": "Abilities", "cast": "Pinned ability",
    "rest": "Rest or stand", "safety": "Safety", "trade": "Trade", "chat": "Chat", "show_pack": "Pack",
    "drag_look": "Hold to look in remote mode", "look_left": "Turn left", "look_right": "Turn right",
    "look_up": "Look up", "look_down": "Look down"
}
const RESERVED := [KEY_ESCAPE, KEY_F1, KEY_F2, KEY_1, KEY_2, KEY_3, KEY_X, KEY_R, -MOUSE_BUTTON_LEFT]

var volume := 0.65
var sensitivity := 1.0
var scale := 1.0
var reduced_motion := false
var show_weapon := true
var remote_look := false
var bindings := {}

func _init() -> void:
    reset()

func reset() -> void:
    bindings.clear()
    volume = 0.65
    sensitivity = 1.0
    scale = 1.0
    reduced_motion = false
    show_weapon = true
    remote_look = false
    for action in ACTIONS:
        var event: InputEvent = ProjectSettings.get_setting("input/" + action).events[0]
        bindings[action] = -event.button_index if event is InputEventMouseButton else event.physical_keycode

func read_from(path := FILE) -> void:
    reset()
    var cfg := ConfigFile.new()
    if not FileAccess.file_exists(path) or cfg.load(path) != OK:
        return
    volume = _number(cfg, "volume", 0.0, 1.0)
    sensitivity = _number(cfg, "sensitivity", 0.25, 3.0)
    scale = _number(cfg, "scale", 0.8, 1.35)
    reduced_motion = cfg.get_value("display", "reduced_motion", false) == true
    show_weapon = cfg.get_value("display", "show_weapon", true) != false
    remote_look = cfg.get_value("display", "remote_look", false) == true
    for action in ACTIONS:
        var key: Variant = cfg.get_value("bindings", action, 0)
        if key is int and key != 0:
            rebind(action, key)

func _number(cfg: ConfigFile, key: String, low: float, high: float) -> float:
    var v: Variant = cfg.get_value("display", key, null)
    if (v is float or v is int) and is_finite(v):
        return clampf(v, low, high)
    return get(key)

func save_to(path := FILE) -> bool:
    var cfg := ConfigFile.new()
    for key in ["volume", "sensitivity", "scale", "reduced_motion", "show_weapon", "remote_look"]:
        cfg.set_value("display", key, get(key))
    for action in ACTIONS:
        cfg.set_value("bindings", action, bindings[action])
    return cfg.save(path) == OK

# Physical keys are positive. Negative codes stand for mouse buttons.
# Swap conflicts so moving a binding never strands an action.
func rebind(action: String, code: int) -> bool:
    if code in RESERVED or not bindings.has(action):
        return false
    if code <= 0 and -code not in [MOUSE_BUTTON_RIGHT, MOUSE_BUTTON_MIDDLE, MOUSE_BUTTON_XBUTTON1, MOUSE_BUTTON_XBUTTON2]:
        return false
    if code > 0 and (code >= KEY_UNKNOWN or OS.get_keycode_string(code).is_empty()):
        return false
    var previous: Variant = bindings.find_key(code)
    if previous != null:
        bindings[previous] = bindings[action]
    bindings[action] = code
    return true

func apply() -> void:
    AudioServer.set_bus_mute(0, volume <= 0.0)
    AudioServer.set_bus_volume_db(0, linear_to_db(maxf(0.001, volume)))
    for action in bindings:
        var code: int = bindings[action]
        InputMap.action_erase_events(action)
        if code < 0:
            var button := InputEventMouseButton.new()
            button.button_index = -code
            InputMap.action_add_event(action, button)
        else:
            var key := InputEventKey.new()
            key.physical_keycode = code
            InputMap.action_add_event(action, key)

static func key_name(action: String) -> String:
    var event := InputMap.action_get_events(action)[0]
    if event is InputEventMouseButton:
        return "Mouse %d" % event.button_index
    return OS.get_keycode_string(event.physical_keycode)

static func look_hint(remote: bool) -> String:
    if not remote:
        return "Mouse"
    var event := InputMap.action_get_events("drag_look")[0]
    if event is InputEventMouseButton:
        match event.button_index:
            MOUSE_BUTTON_RIGHT: return "Right-drag"
            MOUSE_BUTTON_MIDDLE: return "Middle-drag"
            _: return "Mouse %d drag" % event.button_index
    return key_name("drag_look") + " + mouse"
