extends RefCounted

const State := preload("res://world/state.gd")
const UI := preload("res://ui/widgets.gd")
const Action := preload("res://world/actions.gd")
const Catalog := preload("res://world/catalog.gd")
const Dialog := preload("res://ui/dialog.gd")
const Prefs := preload("res://app/preferences.gd")

var game: Node
var menu: Dialog
var state: State:
    get: return game.state
var selected := 0
var _status: Label
var _rest: Button
var _rest_help: Label
var _practice: Label
var pinned := 0
var pin_skill := false

func _init(owner: Node, dialog: Dialog) -> void:
    game = owner
    menu = dialog

static func item_text(it: Dictionary) -> String:
    return "%s   × %d" % [Catalog.item(it.proto), it.qty]

static func item_detail(it: Dictionary) -> String:
    var info: Dictionary = Catalog.ITEMS.get(it.proto, {})
    var label: String = info.get("kind", "item").capitalize()
    if it.location == State.CONTAINED:
        label += "   ·   Inside bag"
    elif it.slot != "pack":
        label += "   ·   " + it.slot.capitalize()
    if info.has("hits"):
        label += "   ·   %d / %d" % [it.hits, info.hits]
    return label

func pack() -> void:
    selected = 0
    game.open("pack", "Pack & equipment", "Adventurer")
    var rows := state.tree(State.DIRECT)
    _status = UI.label(menu.header, "", &"Tag", true)
    _status.name = "PackStatus"
    var r := UI.row(menu.header)
    _rest = UI.button(r, "", game.rest, "Rest")
    _rest_help = UI.note(menu.header, "")
    _rest_help.name = "RestHelp"
    status()
    UI.button(r, "Safety", game.safety, "Safety")
    UI.button(r, "Abilities", game.book)
    UI.button(r, "Nearby", game.nearby)
    if rows.is_empty():
        UI.note(menu.body, "Your pack is empty.")
    for id in rows:
        var it := state.inventory[id]
        var row := UI.row(menu.body)
        var indent := "    ".repeat(mini(4, state.depth(id)))
        var info := UI.column(row)
        UI.label(info, indent + item_text(it), &"", true)
        UI.note(info, indent + item_detail(it))
        UI.button(row, "Details", item.bind(id), "Item%d" % id)
        UI.line(menu.body)

func status() -> void:
    _rest.text = "Stand" if state.stat(5) else "Rest"
    if state.stat(7):
        _rest_help.text = "Second Wind pauses vigor recovery from rest until it wears off."
    elif state.rest_limit() > 0:
        _rest_help.text = "Rest restores vigor up to %d. HP recovers on its own." % state.rest_limit()
    else:
        _rest_help.text = "Rest restores vigor. HP recovers on its own."
    var health: Dictionary = state.stats.get(State.SELF, {}).get(1, {})
    var base := "Base HP %d    ·    " % health.max if health.has("max") else ""
    _status.text = base + "Stomach %d / 100    ·    Safety %s    ·    %d coins" % [
        state.stat(4), "on" if state.stat(6) else "off", state.count(2)]

func item(id: int) -> void:
    if id not in state.tree(State.DIRECT):
        pack()
        return
    selected = id
    var it := state.inventory[id]
    game.open("item", item_text(it), item_detail(it))
    var info: Dictionary = Catalog.ITEMS.get(it.proto, {})
    UI.button(menu.footer, "Back to pack", pack)
    if it.location == State.CONTAINED:
        UI.note(menu.body, "Take this item out of %s before using it." % Catalog.item(state.inventory[it.container].proto))
        UI.button(menu.body, "Take out", _take.bind(id), "Unpack", true)
        return
    var row := UI.row(menu.body)
    if Action.use(state, id):
        var verb := "Use"
        if info.has("slot"):
            verb = "Equip" if it.slot == "pack" else "Unequip"
        elif info.get("nutrition", 0):
            verb = "Eat"
        elif info.get("kind") == "potion":
            verb = "Drink"
        elif it.proto >= 4101 and it.proto <= 4110:
            verb = "Read"
        elif Catalog.wand(it.proto).get("target") in ["self", "player"]:
            verb = "Use on self"
        UI.button(row, verb, _use.bind(id), "UseItem", true)
    if Catalog.gear(it):
        UI.button(row, "Inspect", _inspect.bind(id), "Inspect")
    UI.button(row, "Drop stack", _drop.bind(id), "Drop")
    if info.has("proficiency"):
        UI.note(menu.body, "Proficiency   " + Catalog.ability(true, info.proficiency))
    if info.get("nutrition", 0):
        UI.note(menu.body, "Nutrition   %d" % info.nutrition)
    if info.has("use_spell"):
        UI.note(menu.body, "Effect   " + Catalog.ability(false, info.use_spell))
    if info.get("kind") == "container":
        UI.label(menu.body, "CONTENTS", &"Tag")
        var count := 0
        for child in state.tree(State.DIRECT):
            var inside := state.inventory[child]
            if inside.container == id:
                count += 1
                UI.button(menu.body, item_text(inside), item.bind(child))
        if not count:
            UI.note(menu.body, "Empty")
    if it.proto == 3103:
        UI.note(menu.body, "Drop the prism on the ground. Three casters within 8 m can perform a ritual together.")
    var wand := Catalog.wand(it.proto)
    if wand:
        if not it.hits:
            UI.note(menu.body, "No charges left.")
        elif wand.target == "equipment":
            UI.button(menu.body, "Identify equipment", equipment.bind(id, true))
        elif state.target and Action.spell_target(state, wand, state.target):
            var title := Catalog.entity(state.appearance(state.target))
            UI.button(menu.body, "Apply to " + title, _wand.bind(id, state.target), "ApplyWand")
        elif wand.target in ["player", "combatant"]:
            var who := "a player" if wand.target == "player" else "a player or creature"
            UI.note(menu.body, "Select %s within %d m using the crosshair or Nearby." % [who, wand.range])
    for dest in state.tree(State.DIRECT):
        if Action.put(state, id, dest):
            UI.button(menu.body, "Put in " + Catalog.item(state.inventory[dest].proto),
                _put.bind(id, dest), "Put%d" % dest)

