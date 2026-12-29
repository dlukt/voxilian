extends SceneTree

const FIXTURES := ["res://testdata/replay/saltwind.hex", "res://testdata/world/chunk_v1.hex"]
var failed := false

func _init() -> void:
    for path in FIXTURES:
        if not FileAccess.file_exists(path):
            failed = true
            push_error("Missing runtime file " + path)
    for path in ["res://app/main.tscn", "res://world/catalog_data.gd", "res://world/generator.gd",
            "res://auth/desktop.gd", "res://view/buses.tres", "res://view/terrain.gdshader",
            "res://view/hand.gdshader"]:
        if not ResourceLoader.exists(path):
            failed = true
            push_error("Missing runtime resource " + path)
    var terrain = load("res://world/terrain.gd").new()
    if not terrain.procedural(-1):
        failed = true
        push_error("World 1 layout does not match the client build.")
    _visit("res://")
    if not failed:
        if OS.get_cmdline_user_args().size() == 1:
            _notices(OS.get_cmdline_user_args()[0])
        print("Desktop package contents verified")
    quit(int(failed))

func _visit(path: String) -> void:
    var allowed := ["app", "auth", "net", "ui", "world", "view", "backend", "testdata", ".godot"]
    for folder in DirAccess.get_directories_at(path):
        if path == "res://" and not folder in allowed:
            failed = true
            push_error("Unexpected directory " + folder)
        else:
            _visit(path.path_join(folder))
    for file in DirAccess.get_files_at(path):
        var full := path.path_join(file)
        if ((full.begins_with("res://backend/") and not full in load("res://world/layout.gd").FILES)
                or (full.begins_with("res://testdata/") and not full in FIXTURES)
                or full.begins_with("res://auth/helper/")
                or file.get_extension() in ["go", "key", "env", "pem", "sql", "yaml", "json"]):
            failed = true
            push_error("Unexpected file " + full)

func _notices(output: String) -> void:
    var file := FileAccess.open(output, FileAccess.WRITE)
    if file == null:
        failed = true
        push_error("Cannot write desktop notices.")
        return
    file.store_line("Voxilian uses Godot Engine " + Engine.get_version_info().string + "\n")
    file.store_line(Engine.get_license_text())
    for component in Engine.get_copyright_info():
        file.store_line("\n" + component.name)
        for part in component.parts:
            file.store_line("  " + part.license + "   " + ", ".join(part.copyright))
    var texts := Engine.get_license_info()
    for key in texts:
        file.store_line("\n" + key + "\n" + texts[key])
    file.close()
