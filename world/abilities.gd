extends RefCounted

# A stat group starts with the total number of rows. Later groups carry
# complete ID/percentage pairs. Keep the last complete list visible meanwhile.
const COUNT := 8
const SPELL := 9
const SKILL := 10
const PROFICIENCY := 11

var revision := 0
var improvements: Array[Dictionary] = []
var spells: Dictionary[int, Dictionary] = {}
var skills: Dictionary[int, Dictionary] = {}
var _spells: Dictionary[int, Dictionary] = {}
var _skills: Dictionary[int, Dictionary] = {}
var _remaining := -1
var _last := Vector2i.ZERO

func apply(rows: Array) -> bool:
    var start := 0
    if rows[0].stat_id == COUNT:
        var total: int = rows[0].value
        if _remaining >= 0 or total < 0 or total > 2 * 65535:
            return false
        _remaining = total
        _last = Vector2i.ZERO
        start = 1
    var fields := rows.size() - start
    if fields % 2 != 0 or fields > 2 * mini(511, _remaining) or (fields == 0 and _remaining > 0):
        return false
    for i in range(start, rows.size(), 2):
        var id: Dictionary = rows[i]
        var pct: Dictionary = rows[i + 1]
        var key := Vector2i(id.stat_id, id.value)
        if (key.x not in [SPELL, SKILL] or key.y < 1 or key.y > 65535 or key <= _last
                or pct.stat_id != PROFICIENCY or pct.min != 1 or pct.max != 99
                or pct.value < 1 or pct.value > 99 or pct.curmax not in [0, 99]):
            return false
        if key.x == SPELL:
            _spells[key.y] = pct
        else:
            _skills[key.y] = pct
        _last = key
        _remaining -= 1
    if _remaining == 0:
        # Compare whole, confirmed lists. Suppression changes availability
        # without changing the learned value. First sightings have no delta.
        improvements.clear()
        _compare(false, spells, _spells)
        _compare(true, skills, _skills)
        revision += 1
        spells = _spells
        skills = _skills
        _spells = {}
        _skills = {}
        _remaining = -1
    return true

func _compare(skill: bool, previous: Dictionary, current: Dictionary) -> void:
    for id in current:
        if previous.has(id) and current[id].value > previous[id].value:
            improvements.append({"skill": skill, "id": id, "before": previous[id].value,
                "after": current[id].value})
