extends Node3D

const State := preload("res://world/state.gd")
const Catalog := preload("res://world/catalog.gd")
const Part := preload("res://view/voxels.gd")
const INK := "231c32"
const LEATHER := "693933"
const GOLD := "ffbf52"
const IVORY := "fff0bc"
const SKIN := ["f1b079", "a35b40", "d18558", "804638", "e0a16a"]
const HAIR := ["74352b", "332638", "b85f38", "42232b", "f9d99d"]

var body := Part.new()
var _joints: Array[Part] = []
var _wings: Array[Part] = []
var _floats := false
var _spin := false

func build(look: Dictionary, handle: int) -> void:
    add_child(body)
    var proto: int = look.proto
    match Catalog.form(look.kind, proto):
        "rat": _rat(proto)
        "crawler": _crawler(proto)
        "beast": _beast(proto)
        "plant": _plant(proto)
        "slime": _slime(proto)
        "wing": _insect(proto)
        "spirit": _spirit(proto)
        "person": _person(look.kind, proto, look.get("traveler", handle))
        _: _object(look.kind, proto)
    body.build()

func pose(phase: float, stride: float) -> void:
    for i in _joints.size():
        _joints[i].rotation.x = stride if i % 2 == 0 else -stride
    for i in _wings.size():
        _wings[i].rotation.z = sin(phase * 9.0) * (0.65 if i == 0 else -0.65)
    if _floats:
        body.position.y = sin(phase * 2.8) * 0.07
    if _spin:
        body.rotation.y = phase * 0.8

func _joint(x: float, y: float, z: float) -> Part:
    var joint := Part.new()
    joint.position = Vector3(x, y, z) * Part.UNIT
    add_child(joint)
    _joints.append(joint)
    return joint

func _person(kind: int, proto: int, handle: int) -> void:
    var npc := kind == State.NPC
    var hostile := kind == State.HOSTILE
    var seed_index := handle if kind == State.PLAYER else proto
    var coat: String = Catalog.COATS[seed_index % Catalog.COATS.size()]
    var trim := GOLD if npc else "f2754c"
    var skin: String = SKIN[seed_index % SKIN.size()]
    var hair: String = HAIR[(seed_index + 4) % HAIR.size()]
    var role: String = Catalog.MOBS.get(proto, {}).get("role", "")
    if hostile:
        coat = "6a3744"
        trim = "d35442"
        skin = "a3b46b"
        hair = "54394b"
        if proto in [1005, 1006, 1010, 1034, 1039, 1040, 1053, 1063]:
            skin = "e8d591"
            hair = "b9ac8b"
        elif proto in [1035, 1060, 1069]:
            skin = "8d9198"
            hair = "bdcdd2"
    elif role == "banker":
        coat = "334678"
    elif role == "priest":
        coat = "ffe7c0"
    elif proto == 2022:
        coat = "158971"
        hair = "753b2b"
    elif kind == State.PLAYER:
        coat = "3e6ba6"
    body.box(0, 18, 0, 10, 12, 6, coat)
    body.box(0, 13, 0, 11, 3, 7, coat)
    body.box(0, 15, 0, 11, 2, 7, LEATHER)
    body.box(0, 15, -3.7, 3, 2, 1, GOLD)
    body.box(0, 20, -3, 1, 7, 1, INK)
    body.box(0, 24, 0, 11, 2, 8, trim)
    body.box(2, 22, -4, 2, 4, 1, trim)
    body.box(0, 29, 0, 9, 8, 8, skin)
    body.box(0, 32, 0, 10, 3, 9, hair)
    body.box(0, 28, 3, 10, 6, 3, hair)
    body.box(-2, 30, -4, 4, 2, 1, hair)
    body.box(0, 26.4, -4, 2.4, 0.45, 0.5, LEATHER)
    for side in [-1, 1]:
        body.box(4.5 * side, 29, 0, 1, 4, 7, hair)
        body.box(4.7 * side, 27.8, 0, 1, 2, 2, skin)
        body.box(2.4 * side, 28.5, -4, 1.3, 2, 0.5, INK)
        body.box(2.4 * side, 29, -4.25, 0.8, 0.8, 0.2, "f93326" if hostile else IVORY)
        if hostile:
            body.box(2.7 * side, 30.1, -4.5, 4, 1, 1, INK, side * 0.25)
            body.box(2 * side, 26, -4.3, 1, 2, 1, IVORY)
        elif role == "banker":
            body.box(2.4 * side, 28.5, -4.4, 3.8, 2.9, 0.4, GOLD)
            body.box(2.4 * side, 28.5, -4.7, 2.6, 1.8, 0.4, "4c859e")
        _leg(side, hostile)
    for side in [1, -1]:
        var arm := _joint(side * 7, 22, 0)
        arm.box(0, -1.5, 0, 4, 7, 6, coat)
        arm.box(0, 1, 0, 4.5, 1, 6.5, trim)
        arm.box(0, -6.5, 0, 3.5, 3, 5, LEATHER)
        arm.box(0, -9.5, -0.5, 3.5, 3, 4.5, skin)
        arm.build()
    if hostile:
        body.box(0, 33, 0, 12, 2, 11, "585064")
        for side in [-1, 1]:
            body.box(6 * side, 34, 0, 3, 5, 4, "d7c698", side * -0.45)
            body.box(7.5 * side, 37, 0, 1.5, 3, 2, IVORY)
        body.box(7, 16, -3, 2, 15, 2, LEATHER)
        body.box(7, 25, -3, 5, 6, 5, "9392a5")
    elif role in ["trainer", "priest"]:
        body.box(0, 8, 0, 12, 9, 8, coat)
        body.box(0, 3, 0, 13, 2, 9, trim)
        body.box(0, 33, -0.5, 14, 1, 12, LEATHER)
        body.box(0, 35, 0, 10, 3, 9, coat)
        body.box(-1, 37, 0, 7, 2, 7, coat)
        body.box(-2, 39, 0, 4, 2, 5, GOLD)
        body.box(8, 16, -3, 1.3, 32, 1.3, LEATHER)
        body.box(8, 32, -3, 4, 4, 4, "59ded8", PI / 4)
    elif npc:
        _vendor(proto, role, coat)
    else:
        body.box(0, 19, 4, 11, 10, 2, trim)
        body.box(0, 33, 0, 8, 3, 8, hair)
        body.box(0, 18, 5.2, 8, 8, 3, LEATHER)
        body.box(0, 20, 6.7, 8.4, 3, 1, "b56b40")
        body.box(0, 18, 7, 2, 2, 1, GOLD)

