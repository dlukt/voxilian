extends Node

const Welcome := preload("res://ui/welcome.gd")
const Vista := preload("res://view/vista.gd")
const Terrain := preload("res://world/terrain.gd")
const State := preload("res://world/state.gd")
const Player := preload("res://view/player.gd")
const WorldView := preload("res://view/world_view.gd")
const Hud := preload("res://ui/hud.gd")
const Replay := preload("res://net/replay.gd")
const Play := preload("res://ui/play.gd")
const Settings := preload("res://ui/settings.gd")
const Account := preload("res://ui/account.gd")
const Online := preload("res://net/online.gd")
const Desktop := preload("res://auth/desktop.gd")
const PRACTICE := "res://testdata/world/chunk_v1.hex"
const START := Vector3(-44.5, 0, 116.5)

@onready var player: Player = $World/Player
@onready var view: WorldView = $World
@onready var hud: Hud = $HUD

var replay := Replay.new()
var _practice := true
var welcome := Welcome.new()
var vista := Vista.new()
var game := Play.new()
var settings := Settings.new()
var _resume_on_close := false
var account := Account.new()
var live := Online.new()
var auth := Desktop.new()
var browser_opener := auth.open_browser
var _online := false
var _title := ""
var _leave_requested := false
var _login_note := ""
var _issuer := OS.get_environment("VOXILIAN_ISSUER")
var _server := OS.get_environment("VOXILIAN_WS_URL")
var _destination := ""

func _ready() -> void:
    if not OS.has_feature("editor") and _issuer.is_empty() and _server.is_empty():
        var path := OS.get_executable_path().get_base_dir().path_join("lan.json")
        if FileAccess.file_exists(path):
            var profile: Variant = JSON.parse_string(FileAccess.get_file_as_string(path))
            auth.lan = true
            _server = "ws://127.0.0.1:8180/ws"
            _destination = "LAN  ·  " + str(profile.get("address", "")) if profile is Dictionary else "Invalid LAN profile"
    if _issuer.is_empty():
        _issuer = "http://127.0.0.1:8180/realms/voxilian"
    if _server.is_empty():
        _server = "ws://127.0.0.1:8080/ws"
    if _destination.is_empty():
        _destination = _server.get_slice("/", 2)
    view.add_child(vista)
    vista.environment = player.eyes.environment
    hud.get_node("Screen").add_child(welcome)
    welcome.play_online.connect(_open_online)
    welcome.practice.connect(_start.bind(true))
    welcome.replay.connect(_start.bind(false))
    welcome.settings.connect(_settings_open)
    hud.get_node("Screen").add_child(game)
    game.name = "Play"
    game.modal.connect(_modal)
    game.request.connect(_game_action)
    hud.get_node("Screen").add_child(account)
    account.name = "Account"
    hud.get_node("Screen").add_child(settings)
    settings.name = "Settings"
    settings.prefs.read_from(settings.config_path)
    player.remote_session = "--remote-look" in OS.get_cmdline_user_args()
    if player.remote_session:
        settings.prefs.remote_look = true
    settings.applied.connect(_apply_settings)
    settings.hidden.connect(_settings_closed)
    account.settings_requested.connect(_settings_open)
    _apply_settings()
    account.offline.connect(_home)
    hud.get_node("%Home").pressed.connect(_home)
    account.login.connect(_login)
    account.request.connect(_request)
    account.cancel.connect(_disconnect.bind("Connection cancelled."))
    account.logout.connect(_logout)
    account.hidden.connect(_resume)
    auth.progress.connect(_message)
    auth.failed.connect(_disconnect)
    auth.signed_out.connect(_signed_out)
    auth.authorized.connect(_authorized)
    auth.browser_requested.connect(_browser)
    live.failed.connect(_disconnect)
    live.notice.connect(_message)
    live.received.connect(_packet)
    hud.online_requested.connect(_open_online)
    hud.mode_requested.connect(_start)
    hud.interrupt_requested.connect(_interrupt)
    hud.resume_requested.connect(player.resume)
    player.sampled.connect(_move)
    player.relocated.connect(view.land)
    player.capture_changed.connect(_capture_changed)
    _home()

func _capture_changed(active: bool) -> void:
    if not active:
        game.stop_attacking()
    hud.set_captured(active, not player.blocked)

func _home() -> void:
    _stop()
    _online = false
    _leave_requested = false
    account.hide()
    hud.lobby()
    welcome.show()
    _backdrop()

func _backdrop() -> void:
    if not vista.current or view._terrain == null:
        vista.make_current()
        vista.traveler.show()
        view.display(vista.terrain(), vista.position)

func _play_camera() -> void:
    vista.traveler.hide()
    player.eyes.make_current()

