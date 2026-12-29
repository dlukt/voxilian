extends Control

const Navigation := preload("res://ui/navigation.gd")
const Prefs := preload("res://app/preferences.gd")
const Exchange := preload("res://ui/exchange.gd")
const Services := preload("res://ui/services.gd")
const Adventurer := preload("res://ui/adventurer.gd")
const SPELL_EFFECTS := {4: "Casting…", 5: "Spell failed", 6: "Spell resolved",
    7: "Cast interrupted", 8: "Healed"}
const State := preload("res://world/state.gd")
const Catalog := preload("res://world/catalog.gd")
const Action := preload("res://world/actions.gd")
const UI := preload("res://ui/widgets.gd")
const Dialog := preload("res://ui/dialog.gd")
# The server accepts one swing per second. Allow one extra 20 Hz tick
# on repeats so small differences in delivery time don't cost a swing.
const SWING_MS := 1000
const REPEAT_MS := SWING_MS + 50

signal request(opcode: int, payload: Dictionary)
signal modal(open: bool)

var menu := Dialog.new()
var navigation := Navigation.new(self)
var exchange := Exchange.new(self, menu)
var services := Services.new(self, menu)
var adventurer := Adventurer.new(self, menu)
var state: State
var lines: Array[String] = []
var channel := 1
var aim := 0
var _held_target := 0
var _held_action: StringName
var _last_swing := -REPEAT_MS
var _pack_revision := 0
var _ability_revision := 0
var _base_hp := 0
var _practice_prof := 0
var _swings := {}
var _queued := false
var _panel := ""
var _panel_target := 0
var _vendor := 0
var _quotes: Array[Callable] = []
var _expires := 0
var _log := Label.new()
var _gain := Label.new()
var _gain_expires := 0
var _hint := Label.new()
var _prompt := Label.new()
var _chat := PanelContainer.new()
var _history := RichTextLabel.new()
var _edit: LineEdit
var _coins: Label

func _ready() -> void:
    hide()
    mouse_filter = Control.MOUSE_FILTER_IGNORE
    set_anchors_and_offsets_preset(Control.PRESET_FULL_RECT)
    _label(navigation.compass, Control.PRESET_TOP_RIGHT, Vector4(-146, 20, -22, 67))
    # Share the shortcut bar so a close target stays visible under the crosshair.
    var bar := Vector4(-376, -55, 376, -18)
    _label(_hint, Control.PRESET_CENTER_BOTTOM, bar)
    update_bindings()
    _label(_prompt, Control.PRESET_CENTER_BOTTOM, bar)
    _prompt.add_theme_color_override("font_color", UI.GOLD)
    _prompt.clip_text = true
    _label(_gain, Control.PRESET_CENTER_TOP, Vector4(-145, 20, 145, 67))
    _gain.name = "Improvement"
    _gain.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
    _gain.add_theme_color_override("font_color", UI.MINT)
    _gain.hide()
    _label(_log, Control.PRESET_BOTTOM_LEFT, Vector4(20, -70, 450, -70))
    _log.name = "Messages"
    _log.grow_vertical = Control.GROW_DIRECTION_BEGIN
    _log.horizontal_alignment = HORIZONTAL_ALIGNMENT_LEFT
    _log.vertical_alignment = VERTICAL_ALIGNMENT_BOTTOM
    _log.autowrap_mode = TextServer.AUTOWRAP_WORD_SMART
    _log.max_lines_visible = 3
    add_child(_chat)
    _chat.set_anchors_preset(Control.PRESET_CENTER_BOTTOM)
    _chat.offset_left = -310
    _chat.offset_right = 310
    _chat.offset_top = -354
    _chat.offset_bottom = -18
    var column := UI.column(_chat)
    _history.name = "History"
    _history.bbcode_enabled = false
    _history.scroll_following = true
    _history.size_flags_vertical = Control.SIZE_EXPAND_FILL
    _history.add_theme_font_size_override("normal_font_size", 15)
    column.add_child(_history)
    UI.line(column)
    var r := UI.row(column)
    UI.options(r, Action.CHANNELS.values(), 0, func(i): channel = Action.CHANNELS.keys()[i])
    _edit = UI.field(r, "Speak to nearby players", "ChatText")
    _edit.text_submitted.connect(submit)
    UI.button(r, "Send", func(): submit(_edit.text), "SendChat", true)
    _chat.hide()
    add_child(menu)
    menu.name = "Menu"
    _prompt.hide()

