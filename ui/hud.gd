extends CanvasLayer

const Atlas := preload("res://world/atlas.gd")
const State := preload("res://world/state.gd")
const Replay := preload("res://net/replay.gd")
const Prefs := preload("res://app/preferences.gd")
const Catalog := preload("res://world/catalog.gd")

signal online_requested
signal mode_requested(practice: bool)
signal interrupt_requested
signal resume_requested

@onready var vitals: VBoxContainer = %Vitals
@onready var pack: PanelContainer = %Pack
@onready var notice: PanelContainer = %Notice
@onready var action: Button = %Action
@onready var resume: Button = %Resume

var reduced_motion := false
var atlas := Atlas.new()
var ui_scale := 1.0
var _active := false
var _state: State

func _ready() -> void:
    %Online.pressed.connect(online_requested.emit)
    %Practice.pressed.connect(mode_requested.emit.bind(true))
    %Replay.pressed.connect(mode_requested.emit.bind(false))
    resume.pressed.connect(resume_requested.emit)
    action.pressed.connect(_on_action)
    %Crest.draw.connect(_draw_crest)
    _meter("HP", Color("fc856c"))
    _meter("Mana", Color("6dc5ff"))
    _meter("Vigor", Color("76d9a8"))
    _hint("WASD", "Move")
    _hint("Shift", "Run")
    _hint("Mouse", "Look")
    _hint("Tab", "Pack")
    _hint("R", "Reset")
    _hint("Esc", "Release")
    get_viewport().size_changed.connect(_fit_screen)
    _fit_screen()

func _fit_screen() -> void:
    var viewport := get_viewport()
    var size := viewport.get_visible_rect().size
    var width := float(viewport.size.x) if viewport is Window else size.x
    var factor := clampf(maxf(1.0, 960.0 / maxf(1, width)) * ui_scale, 0.8, minf(size.x / 800.0, size.y / 480.0))
    # Keep fonts sharp when enlarging the HUD in a small desktop window.
    viewport.oversampling_override = 1.5 if factor > 1.0 else 0.0
    $Screen.scale = Vector2.ONE * factor
    $Screen.offset_right = size.x / factor - size.x
    $Screen.offset_bottom = size.y / factor - size.y

func begin(practice: bool) -> void:
    $Veil.hide()
    %RestHint.hide()
    %Conditions.hide()
    $Screen/Left.show()
    $Screen/Modes.show()
    _state = null
    _active = practice
    %Practice.set_pressed_no_signal(practice)
    %Replay.set_pressed_no_signal(not practice)
    %Place.text = "Practice island" if practice else "Saltwind"
    %Mode.text = "VOXILIAN   /   OFFLINE" if practice else "OFFLINE REPLAY"
    %Keys.get_node("Tab").visible = not practice
    %Keys.get_node("R/Description").text = "Reset" if practice else "Replay"
    notice.visible = not practice
    vitals.hide()
    pack.hide()
    %Items.text = ""
    %Learned.text = ""
    %Hints.visible = practice
    $Crosshair.visible = practice
    resume.hide()

func refresh(replay: Replay) -> void:
    if replay.session.world == null:
        var loading := replay.status == Replay.Status.RUNNING
        %Loading.visible = loading
        if loading:
            var count := replay.session.expected_chunks()
            var loaded := replay.session.loaded_chunks()
            %Title.text = "Arriving in Saltwind"
            %Detail.text = "%d of %d chunks" % [loaded, count]
            %Loading.max_value = count
            %Loading.value = loaded
            action.text = "X   Interrupt"
        else:
            %Title.text = "Replay stopped" if replay.status == Replay.Status.STOPPED else "Replay failed"
            %Detail.text = "Start again to load a fresh world."
            action.text = "R   Restart replay"
            action.grab_focus()
        return
    _state = replay.session.world
    if not _active:
        _active = true
        notice.hide()
        %Hints.show()
        vitals.show()
    if replay.status == Replay.Status.COMPLETE:
        %Mode.text = "REPLAY COMPLETE"
    update_stats(_state)

func lobby() -> void:
    $Veil.hide()
    %RestHint.hide()
    %Conditions.hide()
    _active = false
    _state = null
    for node in [$Screen/Left, $Screen/Modes, %Hints, notice, pack, $Crosshair, resume]:
        node.hide()

func live(state: State, title: String) -> void:
    _active = true
    $Screen/Left.show()
    %Mode.text = "ONLINE    /    " + title.to_upper()
    %Place.text = "Saltwind"
    vitals.show()
    %RestKey.text = Prefs.key_name("rest")
    %RestHint.show()
    update_stats(state)

func locate(state: State) -> void:
    if state.entities.has(State.SELF):
        var at := Atlas.point(state.entities[State.SELF].pos)
        %Place.text = atlas.location(at)
        if %RestHint.visible:
            _rest_hint(state, atlas.rest_multiplier(at))

