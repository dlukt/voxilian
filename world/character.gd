extends RefCounted

const Catalog := preload("res://world/catalog.gd")
const ATTRIBUTES := ["Might", "Intellect", "Stamina", "Agility", "Mysticism", "Aim"]

var slot: int
var title := ""
var gender := 0
var hair_style := 0
var hair_color := 0
var skin_tone := 0
var parts := PackedByteArray([0, 0, 0, 0, 0])
var stats := PackedByteArray([34, 34, 33, 33, 33, 33])
var spells := []
var skills := []

func _init(index: int) -> void:
    slot = index

func stat_points() -> int:
    var left := 200
    for value in stats:
        left -= value
    return left

static func cost(skill: bool, id: int) -> int:
    var data: Dictionary = (Catalog.SKILLS if skill else Catalog.SPELLS).get(id, {})
    if not data.get("offered", false) or (not skill and id == Catalog.FREE_SPELL):
        return 0
    return 10 if data.level == 1 else 25

func ability_points() -> int:
    var left := 45
    for id in spells:
        left -= cost(false, id)
    for id in skills:
        left -= cost(true, id)
    return left

func error() -> String:
    # Preserve the exact input. The server applies NFC before counting and
    # comparing names. A combining sequence can contract during normalization.
    var valid := RegEx.create_from_string("^[\\p{L}\\p{N}\\p{M} '-]+$")
    var combining := RegEx.create_from_string("[\\p{M}\\x{1100}-\\x{11ff}]")
    if (title.length() < 3 or not valid.search(title)
            or (title.length() > 16 and not combining.search(title))):
        return "Use 3–16 letters, numbers, spaces, apostrophes or hyphens."
    for value in stats:
        if value < 1 or value > 50:
            return "Each attribute needs 1–50 points."
    if stat_points() < 0:
        return "Spend at most 200 attribute points."
    for skill in [false, true]:
        var selected := skills if skill else spells
        for id in selected:
            if cost(skill, id) == 0 or selected.count(id) > 1:
                return "Check your starting abilities."
    if ability_points() < 0:
        return "Spend at most 45 ability points."
    return ""

func payload() -> Dictionary:
    return {"slot": slot, "name": title, "gender": gender, "hair_style": hair_style,
        "hair_color": hair_color, "skin_tone": skin_tone, "parts": parts, "stats": stats,
        "spells": spells, "skills": skills}