func _leg(side: int, hostile: bool) -> void:
    var leg := _joint(2.5 * side, 13, 0)
    leg.box(0, -4, 0, 4, 8, 5, "4b3744" if hostile else "34435a")
    leg.box(0, -10, 0, 4.5, 6, 5.5, "4a302e")
    leg.box(0, -11.5, -3.75, 4.5, 3, 2, LEATHER)
    leg.build()

func _vendor(proto: int, role: String, coat: String) -> void:
    body.box(0, 33, -0.5, 12, 1, 12, INK)
    body.box(0, 34.5, 0.5, 10, 2, 9, coat)
    body.box(0, 36, 1, 8, 1, 7, coat)
    body.box(0, 33.9, -4.1, 10, 1, 0.5, GOLD)
    if role == "banker":
        body.box(0, 38, 0, 9, 5, 8, coat)
        body.box(0, 28.5, -4.5, 2, 0.6, 0.4, GOLD)
    elif proto == 2022:
        body.box(-5, 36, 0, 1.4, 5, 2, GOLD, 0.4)
        body.box(-6.5, 38.5, 0, 1, 3, 2, IVORY, 0.4)
        body.box(5, 22, 5, 4, 11, 3, "924f2f")
        for i in 3:
            body.box(4 + i, 29 + i, 5, 0.5, 8, 0.5, GOLD)
            body.box(4 + i, 33 + i, 5, 1, 2, 1, IVORY)
        body.box(-7, 15, -3, 1.2, 13, 1.2, "bd6e3a")
        for side in [-1, 1]:
            body.box(-6, 15 + side * 8, -3, 1.2, 4.5, 1.2, GOLD, -side * 0.5)
            body.box(-4, 15 + side * 11, -3, 1.2, 3, 1.2, "bd6e3a", -side * 0.8)
        body.box(-3, 15, -3, 0.25, 24, 0.25, IVORY)
    else:
        body.box(0, 16, -4, 8, 12, 1, "884630" if proto == 2023 else "eee4c6")
        body.box(0, 13, -4.6, 6, 3, 0.5, "ca916d")
        if proto == 2024:
            body.box(7, 14, -4, 4, 4, 4, "d16bc2")
            body.box(7, 17, -4, 2, 2, 2, GOLD)