func _rest_hint(state: State, multiplier: int) -> void:
    var resting := state.stat(5) != 0
    var text := "Stand" if resting else "Rest"
    var limit := state.rest_limit()
    if state.stat(7):
        text += "   ·   Recovery paused"
    elif limit > 0:
        if resting and state.stat(3) >= limit:
            text += "   ·   At rest limit"
        else:
            text += "   ·   Limit %d" % limit
            if multiplier > 1:
                text += "   ·   %d×" % multiplier
    %RestDetail.text = text

func update_stats(state: State) -> void:
    locate(state)
    _state = state
    update_conditions()
    var stats: Dictionary = _state.stats.get(State.SELF, {})
    for i in 3:
        var row := vitals.get_child(i)
        var stat: Dictionary = stats.get(i + 1, {})
        var bar := row.get_node("Bar") as ProgressBar
        var label := row.get_node("Value") as Label
        if stat.is_empty():
            bar.value = 0
            label.text = "—"
            continue
        # Vigor curmax is the rest threshold, not the maximum.
        var cap: int = stat.max if i == 2 else stat.curmax
        bar.max_value = maxi(1, cap)
        bar.value = stat.value
        label.text = "%d / %d" % [stat.value, cap]
    if pack.visible:
        _fill_pack()

func update_conditions() -> void:
    if _state:
        %Conditions.text = $Veil.display(_state, reduced_motion)
        %Conditions.visible = not %Conditions.text.is_empty()

func set_captured(captured: bool, show_resume := true) -> void:
    $Crosshair.visible = _active and captured
    %Home.visible = not captured
    resume.visible = _active and not captured and show_resume
    if resume.visible:
        resume.grab_focus()
    elif captured:
        get_viewport().gui_release_focus()

func toggle_pack() -> void:
    if _state != null:
        pack.visible = not pack.visible
        if pack.visible:
            _fill_pack()

func _fill_pack() -> void:
    var items := PackedStringArray()
    for item in _state.inventory.values():
        var title := Catalog.item(item.proto)
        items.append("%s   × %d   ·   %s" % [title, item.qty, item.slot])
    %Items.text = "\n".join(items) if not items.is_empty() else "Empty"
    var known := PackedStringArray()
    for id in _state.abilities.spells:
        known.append(_ability(Catalog.ability(false, id), _state.abilities.spells[id]))
    for id in _state.abilities.skills:
        known.append(_ability(Catalog.ability(true, id), _state.abilities.skills[id]))
    %Learned.text = "\n".join(known) if not known.is_empty() else "None"

func _ability(title: String, row: Dictionary) -> String:
    return "%s   %d%%%s" % [title, row.value, "   ·   suppressed" if row.curmax == 0 else ""]

func _on_action() -> void:
    if %Loading.visible:
        interrupt_requested.emit()
    else:
        mode_requested.emit(false)

func _meter(title: String, color: Color) -> void:
    var row := HBoxContainer.new()
    row.name = title
    vitals.add_child(row)
    var label := Label.new()
    label.text = title
    label.custom_minimum_size.x = 45
    row.add_child(label)
    var bar := ProgressBar.new()
    bar.name = "Bar"
    bar.custom_minimum_size = Vector2(102, 8)
    bar.size_flags_vertical = Control.SIZE_SHRINK_CENTER
    bar.show_percentage = false
    var style := StyleBoxFlat.new()
    style.bg_color = color
    bar.add_theme_stylebox_override("fill", style)
    row.add_child(bar)
    var number := Label.new()
    number.name = "Value"
    number.horizontal_alignment = HORIZONTAL_ALIGNMENT_RIGHT
    number.custom_minimum_size.x = 77
    row.add_child(number)

func _hint(key: String, caption: String) -> void:
    var group := HBoxContainer.new()
    group.name = key
    %Keys.add_child(group)
    var cap := Label.new()
    cap.theme_type_variation = &"Keycap"
    cap.text = key
    group.add_child(cap)
    var label := Label.new()
    label.name = "Description"
    label.text = caption
    group.add_child(label)

func _draw_crest() -> void:
    var crest := %Crest as Control
    var left := Vector2(1, 11)
    var right := Vector2(35, 11)
    var center := Vector2(18, 20)
    var down := Vector2(0, 18)
    crest.draw_colored_polygon([left, Vector2(18, 2), right, center], Color("ffe9ab"))
    crest.draw_colored_polygon([left, center, center + down, left + down], Color("ec9742"))
    crest.draw_colored_polygon([center, right, right + down, center + down], Color("ffc65c"))

func set_look_mode(remote: bool) -> void:
    %Keys.get_node("Mouse").get_child(0).text = Prefs.look_hint(remote)
    %Keys.get_node("Mouse/Description").text = "Look  ·  F2 lock" if remote else "Look  ·  F2 drag"

func update_bindings(scale_factor: float) -> void:
    ui_scale = scale_factor
    _fit_screen()
    %RestKey.text = Prefs.key_name("rest")
    %Keys.get_node("WASD").get_child(0).text = (Prefs.key_name("move_forward") + Prefs.key_name("move_left")
        + Prefs.key_name("move_back") + Prefs.key_name("move_right"))
    %Keys.get_node("Shift").get_child(0).text = Prefs.key_name("run")
    %Keys.get_node("Tab").get_child(0).text = Prefs.key_name("show_pack")