func _take(id: int) -> void:
    game.send(Action.take(state, id))

func _use(id: int) -> void:
    if not state.direct(id):
        return
    var proto: int = state.inventory[id].proto
    if proto < 7001 or proto > 7007:
        game.send(Action.use(state, id))
        return
    game.open("forget", Catalog.item(proto) + "?", "Permanent change", 492, 286)
    UI.note(menu.body, "Drinking this potion permanently removes eligible learned abilities in this school. You would need to learn them again.")
    UI.button(menu.footer, "Keep potion", item.bind(id), "KeepPotion", true).grab_focus()
    UI.button(menu.footer, "Drink potion", _forget.bind(id), "ConfirmForget")

func _forget(id: int) -> void:
    game.close()
    if state.direct(id):
        game.send(Action.use(state, id))

func _inspect(id: int) -> void:
    if state.direct(id):
        game.send(Action.service("/inspect %d" % id))

func _drop(id: int) -> void:
    if state.direct(id):
        game.send([107, {"item": id}])

func _put(id: int, dest: int) -> void:
    game.send(Action.put(state, id, dest))

func _wand(id: int, target: int) -> void:
    if state.direct(id):
        var it := state.inventory[id]
        if it.hits > 0 and target and Action.spell_target(state, Catalog.wand(it.proto), target):
            game.send(Action.service("/apply %d %d" % [id, target]))
            return
    game.feedback("That wand or target is no longer available.")

func book() -> void:
    game.open("book", "Learned abilities", "Adventurer", 656, 560)
    var weapon := Action.weapon(state)
    var stroke := 430 if not weapon else (425 if weapon.get("proficiency") == 456 else 421)
    var attack := "%s    ·    %s    /    %s" % [weapon.get("name", "Unarmed"),
        _practice_skill(stroke), _practice_skill(weapon.get("proficiency", 450))]
    UI.label(menu.header, attack, &"Tag", true).name = "AttackSkills"
    _practice = UI.note(menu.header, "")
    _practice.name = "PracticeCount"
    practice()
    var target := "None"
    if state.entities.has(state.target):
        target = Catalog.entity(state.appearance(state.target))
    UI.note(menu.header, "Target    %s    ·    Pin an ability to %s." % [target, Prefs.key_name("cast")])
    UI.button(menu.footer, "Pack", pack)
    var skills := state.abilities.skills
    var spells := state.abilities.spells
    if not skills and not spells:
        UI.note(menu.body, "Visit a tutor to learn your first ability.")
    for id in skills:
        _ability(true, id, skills[id])
    for id in spells:
        _ability(false, id, spells[id])

func practice() -> void:
    # Progress belongs to the last weapon proficiency actually used. Equipping
    # a different weapon does not start its count until the first legal swing.
    var prof := state.stat(State.PRACTICE_PROFICIENCY)
    var count := state.stat(State.PRACTICE_SWINGS)
    var threshold := state.practice_threshold()
    var progress := "%d / %d swings" % [count, threshold]
    _practice.add_theme_color_override("font_color", UI.MUTED)
    if prof and prof != Action.weapon(state).get("proficiency", 450):
        _practice.text = "%s    ·    %s. Your next swing starts a new count." % [
            Catalog.ability(true, prof), progress]
    elif count >= threshold:
        _practice.add_theme_color_override("font_color", UI.MINT)
        _practice.text = "%s    ·    Ready. Each hit can improve a skill." % progress
    else:
        _practice.text = "%s    ·    Misses count. Once ready, each hit can improve a skill." % progress

func _practice_skill(id: int) -> String:
    var name := Catalog.ability(true, id)
    var row: Dictionary = state.abilities.skills.get(id, {})
    if not row:
        return name + " unlearned"
    if not row.curmax:
        return name + " suppressed"
    return "%s %d%%" % [name, row.value]

