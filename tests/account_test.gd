extends RefCounted

const Main := preload("res://app/main.tscn")

func test_online_menu_preserves_form_and_deletion_requires_confirmation() -> bool:
    var tree := Engine.get_main_loop() as SceneTree
    var main := Main.instantiate()
    tree.root.add_child(main)
    var ok := await _exercise(tree, main)
    main.free()
    return ok

func _exercise(tree: SceneTree, main: Node) -> bool:
    var online := main.find_child("Online", true, false) as Button
    if online == null:
        return false
    online.pressed.emit()
    await tree.process_frame
    var menu = main.account
    if not menu.visible or main.player.captured or menu.find_child("SignIn", true, false) == null:
        return false
    var requests := []
    menu.request.connect(func(code, data): requests.append([code, data]))
    menu.roster([{"slot": 0, "name": "Wren", "level": 20}])
    var health := menu.find_child("BaseHP0", true, false) as Label
    if not health or health.text != "Base HP 20":
        return false
    menu.find_child("Create1", true, false).pressed.emit()
    var edit: LineEdit = menu.find_child("CharacterName", true, false)
    edit.text = "Mira"
    edit.text_changed.emit(edit.text)
    menu.find_child("Create", true, false).pressed.emit()
    menu.message("That name is taken.")
    if requests.size() != 1 or requests[0][0] != 122 or requests[0][1].name != "Mira" or edit.text != "Mira":
        return false
    menu.roster([{"slot": 0, "name": "Wren", "level": 20}])
    menu.find_child("Delete0", true, false).pressed.emit()
    if requests.size() != 1:
        return false
    menu.find_child("Confirm", true, false).pressed.emit()
    return requests.size() == 2 and requests[1] == [123, {"slot": 0}]

func test_creator_distinguishes_unarmed_skills_and_shows_over_budget() -> bool:
    var main := Main.instantiate()
    Engine.get_main_loop().root.add_child(main)
    var menu = main.account
    menu.roster([])
    menu.find_child("Create0", true, false).pressed.emit()
    menu.draft.title = "Kestrel"
    menu._creation(2)
    var punch := menu.find_child("PickSkill430", true, false) as CheckBox
    var brawl := menu.find_child("PickSkill450", true, false) as CheckBox
    var dodge := menu.find_child("PickSkill401", true, false) as CheckBox
    var slash := menu.find_child("PickSkill421", true, false) as CheckBox
    var create := menu.find_child("Create", true, false) as Button
    var ok := punch != null and brawl != null and dodge != null and slash != null
    if ok:
        ok = "Unarmed" in punch.text and "Unarmed" in brawl.text and "weapon" in slash.text
        punch.button_pressed = true
        brawl.button_pressed = true
        dodge.button_pressed = true
        ok = ok and create.disabled and "15" in menu._remaining.text and "over" in menu._remaining.text
        dodge.button_pressed = false
        ok = ok and not create.disabled and menu.draft.payload().skills == [430, 450]
    main.free()
    return ok
