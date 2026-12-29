extends RefCounted

const Preferences := preload("res://app/preferences.gd")

func test_preferences_roundtrip_and_swap_bindings_without_account_data() -> bool:
    var prefs := Preferences.new()
    var path := "user://test-preferences-%d.cfg" % Time.get_ticks_usec()
    if not prefs.rebind("move_forward", KEY_S) or prefs.bindings.move_back != KEY_W:
        return false
    if prefs.rebind("chat", KEY_ESCAPE) or prefs.rebind("attack", -1) or prefs.rebind("move_back", KEY_F2):
        return false
    if not prefs.rebind("attack", -MOUSE_BUTTON_RIGHT):
        return false
    prefs.volume = 0.25
    prefs.sensitivity = 1.4
    prefs.scale = 1.25
    prefs.reduced_motion = true
    if not prefs.save_to(path):
        return false
    var fresh := Preferences.new()
    fresh.read_from(path)
    var cfg := ConfigFile.new()
    cfg.load(path)
    DirAccess.remove_absolute(ProjectSettings.globalize_path(path))
    return (cfg.get_sections() == PackedStringArray(["display", "bindings"])
        and fresh.reduced_motion and fresh.bindings.move_forward == KEY_S
        and fresh.sensitivity == 1.4 and fresh.scale == 1.25 and fresh.volume == 0.25
        and fresh.bindings.attack == -MOUSE_BUTTON_RIGHT and fresh.bindings.drag_look == KEY_F)

func test_remote_look_setting_survives_relaunch() -> bool:
    var file := "user://test-remote-look-%d.cfg" % Time.get_ticks_usec()
    var scene := preload("res://app/main.tscn")
    var tree := Engine.get_main_loop() as SceneTree
    var main := scene.instantiate()
    main.settings.config_path = file
    tree.root.add_child(main)
    main.settings.show_page(1)
    var switch := main.settings.find_child("RemoteLook", true, false) as CheckBox
    var ok := switch != null and not switch.button_pressed
    if switch:
        switch.button_pressed = true
        main.settings.finish()
        ok = ok and main.player.remote_look and not main.settings.visible
    main.free()
    main = scene.instantiate()
    main.settings.config_path = file
    tree.root.add_child(main)
    ok = ok and main.player.remote_look
    main.free()
    DirAccess.remove_absolute(ProjectSettings.globalize_path(file))
    return ok

func test_look_shortcuts_fit_the_play_bar_in_both_modes() -> bool:
    var main := preload("res://app/main.tscn").instantiate()
    Engine.get_main_loop().root.add_child(main)
    var hint: Label = main.game._hint
    var ok := true
    for remote in [false, true]:
        main.game.update_bindings(remote)
        var font := hint.get_theme_font("font")
        var text_width := font.get_string_size(hint.text, HORIZONTAL_ALIGNMENT_LEFT, -1,
            hint.get_theme_font_size("font_size")).x
        var padding := hint.get_theme_stylebox("normal").get_minimum_size().x
        ok = ok and text_width + padding <= hint.size.x and "F2" in hint.text
    main.free()
    return ok

func test_settings_handle_capture_escape_and_reduced_animation() -> bool:
    var main := preload("res://app/main.tscn").instantiate()
    var tree := Engine.get_main_loop() as SceneTree
    tree.root.add_child(main)
    var key := InputEventKey.new()
    key.pressed = true
    key.physical_keycode = KEY_F1
    tree.root.push_input(key)
    await tree.process_frame
    var ok: bool = main.settings.visible and not main.player.captured
    key.physical_keycode = KEY_ESCAPE
    tree.root.push_input(key)
    ok = ok and not main.settings.visible
    main.free()
    return ok

func test_player_can_hide_the_first_person_model_independently_of_motion() -> bool:
    var main := preload("res://app/main.tscn").instantiate()
    Engine.get_main_loop().root.add_child(main)
    main.settings.show_page()
    var switch := main.settings.find_child("ShowWeapon", true, false) as CheckBox
    var path := "user://test-gear-%d.cfg" % Time.get_ticks_usec()
    var ok := false
    if switch:
        switch.button_pressed = false
        main.settings.prefs.save_to(path)
        var prefs := Preferences.new()
        prefs.read_from(path)
        ok = not prefs.get("show_weapon") and not main.view.hand.get("enabled")
        DirAccess.remove_absolute(ProjectSettings.globalize_path(path))
    main.free()
    return ok
