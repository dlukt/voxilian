extends SceneTree

# Every test returns true on completion. A runtime error aborting a test
# returns null or false and must also fail the process.
func _initialize() -> void:
    await process_frame
    var passed := 0
    var failed := 0
    for filename in DirAccess.get_files_at("res://tests"):
        if not filename.ends_with("_test.gd"):
            continue
        var suite := load("res://tests/" + filename) as Script
        if suite == null or not suite.can_instantiate():
            failed += 1
            continue
        var subject: RefCounted = suite.new()
        var count := 0
        for method in suite.get_script_method_list():
            if not method.name.begins_with("test_"):
                continue
            count += 1
            if await subject.call(method.name) == true:
                passed += 1
            else:
                failed += 1
                push_error("FAIL %s / %s" % [filename, method.name])
        if count == 0:
            failed += 1
            push_error("No tests in " + filename)
    print("Client tests: %d passed, %d failed" % [passed, failed])
    quit(0 if passed > 0 and failed == 0 else 1)