func _label(node: Label, preset: Control.LayoutPreset, offsets: Vector4) -> void:
    add_child(node)
    node.set_anchors_preset(preset)
    node.offset_left = offsets.x
    node.offset_top = offsets.y
    node.offset_right = offsets.z
    node.offset_bottom = offsets.w
    node.vertical_alignment = VERTICAL_ALIGNMENT_CENTER
    node.horizontal_alignment = HORIZONTAL_ALIGNMENT_CENTER
    node.add_theme_stylebox_override("normal", get_theme_stylebox("panel", "PanelContainer"))
    node.mouse_filter = Control.MOUSE_FILTER_IGNORE

func begin(world: State) -> void:
    end()
    state = world
    _pack_revision = state.pack_revision
    _ability_revision = state.abilities.revision
    _base_hp = state.stats.get(State.SELF, {}).get(1, {}).get("max", 0)
    _practice_prof = state.stat(State.PRACTICE_PROFICIENCY)
    _swings = state.stats.get(State.SELF, {}).get(State.PRACTICE_SWINGS, {})
    show()
    _hint.show()
    feedback("Aim at a shopkeeper and press %s. %s shows what’s nearby." % [Prefs.key_name("interact"), Prefs.key_name("nearby")])

func end() -> void:
    stop_attacking()
    _last_swing = -REPEAT_MS
    state = null
    navigation.waypoint = ""
    lines.clear()
    _gain_expires = 0
    _gain.text = ""
    _gain.hide()
    _log.text = ""
    _history.clear()
    adventurer.pinned = 0
    adventurer.selected = 0
    _log.hide()
    _prompt.hide()
    _chat.hide()
    _edit.clear()
    menu.hide()
    UI.empty(menu.body)
    UI.empty(menu.header)
    UI.empty(menu.footer)
    _panel = ""
    _vendor = 0
    _quotes.clear()
    aim = 0
    hide()

func busy() -> bool:
    return menu.visible or _chat.visible

func close() -> void:
    _vendor = 0
    _quotes.clear()
    _panel = ""
    menu.hide()
    _chat.hide()
    _edit.clear()
    _hint.show()
    _refresh_log()
    modal.emit(false)

func refocus() -> void:
    if _chat.visible:
        _edit.grab_focus()

func chat() -> void:
    if state == null:
        return
    modal.emit(true)
    _hint.hide()
    _prompt.hide()
    _chat.show()
    _history.text = "\n".join(lines)
    _history.scroll_to_line(maxi(0, _history.get_line_count() - 1))
    _edit.grab_focus()
    _refresh_log()

func submit(text: String) -> void:
    var command := Action.say(channel, text)
    if command.is_empty():
        feedback("Enter plain text up to 512 UTF-8 bytes. Use service menus for commands.")
        _edit.grab_focus()
        return
    send(command)
    close()

func send(action: Array) -> void:
    if action.is_empty() or not state:
        feedback("That action is no longer available.")
        return
    request.emit(action[0], action[1])

