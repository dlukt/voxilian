extends RefCounted

const PATH := "res://backend/voxilian/seed/world/atlas.toml"
const EXITS := {"west_road": "Western Vaults", "vault_exit": "West Road", "leave_hold": "Saltwind"}
const POINTS := ["N", "NE", "E", "SE", "S", "SW", "W", "NW"]
var areas := []
var places := {}
var portals := {}
var districts := {}
var shrines := {}

func _init() -> void:
    var data := ConfigFile.new()
    if data.load(PATH) != OK:
        return
    for section in data.get_sections():
        var kind := section.get_slice(".", 0)
        var key := section.get_slice(".", 1)
        if kind == "site":
            places[data.get_value(section, "name")] = _xz(data.get_value(section, "position"))
        if kind not in ["portal", "district", "volume"]:
            continue
        var low := _xz(data.get_value(section, "min"))
        var high := _xz(data.get_value(section, "max"))
        var bounds := Rect2(low, high - low)
        match kind:
            "district": districts[key.capitalize()] = bounds
            "portal": portals[EXITS.get(key, key.capitalize())] = bounds.get_center()
            "volume":
                var flags: Array = data.get_value(section, "flags")
                areas.append({"name": key.capitalize(), "bounds": bounds, "flags": flags})
                if "triple_heal" in flags:
                    shrines[key.capitalize()] = bounds.get_center()

static func _xz(values: Array) -> Vector2:
    return Vector2(values[0], values[2])

static func point(mm: Vector3i) -> Vector2:
    return Vector2(mm.x, mm.z) / 1000.0

static func direction(yaw: float) -> String:
    return POINTS[posmod(roundi(yaw * 8 / TAU), 8)]

func district(at: Vector2) -> String:
    for key in districts:
        if districts[key].has_point(at):
            return key
    return "Mainland"

# Smaller volumes can overlap a town. Keep the town's name at its shrine.
func location(at: Vector2) -> String:
    for area in areas:
        if area.bounds.has_point(at):
            return area.name
    return district(at)

func rest_multiplier(at: Vector2) -> int:
    var rate := 1
    for area in areas:
        if not area.bounds.has_point(at):
            continue
        if "triple_heal" in area.flags:
            return 3
        if "sanctuary" in area.flags:
            rate = 2
    return rate

func rules(at: Vector2) -> String:
    var flags := {}
    for area in areas:
        if area.bounds.has_point(at):
            for flag in area.flags:
                flags[flag] = true
    var names := PackedStringArray()
    if flags.has("no_combat"):
        names.append("No combat")
    elif flags.has("no_pk"):
        names.append("No PvP")
    else:
        names.append("PvP allowed")
    var multiplier := rest_multiplier(at)
    if multiplier > 1:
        names.append("%d× vigor recovery" % multiplier)
    for key in ["no_magic", "newbie_area", "sanctuary", "kill_zone", "arena", "safe_death"]:
        if flags.has(key):
            names.append(key.capitalize())
    return "    ·    ".join(names)
