extends RefCounted

const Character := preload("res://world/character.gd")
const Catalog := preload("res://world/catalog.gd")
const Codec := preload("res://net/codec.gd")

func test_preset_and_starter_points() -> bool:
    var draft := Character.new(1)
    draft.title = "Li"
    if draft.error().is_empty():
        return false
    draft.title = "Věra O'Neil"
    if not draft.error().is_empty() or draft.stat_points() != 0:
        return false
    if Codec.encode(122, draft.payload(), 1, 0).is_empty():
        return false
    draft.stats[3] += 1
    if draft.error().is_empty():
        return false
    draft.stats[3] -= 1
    draft.skills = [401, 452]
    draft.spells = [23]
    if draft.ability_points() != 0 or not draft.error().is_empty():
        return false
    for extra in [23, 32, 30, 999]:
        draft.spells = [23, extra]
        if draft.error().is_empty():
            return false
    return true

func test_catalog_looks_up_vendor_and_listing_in_separate_namespaces() -> bool:
    return (Catalog.listing(2022, 2201) == "Arrow" and Catalog.listing(2021, 2201) == "Listing 2201"
        and Catalog.item(9999) == "Item 9999" and Catalog.ability(false, 32) == "Blink"
        and Catalog.ability(true, 452) == "Mace" and Catalog.ability(true, 32) == "Skill 32"
        and Catalog.ITEMS.size() == 183 and Catalog.MOBS.size() == 88
        and Catalog.form(2, 1071) == "rat" and Catalog.MOBS[1071].name == "Young Rat"
        and Catalog.SPELLS.size() == 150 and Catalog.SKILLS.size() == 19)