func _start(practice: bool) -> void:
    _online = false
    account.hide()
    _stop()
    welcome.hide()
    _play_camera()
    _practice = practice
    hud.begin(practice)
    if not practice:
        replay.start()
        hud.refresh(replay)
        return
    var terrain := Terrain.new()
    var bytes := FileAccess.get_file_as_string(PRACTICE).strip_edges().hex_decode()
    if not terrain.put_chunk(Vector2i(-2, 3), 3, bytes):
        push_error("Could not load the practice chunk")
        return
    view.display(terrain, START)
    player.enter(terrain, START, 0, deg_to_rad(-15))

func _stop() -> void:
    live.stop()
    auth.stop()
    replay.stop()
    player.leave()
    view.clear()

func _interrupt() -> void:
    _stop()
    hud.begin(false)
    hud.refresh(replay)

func _physics_process(_delta: float) -> void:
    if _online:
        if live.playing() and _leave_requested and not player.prediction.moving:
            _leave_requested = false
            live.leave()
        if live.playing():
            view.sync(live.session.world)
        return
    if replay.status != Replay.Status.RUNNING:
        return
    replay.advance()
    if replay.status == Replay.Status.FAILED:
        player.leave()
        view.clear()
        hud.begin(false)
        hud.refresh(replay)
        return
    hud.refresh(replay)
    var state := replay.session.world
    if state == null:
        return
    if player.terrain == null:
        var owner: Dictionary = state.entities[State.SELF]
        var start := Vector3(owner.pos) / 1000.0
        view.display(state.terrain, start)
        player.enter(state.terrain, start, owner.angle, deg_to_rad(-7))
    view.sync(state)

func _input(event: InputEvent) -> void:
    if settings.visible:
        if settings.handle(event):
            get_viewport().set_input_as_handled()
        return
    if event.is_action_pressed("settings"):
        _settings_open()
        get_viewport().set_input_as_handled()
        return
    if player.captured and event.is_action_pressed("toggle_mouse_look"):
        settings.prefs.remote_look = not player.remote_look
        _apply_look_mode()
        if not settings.prefs.save_to(settings.config_path):
            push_warning("Could not save mouse look. Changes apply to this run only.")
        get_viewport().set_input_as_handled()
        return
    if _online:
        if not live.playing() and event.is_action_pressed("release_mouse") and account.find_child("SignIn", true, false):
            _home()
            get_viewport().set_input_as_handled()
            return
        if not live.playing() or _leave_requested:
            return
        if not account.visible and (player.captured or game.busy()):
            if game.handle_input(event):
                get_viewport().set_input_as_handled()
                return
            if game.busy():
                return
        if event.is_action_pressed("release_mouse"):
            if account.visible:
                account.hide()
            else:
                player.blocked = true
                player.release()
                account.pause_menu(_title)
            get_viewport().set_input_as_handled()
        return
    if player.captured and event.is_action_pressed("show_pack"):
        hud.toggle_pack()
        get_viewport().set_input_as_handled()

func _unhandled_input(event: InputEvent) -> void:
    if _online or settings.visible:
        return
    if event.is_action_pressed("play_online"):
        _open_online()
    elif not welcome.visible and event.is_action_pressed("restart"):
        _start(_practice)
    elif event.is_action_pressed("practice"):
        _start(true)
    elif event.is_action_pressed("replay"):
        _start(false)
    elif event.is_action_pressed("interrupt") and not _practice and not welcome.visible:
        _interrupt()

func _process(_delta: float) -> void:
    var now := Time.get_ticks_msec()
    auth.poll(now)
    live.poll(now)
    if live.playing():
        game.update(player.eyes, player.captured, now)

func _exit_tree() -> void:
    live.stop()
    auth.stop()

func _open_online() -> void:
    _online = true
    welcome.hide()
    _backdrop()
    replay.stop()
    player.leave()
    hud.lobby()
    account.sign_in(_destination)

func _login(remember: bool, restore: bool) -> void:
    _login_note = ""
    if (not live.socket.valid_url(_server) or not Desktop.valid_issuer(_issuer)
            or _issuer.begins_with("https:") != _server.begins_with("wss:")):
        _disconnect("Check the game server and sign-in addresses.")
        return
    if remember or restore:
        _login_note = "Session only. The system keyring is unavailable."
    auth.start(_issuer, remember, restore)

func _browser(address: String) -> void:
    if browser_opener.call(address) != OK:
        _disconnect("Could not open your browser. Check the system browser setting.")

func _authorized(access: String, renewal: bool, saved: bool) -> void:
    if renewal:
        live.send(101, {"access_token": access})
        return
    if saved:
        _login_note = "Login saved in the system keyring."
    account.message("Loading your characters…")
    live.start(_server, access, Time.get_ticks_msec())

