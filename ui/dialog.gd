extends ColorRect

const UI := preload("res://ui/widgets.gd")
var card := PanelContainer.new()
var header := VBoxContainer.new()
var body := VBoxContainer.new()
var scroll := ScrollContainer.new()
var footer := HBoxContainer.new()
var feedback := Label.new()
var _extent := Vector2.ZERO

func _ready() -> void:
    hide()
    color = Color("061422a8")
    set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
    add_child(card)
    var layout := UI.column(card)
    layout.add_child(header)
    UI.line(layout)
    scroll.horizontal_scroll_mode = ScrollContainer.SCROLL_MODE_DISABLED
    scroll.size_flags_vertical = Control.SIZE_EXPAND_FILL
    scroll.follow_focus = true
    layout.add_child(scroll)
    scroll.add_child(body)
    UI.grow(body)
    feedback.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
    feedback.max_lines_visible = 3
    feedback.text_overrun_behavior = TextServer.OVERRUN_TRIM_ELLIPSIS
    feedback.hide()
    layout.add_child(feedback)
    layout.add_child(footer)
    resized.connect(_fit)
    # Wrapped labels can initially request the height of a one-character
    # column. Wait for the container to assign widths before fitting again.
    header.sort_children.connect(_fit, CONNECT_DEFERRED)
    card.minimum_size_changed.connect(_fit, CONNECT_DEFERRED)

func _fit() -> void:
    if not visible:
        return
    var bounds := (size - Vector2(32, 32)).min(_extent)
    card.size = bounds
    card.position = ((size - card.size) * 0.5).round()

func open(title: String, tag: String, width := 540, height := 400) -> void:
    UI.empty(header)
    UI.empty(body)
    UI.empty(footer)
    scroll.scroll_vertical = 0
    feedback.hide()
    UI.label(header, tag.to_upper(), &"Tag")
    UI.label(header, title, &"Heading", true)
    _extent = Vector2(width, height)
    show()
    _fit()

func message(text: String, tint := UI.GOLD) -> void:
    feedback.add_theme_color_override("font_color", tint)
    feedback.text = text
    feedback.visible = not text.is_empty()