func receive(code: int, p: Dictionary) -> void:
    if state == null:
        return
    match code:
        206, 211:
            if code == 206 and p.entity == _panel_target and _panel in ["book", "item"]:
                _schedule_refresh()
            if state.pack_revision != _pack_revision:
                _pack_revision = state.pack_revision
                _refresh_quotes()
                if _panel in ["pack", "item", "gift", "book"]:
                    _schedule_refresh()
                elif _panel == "forget" and not state.direct(adventurer.selected):
                    pack()
            if _panel in ["social", "gift", "offer", "trade"] and not state.entities.has(exchange.contact):
                close()
                feedback("The other traveler left.")
            if _panel == "trade" and not state.trade:
                menu.message("Updating the offer…")
                for control in menu.footer.get_children():
                    control.disabled = true
            if _panel == "bank" and not state.entities.has(services.npc):
                close()
                feedback("You left the bank.")
            if _vendor and not state.entities.has(_vendor):
                close()
                feedback("You left the shop.")
        207, 208:
            if p.entity != State.SELF:
                return
            var base: int = state.stats.get(State.SELF, {}).get(1, {}).get("max", 0)
            if _base_hp > 0 and base > _base_hp:
                _improved("Base HP    %d → %d" % [_base_hp, base])
            _base_hp = base
            if _panel == "pack":
                adventurer.status()
            if code == 208 and p.stats[0].stat_id == State.PRACTICE_PROFICIENCY:
                _track_practice()
            if state.abilities.revision != _ability_revision:
                _ability_revision = state.abilities.revision
                for change in state.abilities.improvements:
                    _improved("%s    %d%% → %d%%" % [Catalog.ability(change.skill, change.id),
                        change.before, change.after])
                adventurer.check_pin()
                _refresh_quotes()
                if _panel == "book":
                    _schedule_refresh()
        212:
            if _panel in ["social", "offer", "trade"]:
                exchange.review()
            else:
                feedback("Trade offered. Press %s to review." % Prefs.key_name("trade"))
        213:
            if _panel in ["offer", "trade"]:
                close()
            feedback("Trade completed." if p.ok else "Trade cancelled.")
        210:
            if p.target in [State.SELF, state.target] or (
                    Vector3(p.pos).distance_to(Vector3(state.entities[State.SELF].pos)) < 10000.0):
                _report_effect(p.id, p.target)
        214:
            if p.victim == State.SELF:
                if busy():
                    close()
                feedback("You fell in battle.")
            elif state.entities.has(p.victim):
                feedback(Catalog.entity(state.appearance(p.victim)) + " fell in battle.")
        215:
            feedback("Walk north to leave the Underworld." if p.pos.x >= 416000 else "You returned home.")
        209:
            var sender := "You" if p.from == State.SELF else "Traveler"
            if p.from != State.SELF and state.entities.has(p.from):
                sender = Catalog.entity(state.appearance(p.from))
            var title: String = Action.CHANNELS.get(p.channel, "Nearby")
            if p.channel == 0:
                if _panel == "bank":
                    services.refresh()
                feedback("Private    ·    " + p.text)
            elif p.from == State.SELF and p.channel == 1 and _panel == "social":
                # The gateway acknowledges gift consent on the player's speech channel.
                feedback(p.text)
            else:
                feedback("%s  /  %s    %s" % [title, sender, p.text], false)

func _report_effect(effect: int, target: int) -> void:
    # 210 identifies the target. Attributing the attack to the selected
    # foe (or the player) would be unreliable in a group fight.
    var mine := target == State.SELF
    var who := "You" if mine else "Someone nearby"
    if not mine and state.entities.has(target):
        who = Catalog.entity(state.appearance(target))
    match effect:
        1:
            feedback("Miss. You took no damage." if mine else "An attack missed %s." % who, false)
        2:
            var message := "You were hit." if mine else "%s was hit." % who
            if mine:
                # HP comes from the private status update, never from a hit animation.
                var hp: Dictionary = state.stats.get(State.SELF, {}).get(1, {})
                if hp.get("curmax", 0) > 0:
                    message += "    %d / %d HP" % [hp.value, hp.curmax]
            feedback(message, false)
        3:
            feedback("%s took a lethal hit." % who, false)
        _:
            if SPELL_EFFECTS.has(effect):
                feedback(who + "    ·    " + SPELL_EFFECTS[effect], false)

func _track_practice() -> void:
    var prof := state.stat(State.PRACTICE_PROFICIENCY)
    var swings: Dictionary = state.stats[State.SELF].get(State.PRACTICE_SWINGS, {})
    # Announce readiness once. A miss can fill the counter. Only the
    # separate ability update confirms an actual gain.
    if (prof and prof == _practice_prof and swings and _swings
            and swings.max == _swings.max and _swings.value < swings.max and swings.value == swings.max):
        feedback("%d swings    ·    Practice ready. Each hit can improve a skill." % swings.max, false)
    _practice_prof = prof
    _swings = swings
    if _panel == "book":
        adventurer.practice()

func _improved(text: String) -> void:
    # Keep gains visible independently of the three most recent combat events.
    var now := Time.get_ticks_msec()
    var recent := _gain.text.split("\n", false) if now < _gain_expires else PackedStringArray()
    recent.append(text)
    _gain.text = "\n".join(recent.slice(-3))
    _gain_expires = now + 8500
    feedback(text, false)

