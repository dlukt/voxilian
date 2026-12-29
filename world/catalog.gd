extends "res://world/catalog_data.gd"

const SCHOOLS := ["", "Shalille", "Qor", "Kraanan", "Faren", "Riija", "Jala", "Skills"]
const SKILL_OFFSET := 32768
const FREE_SPELL := 32
const SECOND_WIND := 405
const INACTIVE_SPELLS := [88, 139, 170, 171, 172, 173, 174]
const COATS := ["456cc0", "348882", "b1445e", "8165b1", "3e767e", "c06837"]
const COAT_NAMES := ["Blue", "Teal", "Red", "Violet", "Pine", "Copper"]

static func item(id: int) -> String:
    return ITEMS.get(id, {}).get("name", "Item %d" % id)

# Only a single piece of direct gear can be inspected or enchanted.
# Quiver stacks are equippable, but cannot carry enchantments.
static func gear(it: Dictionary) -> bool:
    return it.qty == 1 and ITEMS.get(it.proto, {}).get("kind") in ["weapon", "armor", "shield"]

# Most wands inherit their targeting rules from a linked spell. The four
# special implements and intrinsic Slitherbolt are outside the player book.
static func wand(proto: int) -> Dictionary:
    match proto:
        4205, 4214: return {"target": "combatant", "harmful": true, "range": 16}
        4207: return {"target": "player", "range": 16}
        4213: return {"target": "combatant", "harmful": true, "range": 32}
        4215: return {"target": "room", "range": 20}
    if proto >= 4201 and proto <= 4215:
        return SPELLS[ITEMS[proto].use_spell]
    return {}

static func ability(skill: bool, id: int) -> String:
    if not skill and id == 117:
        return "Slitherbolt"
    var pool := SKILLS if skill else SPELLS
    return pool.get(id, {}).get("name", ("Skill %d" if skill else "Spell %d") % id)

static func skill_use(id: int) -> String:
    match id:
        401: return "Evade attacks"
        402: return "Parry with a melee weapon"
        404: return "Block with a shield"
        421: return "Strike with a melee weapon"
        425: return "Shoot a ranged weapon"
        430: return "Unarmed strikes"
        450: return "Unarmed accuracy and damage"
        452: return "Mace accuracy and damage"
        457: return "Short sword accuracy and damage"
    return ""

# PlayerPersonalAction accepts only Second Wind directly. The inactive
# spells in §9.7.38 can still appear in a returning character's record.
static func activatable(skill: bool, id: int) -> bool:
    if skill:
        return id == SECOND_WIND
    return SPELLS.has(id) and id not in INACTIVE_SPELLS

static func listing(proto: int, id: int) -> String:
    if MOBS.get(proto, {}).get("role") == "trainer":
        return ability(id >= SKILL_OFFSET, id % SKILL_OFFSET)
    if LISTINGS.get(proto, {}).has(id):
        return item(LISTINGS[proto][id])
    return "Listing %d" % id

static func entity(entry: Dictionary) -> String:
    if entry.get("flags", 0) & 32:
        return "Fallen traveler"
    match entry.kind:
        1:
            if entry.get("flags", 0) & 16:
                return "Stranger"
            if entry.has("traveler"):
                var name: String = COAT_NAMES[entry.traveler % COATS.size()] + " traveler"
                var index: int = entry.traveler / COATS.size()
                return name if not index else "%s %d" % [name, index + 1]
            return "Traveler"
        2, 3:
            return MOBS.get(entry.proto, {}).get("name", "Creature %d" % entry.proto).trim_prefix("Saltwind ")
        4: return item(entry.proto)
        5: return "Traveler’s remains"
        6: return "Creature remains"
        7: return "Mana node"
        8: return "Spell wall"
        9: return "Rift"
    return "Unknown presence"

# Shared by the character artist and the crosshair. Each family uses a
# simple silhouette with its own height. Unknown creatures keep a name tag.
static func form(kind: int, proto: int) -> String:
    if kind != 2:
        return "person" if kind in [1, 3] else "object"
    match proto:
        1017, 1027, 1055, 1071: return "rat"
        1001, 1008, 1012, 1048, 1051, 1057, 1058, 1059: return "crawler"
        1013, 1014, 1015, 1020, 1022: return "wing"
        1018, 1019, 1023, 1025: return "plant"
        1028, 1029, 1030, 1038, 1041, 1054: return "slime"
        1009, 1036, 1037, 1052, 1061: return "beast"
        1026, 1032, 1056, 1064, 1065, 1066, 1067, 1068: return "spirit"
    return "person"

static func height(kind: int, proto: int) -> float:
    match form(kind, proto):
        "rat", "crawler", "slime": return 0.87
        "beast": return 1.38
        "object":
            match kind:
                4, 5, 6: return 0.55
                7: return 1.5
    return 1.94
