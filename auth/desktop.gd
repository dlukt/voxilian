extends RefCounted

# The companion uses OS-backed key storage when the player asks to remember
# them. Its pipe carries short commands and JSON events, never shell arguments.
signal browser_requested(address: String)
signal authorized(access: String, renewal: bool, saved: bool)
signal progress(message: String)
signal failed(message: String)
signal signed_out(revoked: bool)

const HELPER := "voxilian-auth"
const SOURCE := "res://auth/helper"
const GRACE_MS := 90000

var lan := false
var _issuer := ""
var _process := {}
var _children: Array[Dictionary] = []
var _browser_pid := -1
var _command := ""
var _deadline := 0
var _expires := 0
var _renew := 0
var _building := false
var _buffer := PackedByteArray()

static func valid_issuer(value: String) -> bool:
    var pattern := RegEx.create_from_string(
        "^(http://127[.]0[.]0[.]1:[0-9]{1,5}|https://[a-zA-Z0-9.-]+(:[0-9]{1,5})?)/realms/voxilian$")
    return pattern.search(value) != null

func start(issuer: String, remember: bool, restore: bool = false) -> void:
    stop()
    if not valid_issuer(issuer):
        _fail("Invalid sign-in server.")
        return
    _issuer = issuer
    _command = "restore" if restore else ("remember" if remember else "login")
    if OS.has_feature("editor") and _needs_build():
        _building = true
        progress.emit("Building local sign-in support…")
        var path := ProjectSettings.globalize_path(SOURCE)
        var err := DirAccess.make_dir_recursive_absolute(_binary().get_base_dir())
        if err == OK:
            _process = OS.execute_with_pipe("go", ["-C", path, "build", "-mod=readonly",
                "-trimpath", "-o", _binary(), "."], false)
        _deadline = Time.get_ticks_msec() + 180000
        if _process.is_empty():
            _fail("Install Go 1.27 or use the packaged desktop client.")
    else:
        _launch()

func _binary() -> String:
    var file := HELPER + ".exe" if OS.has_feature("windows") else HELPER
    if OS.has_feature("editor"):
        return ProjectSettings.globalize_path("res://.godot/client/" + file)
    return OS.get_executable_path().get_base_dir().path_join(file)

func _needs_build() -> bool:
    if not FileAccess.file_exists(_binary()):
        return true
    var stamp := FileAccess.get_modified_time(_binary())
    for file in DirAccess.get_files_at(SOURCE):
        if FileAccess.get_modified_time(SOURCE.path_join(file)) > stamp:
            return true
    return false

func _launch() -> void:
    _building = false
    var args := PackedStringArray([_issuer])
    if lan:
        args.append("--lan")
    _process = OS.execute_with_pipe(_binary(), args, false)
    if _process.is_empty():
        _fail("The sign-in companion is missing. Check the client installation.")
        return
    progress.emit("Restoring your session…" if _command == "restore" else "Opening your browser…")
    _send(_command)

func open_browser(address: String) -> Error:
    if OS.get_name() != "Linux":
        return OS.shell_open(address)
    # Keep the launcher's PID so we can collect its exit status. Its error
    # stream may repeat the sign-in address and must not reach the game log.
    var child := OS.execute_with_pipe("xdg-open", [address], false)
    if child.is_empty():
        return ERR_CANT_FORK
    _browser_pid = child.pid
    _children.append(child)
    return OK

func _discard(stream: FileAccess) -> void:
    var available := stream.get_length()
    if available > 0:
        stream.get_buffer(mini(8192, available))

func _poll_children() -> void:
    for i in range(_children.size() - 1, -1, -1):
        var child := _children[i]
        if child.has("stdio"):
            _discard(child.stdio)
            _discard(child.stderr)
        if OS.is_process_running(child.pid):
            continue
        _children.remove_at(i)
        if child.pid == _browser_pid:
            _browser_pid = -1
            if _command in ["login", "remember"] and OS.get_process_exit_code(child.pid) != 0:
                _fail("Could not open your browser. Check the system browser setting.")