func feedback(text: String, in_menu := true) -> void:
    lines.append(text)
    if lines.size() > 80:
        lines.pop_front()
        if _chat.visible:
            _history.remove_paragraph(0)
    if _chat.visible:
        _history.add_text("\n" + text)
    _expires = Time.get_ticks_msec() + 8500
    if menu.visible and in_menu:
        menu.message(text)
    _refresh_log()

func _refresh_log() -> void:
    _gain.visible = not busy() and Time.get_ticks_msec() < _gain_expires
    _log.visible = not busy() and not lines.is_empty() and Time.get_ticks_msec() < _expires
    if not _log.visible:
        return
    # Fit whole messages first. A long reply can still use all three
    # lines, with the full text available in chat.
    var recent := lines.slice(-3)
    _log.lines_skipped = 0
    _log.text = "\n".join(recent)
    while recent.size() > 1 and _log.get_line_count() > 3:
        recent.pop_front()
        _log.text = "\n".join(recent)
    _log.lines_skipped = maxi(0, _log.get_line_count() - 3)

func update(camera: Camera3D, captured: bool, now := Time.get_ticks_msec()) -> void:
    if state == null:
        return
    navigation.heading(camera, Navigation.Atlas.point(state.entities[State.SELF].pos))
    if not _chat.visible and now >= _expires:
        _log.hide()
    if _gain.visible and now >= _gain_expires:
        _gain.hide()
    if not captured or busy():
        stop_attacking()
        _hint.hide()
        _prompt.hide()
        return
    if _held_target and (state.dead or state.target != _held_target or not _can_repeat_attack(_held_target)):
        stop_attacking()
    aim = Action.pick(state, camera.global_position, -camera.global_basis.z)
    var handle := _held_target if _held_target else (aim if aim else state.target)
    if not handle or not state.entities.has(handle):
        _prompt.hide()
        _hint.show()
        return
    var title := Catalog.entity(state.appearance(handle))
    var meters := Action.distance(state, handle)
    var hint := "Approach"
    var in_range := Action.in_range(state, handle)
    if _held_target:
        var status := "Attacking" if in_range else "Move closer"
        hint = "%s  ·  Release %s to stop" % [status, Prefs.key_name(_held_action)]
    elif in_range and _can_repeat_attack(handle):
        hint = "Hold %s or %s to attack" % [Prefs.key_name("interact"), Prefs.key_name("attack")]
    elif in_range:
        var verb := "Interact"
        match state.appearance(handle).kind:
            State.DROP: verb = "Pick up"
            State.HOSTILE: verb = "Attack"
            State.NODE: verb = "Meld"
            State.PLAYER: verb = "Trade"
            State.REMAINS, State.CARCASS: verb = "Inspect"
        hint = Prefs.key_name("interact") + "   " + verb
    _hint.hide()
    _prompt.text = "%s    ·    %.1f m    /    %s" % [title, meters, hint]
    _prompt.show()
    if _held_target and in_range and now - _last_swing >= REPEAT_MS:
        attack(_held_target, now)

func handle_input(event: InputEvent) -> bool:
    if _held_target and event.is_action_released(_held_action):
        stop_attacking()
        return true
    if busy():
        if (event.is_action_pressed("release_mouse")
                or (_panel in ["pack", "item"] and event.is_action_pressed("show_pack"))
                or (_panel in ["map", "guide"] and event.is_action_pressed("map"))
                or (_panel == "book" and event.is_action_pressed("abilities"))):
            close()
            return true
        return false
    var target := aim if aim else state.target
    if event.is_action_pressed("chat"):
        chat()
    elif event.is_action_pressed("show_pack"):
        pack()
    elif event.is_action_pressed("abilities"):
        book()
    elif event.is_action_pressed("attack"):
        _press_target(target, &"attack")
    elif event.is_action_pressed("cast"):
        adventurer.quick(target)
    elif event.is_action_pressed("pickup"):
        if state.entities.get(target, {}).get("kind") == State.DROP:
            interact(target)
        else:
            nearby()
    elif event.is_action_pressed("rest"):
        rest()
    elif event.is_action_pressed("safety"):
        safety()
    elif event.is_action_pressed("trade"):
        exchange.social(target)
    elif event.is_action_pressed("map"):
        navigation.open()
    elif event.is_action_pressed("nearby"):
        nearby()
    elif event.is_action_pressed("interact"):
        _press_target(target, &"interact")
    elif event.is_action_pressed("capture_mouse"):
        state.focus(aim)
    else:
        return false
    return true