func _request(opcode: int, payload: Dictionary) -> void:
    if opcode == 126:
        if live.playing():
            _leave_requested = true
            account.waiting("Leaving the world", "Saving your character…")
        return
    if opcode == 124:
        for entry in live.session.characters:
            if entry.slot == payload.slot:
                _title = entry.name
    live.send(opcode, payload)

func _packet(frame: Dictionary) -> void:
    var state := live.session.world
    match frame.opcode:
        216:
            if state == null:
                _clear_world()
                account.roster(live.session.characters, _login_note)
                _login_note = ""
        218:
            if state == null:
                account.progress(live.session.loaded_chunks(), live.session.expected_chunks())
        219:
            var owner: Dictionary = state.entities[State.SELF]
            var start := Vector3(owner.pos) / 1000.0
            account.hide()
            _play_camera()
            view.display(state.terrain, start)
            hud.live(state, _title)
            game.begin(state)
            player.enter(state.terrain, start, owner.angle, deg_to_rad(-7), true)
            if settings.visible:
                _resume_on_close = true
                _modal(true)
            view.sync(state)
        203:
            if state != null:
                var feet := Vector3(state.entities[State.SELF].pos) / 1000.0
                if player.prediction.feet.distance_to(feet) > 12.0:
                    player.relocate(feet)
        205:
            if frame.payload.entity == State.SELF:
                hud.locate(state)
                player.correct(state.last_input, Vector3(frame.payload.pos) / 1000.0, frame.tick)
        210:
            view.effect(frame.payload)
        215:
            hud.locate(state)
            player.relocate(Vector3(frame.payload.pos) / 1000.0)
        207, 208, 211:
            if frame.opcode != 211 and frame.payload.entity != State.SELF:
                return
            player.prediction.can_run = state.stats.get(1, {}).get(3, {}).get("value", 100) >= 10
            hud.update_stats(state)
            if frame.opcode == 211 and game.busy():
                view.sound.menu(true)
    if live.playing():
        game.receive(frame.opcode, frame.payload)

func _modal(shown: bool) -> void:
    player.blocked = shown
    if shown:
        if player.captured:
            view.sound.menu()
        player.release()
        hud.resume.hide()
    else:
        player.resume()

func _game_action(opcode: int, payload: Dictionary) -> void:
    if live.playing() and live.send(opcode, payload) and opcode == 103:
        view.hand.swing()

func _move(payload: Dictionary) -> void:
    if live.playing():
        live.send(102, payload)

func _message(detail: String) -> void:
    if live.playing():
        if not account.visible:
            game.feedback(detail)
            return
        player.release()
        account.pause_menu(_title)
    elif live.session.phase == Online.Phase.AUTHENTICATED and not account.draft and _title:
        account.roster(live.session.characters)
    account.message(detail)

func _resume() -> void:
    if _online and live.playing() and not settings.visible:
        player.blocked = false
        player.resume()

func _clear_world() -> void:
    _leave_requested = false
    game.end()
    player.leave()
    hud.lobby()
    if not vista.current:
        _backdrop()
    _title = ""

func _disconnect(detail: String) -> void:
    _clear_world()
    live.stop()
    auth.stop()
    account.sign_in(_destination, detail)

func _logout() -> void:
    _clear_world()
    live.stop()
    account.waiting("Signing out", "Closing your session…")
    auth.sign_out()

func _signed_out(revoked: bool) -> void:
    _disconnect("Signed out." if revoked else "Sign-out incomplete. Check your keyring and account sessions.")

func _settings_open() -> void:
    _resume_on_close = player.captured
    _modal(true)
    settings.show_page()

func _settings_closed() -> void:
    if welcome.visible or account.visible or game.busy():
        game.refocus()
        return
    player.blocked = false
    if _resume_on_close:
        player.resume()
    else:
        hud.set_captured(false)

func _apply_settings() -> void:
    var prefs := settings.prefs
    prefs.apply()
    vista.reduced_motion = prefs.reduced_motion
    view.reduced_motion = prefs.reduced_motion
    view.hand.enabled = prefs.show_weapon
    view.surface.set_shader_parameter("reduced_motion", prefs.reduced_motion)
    hud.reduced_motion = prefs.reduced_motion
    hud.update_conditions()
    player.sensitivity = Player.SENSITIVITY * prefs.sensitivity
    hud.update_bindings(prefs.scale)
    _apply_look_mode()

func _apply_look_mode() -> void:
    player.remote_look = settings.prefs.remote_look
    hud.set_look_mode(player.remote_look)
    game.update_bindings(player.remote_look)
