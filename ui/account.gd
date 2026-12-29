extends "res://ui/dialog.gd"

const Character := preload("res://world/character.gd")
const Catalog := preload("res://world/catalog.gd")
const Portrait := preload("res://ui/portrait.gd")

signal settings_requested
signal login(remember: bool, restore: bool)
signal request(opcode: int, payload: Dictionary)
signal offline
signal logout
signal cancel

var draft: Character
var _characters := []
var _submit: Button
var _bar: ProgressBar
var _remaining: Label
var _portrait: Portrait
var _remember := false
var _realm := ""

func sign_in(realm: String, detail := "") -> void:
    _realm = realm
    _characters = []
    draft = null
    open("Join the world", "Voxilian    /    Online", 508, 420)
    UI.note(body, "Sign in with your browser, then return here to choose a character.")
    UI.label(body, realm, &"Tag", true)
    UI.check(body, "Remember me in the system keyring", _remember,
        func(on): _remember = on)
    UI.button(body, "Open browser", _login.bind(false), "SignIn", true).grab_focus()
    UI.button(body, "Use saved login", _login.bind(true), "Restore")
    UI.button(footer, "Main menu", offline.emit)
    message(detail)

func _login(restore: bool) -> void:
    waiting("Connecting", "Contacting the sign-in server…")
    login.emit(_remember, restore)

func waiting(title: String, detail: String) -> void:
    open(title, "Voxilian    /    Online", 460, 242)
    _bar = ProgressBar.new()
    _bar.indeterminate = true
    _bar.custom_minimum_size.y = 10
    _bar.show_percentage = false
    body.add_child(_bar)
    message(detail, UI.MUTED)
    UI.button(footer, "Cancel", cancel.emit, "Cancel")

func progress(loaded: int, expected: int) -> void:
    if is_instance_valid(_bar) and expected:
        _bar.indeterminate = false
        _bar.max_value = expected
        _bar.value = loaded
        message("Loading terrain    %d / %d" % [loaded, expected], UI.MUTED)

func roster(characters: Array, detail := "") -> void:
    _characters = characters
    draft = null
    open("Choose a character", "Voxilian    /    Online", 544, 388)
    for slot in 2:
        var r := UI.row(body)
        var col := UI.column(r)
        UI.label(col, "SLOT   %02d" % (slot + 1), &"Tag")
        var entry := {}
        for person in characters:
            if person.slot == slot:
                entry = person
        if entry.is_empty():
            UI.note(col, "No character yet")
            UI.button(r, "New character", _new.bind(slot), "Create%d" % slot, true)
        else:
            UI.label(col, entry.name, &"Heading", true)
            # The character-list wire field is the character's base maximum HP.
            UI.note(col, "Base HP %d" % entry.level).name = "BaseHP%d" % slot
            UI.button(r, "Delete", _confirm.bind(entry), "Delete%d" % slot)
            UI.button(r, "Enter", _enter.bind(entry), "Enter%d" % slot, true)
        UI.line(body)
    UI.button(footer, "Sign out", logout.emit, "SignOut")
    UI.button(footer, "Refresh", _send.bind(121, {}), "Refresh")
    message(detail)

func _send(opcode: int, payload: Dictionary) -> void:
    if is_instance_valid(_submit):
        _submit.disabled = true
    request.emit(opcode, payload)

func message(text: String, tint := UI.GOLD) -> void:
    super.message(text, tint)
    if is_instance_valid(_submit):
        _submit.disabled = false

func _enter(entry: Dictionary) -> void:
    waiting("Entering the world", "Preparing the journey for " + entry.name + "…")
    request.emit(124, {"slot": entry.slot})

func _back() -> void:
    roster(_characters)

func _confirm(entry: Dictionary) -> void:
    open("Delete " + entry.name + "?", "Character    /    Slot %d" % (entry.slot + 1), 486, 250)
    UI.note(body, "This removes the character and their belongings from your account. You cannot undo it here.")
    UI.button(footer, "Keep character", _back, "Keep", true).grab_focus()
    _submit = UI.button(footer, "Delete permanently", _send.bind(123, {"slot": entry.slot}), "Confirm")
    _submit.add_theme_color_override("font_color", UI.CORAL)

func _new(slot: int) -> void:
    draft = Character.new(slot)
    _creation(0)

func _creation(page: int) -> void:
    open("New character", "Voxilian    /    Slot %d" % (draft.slot + 1), 624, 570)
    var tabs := UI.row(header)
    for i in 3:
        var tab := UI.button(tabs, ["Identity", "Attributes", "Abilities"][i],
            _creation.bind(i), "", page == i)
        UI.grow(tab)
    _remaining = UI.label(header, "", &"Tag", true)
    match page:
        0: _identity()
        1: _stats()
        2: _abilities()
    UI.button(footer, "Back", _back)
    if page < 2:
        UI.button(footer, "Next", _creation.bind(page + 1), "NextStep")
    _submit = UI.button(footer, "Create character", _create, "Create", true)
    UI.grow(_submit)
    _update_budget()