func _send(command: String) -> void:
    _command = command
    var pipe: FileAccess = _process.stdio
    if not pipe.store_line(command):
        _fail("Could not reach sign-in support.")
        return
    pipe.flush()
    _deadline = Time.get_ticks_msec() + (185000 if command in ["login", "remember"] else 22000)

func poll(now: int) -> void:
    if _children:
        _poll_children()
    if _process.is_empty():
        return
    if _deadline > 0 and now >= _deadline:
        _fail("Sign-in timed out. Please try again.")
        return
    if _expires > 0 and now >= _expires + GRACE_MS:
        _fail("Your session expired. Please sign in again.")
        return
    # Windows reports a broken pipe when polling an empty stderr after
    # the helper exits. Its final JSON line can still be waiting on stdout.
    var running := OS.is_process_running(_process.pid)
    if running:
        _discard(_process.stderr)
    if _building:
        if not running:
            var result := OS.get_process_exit_code(_process.pid)
            _process.clear()
            if result == 0 and FileAccess.file_exists(_binary()):
                _launch()
            else:
                _fail("Could not build sign-in support. Check Go 1.27 and module access.")
        return
    var pipe: FileAccess = _process.stdio
    var available := pipe.get_length()
    if available > 0:
        _buffer.append_array(pipe.get_buffer(mini(16384, available)))
    if not _buffer.is_empty():
        var newline := _buffer.find(10)
        if newline >= 0:
            var parser := JSON.new()
            var error := parser.parse(_buffer.slice(0, newline).get_string_from_utf8())
            _buffer = _buffer.slice(newline + 1)
            if error != OK or parser.data is not Dictionary:
                _fail("Invalid sign-in response.")
            else:
                _event(parser.data, now)
            return
        if _buffer.size() > 16384:
            _fail("Invalid sign-in response.")
    elif not running:
        _fail("The sign-in companion stopped.")
    elif _command.is_empty() and _renew > 0 and now >= _renew:
        _send("refresh")

func _event(event: Dictionary, now: int) -> void:
    # A refresh response may already be in the pipe when Logout is clicked.
    # Only the companion's revocation result may finish that transition.
    if _command == "logout" and event.get("kind") not in ["signed_out", "revocation_failed"]:
        return
    match event.get("kind", ""):
        "browser":
            if not str(event.get("url", "")).begins_with(_issuer + "/protocol/openid-connect/auth?"):
                _fail("Unexpected browser location.")
                return
            progress.emit("Complete sign-in in your browser.")
            browser_requested.emit(event.url)
        "token":
            var ttl := int(event.get("seconds", 0)) * 1000
            if ttl <= 0 or str(event.get("access", "")).is_empty():
                _fail("The sign-in server returned an expired session.")
                return
            var renewing := _command == "refresh"
            _expires = now + ttl
            _renew = _expires - mini(60000, ttl / 3)
            _deadline = 0
            _command = ""
            authorized.emit(event.access, renewing, event.get("saved", false))
        "signed_out", "revocation_failed":
            stop()
            signed_out.emit(event.kind == "signed_out")
        "unavailable":
            if _command == "refresh":
                _renew = now + 10000
                _deadline = 0
                _command = ""
                progress.emit("Could not renew your session. Retrying…")
            else:
                _fail("Sign-in unavailable. Check the server and try again.")
        "no_session":
            _fail("No saved login. Sign in with your browser.")
        "lan_unavailable":
            _fail("Check lan.json and close other apps using local port 8180.")
        "timeout":
            _fail("Sign-in timed out.")
        _:
            _fail("Your session was rejected. Please sign in again.")

func sign_out() -> void:
    if _process.is_empty() or _building:
        stop()
        signed_out.emit(true)
        return
    _renew = 0
    _expires = 0
    _send("logout")

func _fail(message: String) -> void:
    stop()
    failed.emit(message)

func stop() -> void:
    _browser_pid = -1
    if not _process.is_empty():
        # Closing stdin asks the companion to exit. Collect it on a later
        # frame even when the player stays in the menu or starts over.
        _children.append({"pid": _process.pid})
        _process.stdio.close()
        _process.stderr.close()
    _process.clear()
    _buffer.clear()
    _command = ""
    _deadline = 0
    _renew = 0
    _expires = 0
    _building = false
