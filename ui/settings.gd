extends "res://ui/dialog.gd"

const Preferences := preload("res://app/preferences.gd")

signal applied
var prefs := Preferences.new()
var config_path := Preferences.FILE
var _waiting := ""
var _tab := 0
var _dirty := false

func show_page(tab := 0) -> void:
    _tab = tab
    _waiting = ""
    open("Settings", "Voxilian    /    Desktop", 600, 540)
    var tabs := UI.row(header)
    for i in 2:
        UI.grow(UI.button(tabs, ["Display & sound", "Controls"][i], show_page.bind(i), "", tab == i))
    if tab == 0:
        _slider("Mouse sensitivity", "sensitivity", 0.25, 3.0)
        _slider("Interface size", "scale", 0.8, 1.35)
        _slider("Volume", "volume", 0.0, 1.0)
        UI.check(body, "Reduce motion and flashes", prefs.reduced_motion, _reduce)
        UI.check(body, "Show equipped weapon", prefs.show_weapon, _weapon).name = "ShowWeapon"
        UI.note(body, "Settings are saved on this device. F1 opens this menu during play.")
    else:
        UI.check(body, "Look with a visible pointer    (F2)", prefs.remote_look, _remote).name = "RemoteLook"
        UI.note(body, "%s to turn. Uncheck for free look. Arrow keys work in both modes." % Preferences.look_hint(true))
        if "--remote-look" in OS.get_cmdline_user_args():
            UI.note(body, "In remote free look, move to an edge to keep turning. Move back to stop.")
        UI.note(body, "Choose an action and press a key or mouse button. Existing bindings swap places.")
        for action in Preferences.ACTIONS:
            var row := UI.row(body)
            UI.label(row, Preferences.ACTIONS[action], &"", true)
            var key := UI.button(row, Preferences.key_name(action), _listen.bind(action), action)
            key.custom_minimum_size.x = 140
        UI.note(body, "Left click selects. Esc closes menus. F1 opens settings. The offline shortcuts are 1, 2, 3, R and X.")
    UI.button(footer, "Reset defaults", _reset)
    UI.button(footer, "Done", finish, "Done", true)

func _slider(title: String, property: String, low: float, high: float) -> void:
    var row := UI.row(body)
    UI.label(row, title, &"", true)
    var value := UI.label(row, "%d%%" % roundi(prefs.get(property) * 100.0), &"Keycap")
    var slider := HSlider.new()
    slider.name = property
    slider.min_value = low
    slider.max_value = high
    slider.step = 0.05
    slider.value = prefs.get(property)
    slider.custom_minimum_size.y = 25
    slider.value_changed.connect(func(v):
        prefs.set(property, v)
        value.text = "%d%%" % roundi(v * 100.0)
        _update())
    body.add_child(slider)

func _reduce(enabled: bool) -> void:
    prefs.reduced_motion = enabled
    _update()

func _weapon(enabled: bool) -> void:
    prefs.show_weapon = enabled
    _update()

func _remote(enabled: bool) -> void:
    prefs.remote_look = enabled
    _update()

func _update() -> void:
    _dirty = true
    applied.emit()

func _reset() -> void:
    prefs.reset()
    _update()
    show_page(_tab)

func _listen(action: String) -> void:
    _waiting = action
    message("Press a key for %s. Esc cancels." % Preferences.ACTIONS[action])

func handle(event: InputEvent) -> bool:
    if _waiting:
        var code := 0
        if event is InputEventKey and event.pressed and not event.echo:
            code = event.physical_keycode
        elif event is InputEventMouseButton and event.pressed:
            code = -event.button_index
        if not code:
            return false
        if code == KEY_ESCAPE:
            _waiting = ""
            message("")
        elif prefs.rebind(_waiting, code):
            var y := scroll.scroll_vertical
            _update()
            show_page(1)
            scroll.set_deferred("scroll_vertical", y)
        else:
            message("That input is reserved. Try another, or press Esc.")
        return true
    if event.is_action_pressed("release_mouse") or event.is_action_pressed("settings"):
        finish()
        return true
    return false

func finish() -> void:
    if _dirty and not prefs.save_to(config_path):
        _dirty = false
        message("Could not save your settings. Changes apply to this run only.")
        return
    _dirty = false
    hide()
