extends RefCounted

const Auth := preload("res://auth/desktop.gd")

func test_companion_path_matches_the_platform_executable() -> bool:
    var helper := Auth.new()._binary()
    var expected := "voxilian-auth.exe" if OS.has_feature("windows") else "voxilian-auth"
    return helper.is_absolute_path() and helper.get_file() == expected

func test_token_rotation_and_signout_while_renewing() -> bool:
    var auth := Auth.new()
    var events := []
    auth.authorized.connect(func(_value, renewal, saved): events.append([renewal, saved]))
    auth._event({"kind": "token", "seconds": 300, "access": "fixture"}, 1000)
    if auth._renew != 241000 or auth._expires != 301000:
        return false
    auth._command = "refresh"
    auth._event({"kind": "token", "seconds": 300, "access": "fixture", "saved": true}, 241000)
    if auth._renew != 481000 or auth._expires != 541000:
        return false
    auth._command = "logout"
    auth._event({"kind": "token", "seconds": 300, "access": "fixture"}, 482000)
    return events == [[false, false], [true, true]] and auth._command == "logout"

func test_only_loopback_may_use_local_plaintext() -> bool:
    return (Auth.valid_issuer("http://127.0.0.1:8180/realms/voxilian")
        and Auth.valid_issuer("https://id.example.org/realms/voxilian")
        and not Auth.valid_issuer("http://id.example.org/realms/voxilian")
        and not Auth.valid_issuer("https://id.example.org/realms/else"))

func test_cancel_reaps_the_exited_helper_while_the_game_keeps_running() -> bool:
    if OS.get_name() != "Linux":
        return true
    var auth := Auth.new()
    # Stand in for a helper that waits on its command pipe until cancellation.
    var child := OS.execute_with_pipe("cat", [], false)
    if child.is_empty():
        return false
    var pid: int = child.pid
    auth._process = child
    auth.stop()
    for i in 200:
        auth.poll(Time.get_ticks_msec())
        if not FileAccess.file_exists("/proc/%d/status" % pid):
            return true
        OS.delay_msec(2)
    OS.is_process_running(pid)
    return false