func _paws(width: float, length: float, height: float, ink: String) -> void:
    for side in [-1, 1]:
        for end in [-1, 1]:
            var paw := _joint(width * end * side, height, length * end)
            paw.box(0, -height * 0.5, 0, 3, height, 3, ink)
            paw.box(0, 1 - height, -1, 3.2, 2, 5, "ae6b61" if height < 7 else INK)
            paw.build()

func _rat(proto: int) -> void:
    var fur := "eee5db" if proto == 1055 else ("44364f" if proto == 1017 else "865549")
    _paws(4, 5, 5, fur)
    body.box(0, 7, 1, 12, 9, 15, fur)
    body.box(0, 10, 3, 10, 6, 9, fur)
    body.box(0, 8, -8, 10, 8, 7, fur)
    body.box(0, 6, -12, 6, 4, 4, "f1b58d")
    body.box(0, 7, -14, 3, 2.5, 2, "bd5864")
    for s in [-1, 1]:
        body.box(s * 4.5, 12, -6, 4, 5, 2, fur, -s * 0.25)
        body.box(s * 4.5, 12.5, -7, 2.5, 2.5, 1, "e97975")
        body.box(s * 3, 9, -11.5, 2.5, 2.5, 1, INK)
        body.box(s * 3, 9, -12.1, 1.4, 1.4, 0.4, "ff4927")
        body.box(s * 5, 6, -12.5, 6, 0.4, 0.5, IVORY, s * 0.14)
        body.box(s, 4, -13.6, 1, 2.5, 1, IVORY)
    body.box(0, 5, 11, 2, 2, 6, "d78173")
    body.box(2.5, 5, 14, 7, 2, 2, "d78173")
    body.box(5, 5, 17, 1.5, 1.5, 6, "f0957f")

func _crawler(proto: int) -> void:
    var ink := "b43b32" if proto == 1048 else "413346"
    body.box(0, 8, 4, 12, 10, 11, ink)
    body.box(0, 7, -5, 10, 7, 7, ink)
    body.box(0, 13, 5, 4, 1, 6, "d64b38")
    for side in [-1, 1]:
        for i in 4:
            var leg := _joint(side * 4, 7, (i - 1.5) * 4)
            leg.box(side * 3.5, 1, 0, 8, 2, 2, ink, side * 0.34)
            leg.box(side * 8, -2.5, 0, 2, 9, 2, ink, side * 0.26)
            leg.build()
        body.box(side * 2, 7, -9, 2, 2, 1, "ff5028")
        body.box(side * 4, 8, -9, 1, 1, 1, GOLD)
        body.box(side * 2, 4, -9, 1.5, 3, 1.5, IVORY)
    if proto == 1051:
        body.box(0, 11, 11, 4, 12, 4, ink)
        body.box(0, 16, 8, 3, 3, 6, GOLD)

func _beast(proto: int) -> void:
    var hide_color := "f3d9b6" if proto == 1009 else "4c4157"
    _paws(5, 7, 11, hide_color)
    body.box(0, 15, 2, 15, 12, 22, hide_color)
    body.box(0, 17, 6, 15.5, 9, 8, INK)
    body.box(0, 19, -10, 13, 12, 9, hide_color)
    body.box(0, 15, -15, 9, 5, 4, "c4796f")
    for side in [-1, 1]:
        body.box(side * 4, 19, -14.5, 2, 2, 1, INK)
        body.box(side * 7, 24, -10, 2.5, 7, 3, IVORY, -side * 0.5)

func _slime(proto: int) -> void:
    var ink := "71c059" if proto == 1054 else "ad5663"
    body.box(0, 3, 0, 19, 6, 17, ink)
    body.box(0, 8, 0, 15, 7, 13, ink)
    body.box(-2, 13, 1, 8, 3, 8, ink)
    body.box(0, 4, -8.5, 9, 2, 1, INK)
    for s in [-1, 1]:
        body.box(s * 4, 9, -6.5, 3, 3, 1, IVORY)
        body.box(s * 4, 9, -7, 2, 2, 1, INK)

func _plant(proto: int) -> void:
    var bark := "b18357" if proto == 1025 else "784637"
    var leaf := "cc533c" if proto in [1025, 1023] else "528953"
    _paws(4, 4, 8, bark)
    body.box(0, 17, 0, 13, 23, 11, bark)
    body.box(0, 29, 0, 24, 6, 21, leaf)
    body.box(0, 34, 0, 17, 5, 16, leaf)
    body.box(0, 14, -5.5, 8, 2, 1, INK)
    for side in [-1, 1]:
        body.box(side * 4, 20, -5.5, 3, 2, 1, GOLD, side * 0.24)
        body.box(side * 10, 16, 0, 5, 4, 4, bark)
        body.box(side * 12, 21, 0, 4, 10, 4, bark)
        body.box(side * 6, 33, -8, 4, 3, 3, IVORY if proto == 1025 else "80a751")