func _ability(skill: bool, id: int, learned: Dictionary) -> void:
    var data: Dictionary = (Catalog.SKILLS if skill else Catalog.SPELLS).get(id, {})
    var r := UI.row(menu.body)
    var text := UI.column(r)
    var label := "%s   ·   %d%%" % [Catalog.ability(skill, id), learned.value]
    UI.label(text, label, &"", true)
    var subtitle := "Skill" if skill else "Spell"
    if data:
        subtitle = "%s   ·   Tier %d" % [Catalog.SCHOOLS[data.school], data.level]
        if skill:
            var use := Catalog.skill_use(id)
            if use:
                subtitle += "   ·   " + use
        else:
            subtitle += "   ·   %d mana" % data.get("mana", 0)
            if data.get("cast_ms", 0):
                subtitle += "   ·   %.1f s" % (data.cast_ms / 1000.0)
    if not learned.curmax:
        subtitle += "   ·   Suppressed"
    UI.note(text, subtitle)
    var key := ("Skill%d" if skill else "Spell%d") % id
    if not Catalog.activatable(skill, id):
        UI.button(r, "Passive" if skill else "Inactive", Callable(), key)
        UI.line(menu.body)
        return
    if skill:
        UI.note(text, "Available below 25 vigor while Second Wind is inactive.")
    elif data.target in ["player", "combatant", "corpse"]:
        UI.note(text, _target_hint(data))
    elif data.effect in ["shadow_rift", "summon_cow", "hunt"]:
        UI.note(text, "Three casters within 8 m of a dropped prism.")
    if data.has("reagents"):
        var reagents := PackedStringArray()
        for reagent in data.reagents:
            reagents.append("%s × %d" % [Catalog.item(reagent), data.reagents[reagent]])
        UI.note(text, ", ".join(reagents))
    var is_pinned := pin_skill == skill and pinned == id
    UI.button(r, "Unpin" if is_pinned else "Pin", _pin.bind(skill, id), "Pin" + key)
    if skill:
        UI.button(r, "Use", cast.bind(true, id, 0), key, true).disabled = not learned.curmax
    elif data.target == "equipment":
        if data.effect in ["bond", "blood_inheritance"]:
            UI.note(text, "Choose gear to lead a prism ritual, or join another caster.")
            UI.button(r, "Join", cast.bind(false, id, 0), "Join%d" % id).disabled = not learned.curmax
        UI.button(r, "Gear", equipment.bind(id, false), key, true).disabled = not learned.curmax
    else:
        var targeted := Action.spell_target(state, data, state.target) and state.target != 0
        if Action.spell_target(state, data, 0):
            if targeted:
                UI.button(r, "Target", cast.bind(false, id, state.target)).disabled = not learned.curmax
            var verb := "Self" if data.target == "player" else "Cast"
            UI.button(r, verb, cast.bind(false, id, 0), key, true).disabled = not learned.curmax
        else:
            var button := UI.button(r, "Target", cast.bind(false, id, state.target), key, true)
            button.disabled = not targeted or not learned.curmax
    UI.line(menu.body)

func _target_hint(data: Dictionary) -> String:
    var who := "Player or creature"
    if data.target == "player":
        who = "Self or player" if Action.spell_target(state, data, 0) else "Another player"
    elif data.target == "corpse":
        who = "Traveler’s remains"
    return "%s   ·   %d m" % [who, data.range]

func _pin(skill: bool, id: int) -> void:
    var y := menu.scroll.scroll_vertical
    pinned = 0 if pinned == id and pin_skill == skill else id
    pin_skill = skill
    book()
    menu.scroll.set_deferred("scroll_vertical", y)

func check_pin() -> void:
    var learned := state.abilities.skills if pin_skill else state.abilities.spells
    if not learned.has(pinned):
        pinned = 0

func equipment(id: int, wand: bool) -> void:
    game.open("gear", "Choose equipment", "Identify" if wand else Catalog.ability(false, id))
    UI.button(menu.footer, "Back", pack if wand else book)
    for handle in state.tree(State.DIRECT):
        var it := state.inventory[handle]
        if state.direct(handle) and Catalog.gear(it):
            var callback := _wand.bind(id, handle) if wand else cast.bind(false, id, handle)
            UI.button(menu.body, "%s    ·    %s" % [item_text(it), it.slot], callback, "Gear%d" % handle)
    if not menu.body.get_child_count():
        UI.note(menu.body, "No direct equipment available.")

func quick(target: int) -> void:
    check_pin()
    if not pinned:
        book()
        return
    var kind: String = Catalog.SPELLS.get(pinned, {}).get("target", "self")
    if not pin_skill and kind == "equipment":
        equipment(pinned, false)
    else:
        if not pin_skill and kind in ["player", "combatant", "corpse"]:
            var data: Dictionary = Catalog.SPELLS[pinned]
            if not Action.spell_target(state, data, target):
                game.feedback("Check your target. " + _target_hint(data))
                return
            cast(false, pinned, target)
        else:
            cast(pin_skill, pinned, 0)

func cast(skill: bool, id: int, target: int) -> void:
    var action := Action.ability(state, skill, id, target)
    if action:
        game.close()
        game.send(action)
    else:
        game.feedback("That ability or target is no longer available.")