func _identity() -> void:
    var r := UI.row(body)
    _portrait = Portrait.new()
    _portrait.draft = draft
    _portrait.custom_minimum_size = Vector2(102, 106)
    r.add_child(_portrait)
    var col := UI.column(r)
    UI.label(col, "NAME    /    3–16 CHARACTERS", &"Tag")
    var edit := UI.field(col, "Name", "CharacterName", 64)
    edit.text = draft.title
    edit.text_changed.connect(func(value): draft.title = value)
    edit.grab_focus()
    edit.caret_column = edit.text.length()
    UI.note(col, "Start in Saltwind with Blink, a mace and 500 coins.")
    var grid := GridContainer.new()
    grid.columns = 4
    body.add_child(grid)
    for row in [["Body", "gender", ["A", "B", "C"]], ["Hair", "hair_style", ["Crop", "Sweep", "Long", "None"]],
            ["Hair tint", "hair_color", ["Chestnut", "Ash", "Flax", "Coal", "Copper"]],
            ["Skin", "skin_tone", ["Honey", "Umber", "Almond", "Bronze", "Rose"]]]:
        UI.label(grid, row[0])
        var key: String = row[1]
        UI.grow(UI.options(grid, row[2], draft.get(key), _cosmetic.bind(key)))
    for i in 5:
        UI.label(grid, ["Brows", "Eyes", "Nose", "Mouth", "Mark"][i])
        UI.grow(UI.options(grid, ["I", "II", "III"], draft.parts[i], _face.bind(i)))

func _cosmetic(index: int, key: String) -> void:
    draft.set(key, index)
    _portrait.queue_redraw()

func _face(index: int, part: int) -> void:
    draft.parts[part] = index
    _portrait.queue_redraw()

func _stats() -> void:
    UI.note(body, "Each attribute takes 1–50 points. The balanced preset uses all 200.")
    var effects := ["Melee damage", "Learning and skill gains", "HP recovery and growth",
        "Defense", "Mana", "Accuracy, including punches"]
    for i in 6:
        var r := UI.row(body)
        UI.label(r, Character.ATTRIBUTES[i], &"", true)
        UI.note(r, effects[i])
        UI.number(r, 1, 50, draft.stats[i], _attribute.bind(i))
    UI.button(body, "Reset attributes", _reset_attributes)

func _attribute(value: float, index: int) -> void:
    draft.stats[index] = int(value)
    _update_budget()

func _reset_attributes() -> void:
    draft.stats = Character.new(draft.slot).stats
    _creation(1)

func _abilities() -> void:
    UI.note(body, "Blink is free. Spend up to 45 points. Trainers in town can teach more once you qualify.")
    for school in range(7, 0, -1):
        UI.label(body, Catalog.SCHOOLS[school].to_upper(), &"Tag")
        var skill := school == 7
        var pool := Catalog.SKILLS if skill else Catalog.SPELLS
        var ids := draft.skills if skill else draft.spells
        for id in pool:
            var points := Character.cost(skill, id)
            if pool[id].school == school and points:
                var text := "%s    ·    %d pts" % [pool[id].name, points]
                if skill:
                    text += "    ·    " + Catalog.skill_use(id)
                var pick := UI.check(body, text, ids.has(id), _ability.bind(ids, id))
                pick.name = ("PickSkill%d" if skill else "PickSpell%d") % id

func _ability(selected: bool, list: Array, id: int) -> void:
    if selected:
        list.append(id)
    else:
        list.erase(id)
    _update_budget()

func _update_budget() -> void:
    var stat := draft.stat_points()
    var ability := draft.ability_points()
    _remaining.text = "%d attribute points %s    /    %d ability points %s" % [
        absi(stat), "over budget" if stat < 0 else "left",
        absi(ability), "over budget" if ability < 0 else "left"]
    _submit.disabled = stat < 0 or ability < 0
    _remaining.add_theme_color_override("font_color", UI.CORAL if _submit.disabled else UI.MINT)

func _create() -> void:
    var issue := draft.error()
    if issue:
        message(issue)
    else:
        _send(122, draft.payload())

func pause_menu(title: String) -> void:
    open(title, "Online    /    The world stays live", 460, 366)
    UI.button(body, "Resume", hide, "ResumeGame", true).grab_focus()
    UI.button(body, "Settings", settings_requested.emit)
    UI.button(body, "Change character", _send.bind(126, {}), "Leave")
    UI.button(body, "Sign out", logout.emit)