func _insect(proto: int) -> void:
    _floats = true
    var shell := "32a094" if proto <= 1015 else "b458a4"
    body.box(0, 21, 3, 5, 5, 17, shell)
    body.box(0, 22, -6, 8, 7, 7, INK)
    for side in [-1, 1]:
        body.box(side * 3, 23, -8, 4, 5, 4, GOLD)
        var wing := Part.new()
        body.add_child(wing)
        wing.position.y = 23 * Part.UNIT
        wing.box(side * 9, 0, -1, 14, 1, 5, "bdebf4")
        wing.box(side * 7, 0, 5, 10, 1, 4, "8cbded")
        wing.build()
        _wings.append(wing)

func _spirit(proto: int) -> void:
    _floats = true
    var glow := "f57d44" if proto == 1067 else "86ccda"
    body.box(0, 19, 0, 11, 18, 8, glow)
    body.box(0, 29, 0, 13, 10, 10, glow)
    body.box(0, 28, -5, 10, 6, 2, INK)
    for side in [-1, 1]:
        body.box(side * 2.5, 29, -6, 2, 2, 1, IVORY)
        body.box(side * 8, 18, 0, 4, 12, 4, "5398bc", side * 0.45)
        body.box(side * 4, 9, 0, 4, 8 + side * 3, 6, "5398bc")

func _object(kind: int, proto: int) -> void:
    match kind:
        State.DROP:
            _spin = true
            _floats = true
            _loot(proto)
        State.REMAINS, State.CARCASS:
            var cloth := "334975" if kind == State.REMAINS else "7d5140"
            body.box(0, 2, 0, 11, 4, 17, cloth)
            body.box(0, 3, -9, 7, 6, 6, "d5bc8d")
            for side in [-1, 1]:
                body.box(2 * side, 4, -12, 1.8, 2, 1, INK)
                body.box(6 * side, 1.5, -1, 3, 3, 11, LEATHER)
                body.box(2.5 * side, 1.5, 11, 4, 3, 9, INK)
        State.NODE:
            body.box(0, 3, 0, 14, 6, 14, "384060")
            body.box(0, 7, 0, 11, 2, 11, GOLD)
            body.box(0, 17, 0, 11, 11, 7, "43a0e6", PI / 4.0)
            body.box(0, 17, 0, 6, 6, 9, "acefea", PI / 4.0)
        State.WALL:
            for i in 5:
                body.box(4 * i - 8, 14, 0, 3.7, 28 + (i % 2) * 6, 8, "ad4754")
                body.box(4 * i - 8, 32, 0, 3, 12 - (i % 2) * 6, 4, "ffad57")
        _:
            _floats = true
            body.box(0, 20, 0, 9, 31, 8, "593683")
            for s in [-1, 1]:
                body.box(s * 7, 20, 0, 4, 23, 6, "9767e8")
                body.box(s * 10, 20, 0, 2, 15, 3, "79e3ee")
                body.box(s * 3, 20, -5, 1, 19, 2, "c7abff", 0.18)

func _loot(proto: int) -> void:
    var kind: String = Catalog.ITEMS.get(proto, {}).get("kind", "")
    if proto == 3:
        body.box(0, 6, 0, 7, 6, 7, "e23a35")
        body.box(0, 9, 0, 1, 3, 1, LEATHER)
        body.box(1.7, 10, 0, 3, 1, 2, "75ba4d", 0.33)
    elif kind == "currency":
        for i in 3:
            body.box(i % 2, 4 + 2 * i, 0, 8, 1.8, 7, GOLD)
    elif kind == "weapon":
        body.box(0, 6, 0, 12, 2, 2, LEATHER, 0.4)
        body.box(-4, 4.5, 0, 5, 5, 5, "accee3", 0.4)
    elif kind == "reagent":
        body.box(0, 5, 0, 4, 5, 4, IVORY)
        body.box(0, 8, 0, 7, 3, 7, "56acc6" if proto == 1002 else "ce6843")
    else:
        body.box(0, 6, 0, 9, 7, 6, "b77542")
        body.box(0, 8, 0, 10, 2, 7, LEATHER)
        body.box(0, 7, 0, 2, 3, 7.5, GOLD)