func _can_repeat_attack(handle: int) -> bool:
    # A player can look like a monster. Never repeat an attack against a player.
    if state.entities.get(handle, {}).get("kind") != State.HOSTILE:
        return false
    var look := state.appearance(handle)
    return look.kind == State.HOSTILE and not (look.flags & 1)

func _press_target(handle: int, action: StringName) -> void:
    if _held_target:
        return
    if not _can_repeat_attack(handle):
        if action == &"interact":
            interact(handle)
        else:
            attack(handle)
        return
    if state.dead:
        return
    # A hold belongs to the original action and handle. Never re-run
    # interact() on whatever moves under the crosshair after this press.
    state.focus(handle)
    _held_target = handle
    _held_action = action
    var now := Time.get_ticks_msec()
    if Action.in_range(state, handle) and now - _last_swing >= SWING_MS:
        attack(handle, now)

func stop_attacking() -> void:
    _held_target = 0
    _held_action = &""

func interact(handle: int) -> void:
    if not state.entities.has(handle):
        nearby()
        return
    state.focus(handle)
    if not Action.in_range(state, handle):
        feedback("Move within %d m to interact." % Action.reach(state, handle))
        return
    var entry := state.entities[handle]
    if state.shops.has(handle):
        market(handle)
    elif entry.kind == State.NPC and Catalog.MOBS.get(entry.proto, {}).get("role") == "banker":
        services.bank(handle)
    elif entry.kind == State.PLAYER:
        exchange.social(handle)
    elif entry.kind == State.HOSTILE:
        attack(handle)
    elif entry.kind == State.NODE:
        send([105, {"kind": 2, "id": handle}])
    elif entry.kind == State.DROP:
        send(Action.take(state, handle))
    elif entry.kind in [State.REMAINS, State.CARCASS]:
        feedback("Look beside the remains for dropped items.")
    else:
        feedback(Catalog.entity(state.appearance(handle)))

func open(panel: String, title: String, tag: String, width := 590, height := 510) -> void:
    _panel = panel
    _panel_target = state.target
    _vendor = 0
    _quotes.clear()
    _hint.hide()
    _prompt.hide()
    _log.hide()
    _gain.hide()
    modal.emit(true)
    menu.open(title, tag, width, height)
    UI.button(menu.footer, "Close", close, "Dismiss")

func market(vendor: int) -> void:
    var proto: int = state.entities[vendor].proto
    var trainer: bool = Catalog.MOBS.get(proto, {}).get("role") == "trainer"
    open("market", Catalog.entity(state.appearance(vendor)), "Lessons" if trainer else "Market")
    _vendor = vendor
    _coins = UI.label(menu.header, "", &"Tag")
    if trainer:
        services.trials(vendor, proto)
    var offers := state.shops[vendor].duplicate()
    if not trainer:
        offers.sort_custom(func(a, b): return a.price < b.price)
    for offer in offers:
        var row := UI.row(menu.body)
        var desc := UI.column(row)
        var title := Catalog.listing(proto, offer.listing)
        UI.label(desc, title if trainer else "%s    × %d per lot" % [title, offer.qty], &"", true)
        var price := UI.note(desc, "")
        price.name = "Price%d" % offer.listing
        var lots: SpinBox
        if not trainer:
            lots = UI.number(row, 1, 65535 / maxi(1, offer.qty), 1)
            lots.name = "Lots%d" % offer.listing
            lots.value_changed.connect(_refresh_quotes.unbind(1))
        var buy := UI.button(row, "Learn" if trainer else "Buy", _buy.bind(vendor, offer.listing, lots),
            "Buy%d" % offer.listing, true)
        _quotes.append(_quote.bind(proto, offer, lots, price, buy))
        UI.line(menu.body)
    _refresh_quotes()

func _refresh_quotes() -> void:
    if not _vendor:
        return
    _coins.text = "%d coins in pack" % state.count(2)
    for update_price in _quotes:
        update_price.call()

