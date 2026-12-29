extends RefCounted

# Small controls shared by the scrollable account and in-world menus.
const GOLD := Color("ffce70")
const MINT := Color("84e2bd")
const MUTED := Color("adc6d0")
const CORAL := Color("ff9982")
const INK := Color("0d2031")
static var _checks: Array[Texture2D] = []

static func empty(parent: Node) -> void:
    for child in parent.get_children():
        parent.remove_child(child)
        child.queue_free()

static func grow(node: Control) -> void:
    node.size_flags_horizontal = Control.SIZE_EXPAND_FILL

static func row(parent: Node) -> HBoxContainer:
    var r := HBoxContainer.new()
    parent.add_child(r)
    return r

static func column(parent: Node) -> VBoxContainer:
    var c := VBoxContainer.new()
    parent.add_child(c)
    grow(c)
    return c

static func label(parent: Node, text: String, kind: StringName = &"", expand := false) -> Label:
    var l := Label.new()
    l.text = text
    l.theme_type_variation = kind
    if expand:
        grow(l)
        l.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
    parent.add_child(l)
    return l

static func note(parent: Node, text: String) -> Label:
    var l := label(parent, text, &"", true)
    l.add_theme_color_override("font_color", MUTED)
    return l

static func button(parent: Node, text: String, action: Callable, key := "", primary := false) -> Button:
    var b := Button.new()
    b.text = text
    b.size_flags_vertical = Control.SIZE_SHRINK_CENTER
    if key:
        b.name = key
    if primary:
        b.theme_type_variation = &"Primary"
    if action.is_valid():
        b.pressed.connect(action)
    else:
        b.disabled = true
    parent.add_child(b)
    return b

static func field(parent: Node, placeholder: String, key: String, limit := 512) -> LineEdit:
    var edit := LineEdit.new()
    edit.name = key
    edit.placeholder_text = placeholder
    edit.max_length = limit
    edit.clear_button_enabled = true
    grow(edit)
    parent.add_child(edit)
    return edit

static func number(parent: Node, low: int, high: int, initial: int, callback := Callable()) -> SpinBox:
    var n := SpinBox.new()
    n.min_value = low
    n.max_value = high
    n.value = initial
    n.custom_minimum_size.x = 94
    if callback.is_valid():
        n.value_changed.connect(callback)
    parent.add_child(n)
    return n

static func options(parent: Node, items: Array, current: int, callback := Callable()) -> OptionButton:
    var picker := OptionButton.new()
    for item in items:
        picker.add_item(item)
    picker.select(current)
    if callback.is_valid():
        picker.item_selected.connect(callback)
    parent.add_child(picker)
    return picker

static func check(parent: Node, text: String, value: bool, callback := Callable()) -> CheckBox:
    if _checks.is_empty():
        for checked in [false, true]:
            var icon := Image.create_empty(18, 18, false, Image.FORMAT_RGBA8)
            icon.fill(INK if checked else MUTED)
            icon.fill_rect(Rect2i(2, 2, 14, 14), GOLD if checked else INK)
            if checked:
                for x in range(4, 14):
                    icon.fill_rect(Rect2i(x, 10 - absi(x - 7), 2, 3), INK)
            _checks.append(ImageTexture.create_from_image(icon))
    var check_box := CheckBox.new()
    check_box.add_theme_icon_override("unchecked", _checks[0])
    check_box.add_theme_icon_override("checked", _checks[1])
    check_box.add_theme_constant_override("h_separation", 10)
    check_box.text = text
    check_box.button_pressed = value
    if callback.is_valid():
        check_box.toggled.connect(callback)
    parent.add_child(check_box)
    return check_box

static func line(parent: Node) -> void:
    parent.add_child(HSeparator.new())
