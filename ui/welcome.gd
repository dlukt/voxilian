extends Control

const UI := preload("res://ui/widgets.gd")

signal play_online
signal practice
signal replay
signal settings

var _list := VBoxContainer.new()
var _play: Button

func _ready() -> void:
    name = "Welcome"
    set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
    var shade := GradientTexture2D.new()
    shade.gradient = Gradient.new()
    shade.gradient.offsets = PackedFloat32Array([0.0, 0.25, 0.63, 1.0])
    shade.gradient.colors = PackedColorArray([Color("051729fa"), Color("06192ada"),
        Color("0d1b310f"), Color("0d1b3100")])
    var backdrop := TextureRect.new()
    backdrop.texture = shade
    backdrop.expand_mode = TextureRect.EXPAND_IGNORE_SIZE
    add_child(backdrop)
    backdrop.set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
    add_child(_list)
    _list.add_theme_constant_override("separation", 13)
    var brand := UI.row(_list)
    brand.add_theme_constant_override("separation", 16)
    var icon := Control.new()
    brand.add_child(icon)
    icon.custom_minimum_size = Vector2(49, 56)
    icon.draw.connect(_crest.bind(icon))
    var title := UI.label(brand, "Voxilian", &"Heading")
    title.add_theme_font_size_override("font_size", 56)
    _space(8)
    _play = _button("Play online", "3", play_online.emit, "PlayNow", true)
    _space(3)
    UI.label(_list, "EXPLORE OFFLINE", &"Tag")
    _button("Practice island", "1", practice.emit, "Learn")
    _button("Saltwind replay", "2", replay.emit, "Visit")
    _space(3)
    var tools := UI.row(_list)
    UI.grow(UI.button(tools, "Settings    F1", settings.emit, "Options"))
    UI.grow(UI.button(tools, "Quit", get_tree().quit, "Exit"))
    resized.connect(_arrange)
    _list.minimum_size_changed.connect(_arrange)
    _arrange()

func _space(h: int) -> void:
    var gap := Control.new()
    gap.custom_minimum_size.y = h
    _list.add_child(gap)

func _button(title: String, key: String, action: Callable, id: String, primary := false) -> Button:
    var button := UI.button(_list, title, action, id, primary)
    button.alignment = HORIZONTAL_ALIGNMENT_LEFT
    button.custom_minimum_size = Vector2(323, 51)
    button.add_theme_font_size_override("font_size", 18)
    var hint := UI.label(button, key, &"Keycap")
    hint.set_anchors_and_offsets_preset(Control.PRESET_CENTER_RIGHT)
    hint.grow_horizontal = Control.GROW_DIRECTION_BEGIN
    hint.position.x -= 16
    hint.mouse_filter = Control.MOUSE_FILTER_IGNORE
    return button

func _arrange() -> void:
    _list.size = _list.get_combined_minimum_size()
    _list.position = Vector2(size.x * 0.075, (size.y - _list.size.y) * 0.49).round()

func _crest(icon: Control) -> void:
    var a := Vector2(1, icon.size.y * 0.5 - 12)
    var b := a + Vector2(47, 0)
    var c := a + Vector2(23.5, 12)
    var d := Vector2(0, 26)
    icon.draw_colored_polygon([a, c - d, b, c], Color("ffe9ab"))
    icon.draw_colored_polygon([a, c, c + d, a + d], Color("ec9742"))
    icon.draw_colored_polygon([c, b, b + d, c + d], Color("ffc65c"))