func _quote(proto: int, offer: Dictionary, lots: SpinBox, price: Label, buy: Button) -> void:
    if not lots:
        var skill: bool = offer.listing >= Catalog.SKILL_OFFSET
        var known := state.abilities.skills if skill else state.abilities.spells
        var id: int = offer.listing % Catalog.SKILL_OFFSET
        var data: Dictionary = (Catalog.SKILLS if skill else Catalog.SPELLS).get(id, {})
        buy.disabled = known.has(id)
        if buy.disabled:
            price.text = "Learned %d%%" % known[id].value
        else:
            price.text = "%d coins" % offer.price if offer.price else "Free lesson"
        if data:
            price.text += "    ·    Tier %d" % data.level
        if skill and Catalog.skill_use(id):
            price.text += "    ·    " + Catalog.skill_use(id)
        return
    var n := int(lots.value)
    price.text = "%d for %d coins" % [n * offer.qty, n * offer.price]
    var item: int = Catalog.LISTINGS.get(proto, {}).get(offer.listing, 0)
    if item:
        price.text += "    ·    %d in pack" % state.count(item)
    var color := UI.CORAL if n * offer.price > state.count(2) else UI.MUTED
    price.add_theme_color_override("font_color", color)

func _buy(vendor: int, listing: int, lots: SpinBox) -> void:
    send(Action.buy(state, vendor, listing, int(lots.value) if lots else 1))

func pack() -> void:
    adventurer.pack()

func book() -> void:
    adventurer.book()

func _schedule_refresh() -> void:
    if not _queued:
        _queued = true
        _refresh_panel.call_deferred()

func _refresh_panel() -> void:
    _queued = false
    if state == null:
        return
    var y := menu.scroll.scroll_vertical
    match _panel:
        "pack": pack()
        "book": book()
        "gift": exchange.gift()
        "item": adventurer.item(adventurer.selected)
        _: return
    menu.scroll.set_deferred("scroll_vertical", y)

func attack(handle: int, now := Time.get_ticks_msec()) -> void:
    var action := Action.attack(state, handle)
    if action and state.focus(handle):
        _last_swing = now
        send(action)
    else:
        feedback("Aim at a creature or another player to attack.")

func rest() -> void:
    stop_attacking()
    send([115, {"state": int(not state.stat(5))}])

func safety() -> void:
    if not state.stat(6):
        send([119, {}])
        return
    open("safety", "Turn safety off?", "Player combat", 444, 244)
    UI.note(menu.body, "Turning safety off lets you attack other players where combat is allowed.")
    UI.button(menu.footer, "Turn off", _unsafe, "DisableSafety")

func _unsafe() -> void:
    close()
    if state.stat(6):
        send([119, {}])

func nearby() -> void:
    open("nearby", "Nearby", "Select a target or interact")
    var candidates := []
    for id in state.entities:
        if id == State.SELF or state.stat(14, id) & 1:
            continue
        if Action.distance(state, id) <= 16.0:
            candidates.append(id)
    candidates.sort_custom(func(a, b): return Action.distance(state, a) < Action.distance(state, b))
    if candidates.is_empty():
        UI.note(menu.body, "Nothing close by.")
    for id in candidates:
        var row := UI.row(menu.body)
        var size := Action.distance(state, id)
        var title := Catalog.entity(state.appearance(id))
        UI.label(row, "%s    ·    %.1f m" % [title, size], &"", true)
        UI.button(row, "Select", _select.bind(id), "Focus%d" % id)
        if Action.in_range(state, id):
            UI.button(row, "Interact", _interact.bind(id), "Near%d" % id, true)

func _select(handle: int) -> void:
    if state.focus(handle):
        close()

func _interact(handle: int) -> void:
    close()
    interact(handle)

func update_bindings(remote := false) -> void:
    _hint.text = "%s to look  ·  F2 %s  ·  %s Interact  ·  %s Pack  ·  %s Abilities  ·  %s Chat  ·  Esc Menu" % [
        Prefs.look_hint(remote), "lock" if remote else "drag", Prefs.key_name("interact"), Prefs.key_name("show_pack"),
        Prefs.key_name("abilities"), Prefs.key_name("chat")]
    _hint.clip_text = true
