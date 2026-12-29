extends SceneTree

# Editor-only offline walkthrough. The regular scene and the exported client
# never look for local drafts. Only worldbuild's in-memory snapshot is used.
const Main := preload("res://app/main.gd")
const Client := preload("res://app/main.tscn")
const Terrain := preload("res://world/terrain.gd")
const Move := preload("res://world/movement.gd")

var client: Main
var terrain := Terrain.new()
var cells: Dictionary[Vector2i, Array] = {}
var portals: Array = []
var pins: Array = []
var home := Vector2i.ZERO
var start := Vector2i.ZERO
var pin_index := -1
var info: Label
var location := "Start"

func _initialize() -> void:
    _launch.call_deferred()

func _launch() -> void:
    var args := OS.get_cmdline_user_args()
    if args.is_empty() or not terrain.valid or not _read(args[0]):
        push_error("Use tools/world_editor.sh play with a valid worldbuilding draft.")
        quit(1)
        return
    start = home
    if args.size() >= 3 and args[1].is_valid_int() and args[2].is_valid_int():
        start = Vector2i(args[1].to_int(), args[2].to_int())
    client = Client.instantiate()
    root.add_child(client)
    # Enter the same local practice controls, camera and view as F5. Disable
    # the main menu's switches to replay/login for this standalone window.
    client._start(true)
    client.set_process(false)
    client.set_physics_process(false)
    client.set_process_input(false)
    client.set_process_unhandled_input(false)
    client.hud.hide()
    root.title = "Voxilian  ·  World Builder  ·  Offline"
    info = Label.new()
    info.mouse_filter = Control.MOUSE_FILTER_IGNORE
    info.position = Vector2(18, 14)
    info.add_theme_constant_override("outline_size", 5)
    info.add_theme_color_override("font_outline_color", Color("101b21"))
    root.add_child(info)
    root.window_input.connect(_key)
    _jump(start, "Start")
    if "--verify" in args:
        if not _verify():
            push_error("Offline world preview verification failed.")
            quit(1)
            return
        print("World Builder walkthrough OK — %d cells, %d pins, %d portals" % [
            cells.size(), pins.size(), portals.size()])
        quit()

func _read(path: String) -> bool:
    if not FileAccess.file_exists(path):
        return false
    var data: Variant = JSON.parse_string(FileAccess.get_file_as_string(path))
    if not data is Dictionary or data.get("world_version") != 1 or not data.get("cells") is Array:
        return false
    home = _xz(data.home)
    pins = data.pins
    portals = data.portals
    for cell: Dictionary in data.cells:
        var key := Vector2i(cell.x, cell.z)
        if cells.has(key) or cell.chunks.size() != 4:
            return false
        cells[key] = cell.chunks
    return cells.size() == 576

func _xz(pos: Array) -> Vector2i:
    return Vector2i(pos[0], pos[2])

func _cover(square: Vector2i) -> bool:
    var center := Terrain.cell_at_mm(Vector3i(square.x, 0, square.y) * 1000)
    if terrain.center == center and not terrain.cells.is_empty():
        return true
    terrain.track_cell(center)
    for cell: Vector2i in terrain.cells:
        if not cells.has(cell):
            continue
        for index in 4:
            var chunk := cell * 2 + Vector2i(index & 1, index >> 1)
            if not terrain.chunks.has(chunk):
                var bytes := Marshalls.base64_to_raw(cells[cell][index])
                if not terrain.put_chunk(cell, index, bytes):
                    push_error("Bad worldbuild chunk at %s" % chunk)
                    quit(1)
                    return false
    return true

func _portal(square: Vector2i) -> Dictionary:
    for gate: Dictionary in portals:
        var low := _xz(gate.min)
        if Rect2i(low, _xz(gate.max) - low).has_point(square):
            return gate
    return {}

func _landing(square: Vector2i) -> Vector3:
    # Centre the feet in the requested square. If a wall or a portal was
    # selected, stand on the nearest open ring inside the loaded district.
    for r in 17:
        for x in range(-r, r+1):
            for z in range(-r, r+1):
                if maxi(absi(x), absi(z)) != r:
                    continue
                var at := square + Vector2i(x, z)
                var feet := Vector3(at.x + 0.5, 0, at.y + 0.5)
                if terrain.block_at(feet) == 0 and _portal(at).is_empty():
                    return feet
    return Vector3.INF

func _jump(square: Vector2i, title: String) -> void:
    if not _cover(square):
        return
    var at := _landing(square)
    if not at.is_finite():
        if square == home:
            push_error("Missing walkable home in the preview.")
            quit(1)
            return
        _jump(home, "No open landing · Home")
        return
    location = title
    client.view.display(terrain, at)
    client.player.enter(terrain, at, 0, deg_to_rad(-8))

func _key(event: InputEvent) -> void:
    if event is not InputEventKey or not event.pressed or event.echo:
        return
    match event.keycode:
        KEY_HOME:
            _jump(home, "Home")
        KEY_R:
            _jump(start, "Start")
        KEY_F2:
            client.player.remote_look = not client.player.remote_look
        KEY_PAGEUP, KEY_PAGEDOWN:
            if not pins.is_empty():
                var step := 1 if event.keycode == KEY_PAGEDOWN else -1
                if pin_index < 0 and step < 0:
                    pin_index = 0
                pin_index = posmod(pin_index + step, pins.size())
                var pin: Dictionary = pins[pin_index]
                _jump(_xz(pin.position), pin.name)

func _process(_delta: float) -> bool:
    if client == null or info == null:
        return false
    var p := client.player.position
    var square := Vector2i(floori(p.x), floori(p.z))
    if not _cover(square):
        return true
    var gate := _portal(square)
    if not gate.is_empty():
        _jump(_xz(gate.destination), gate.name)
    var hint := "Esc releases mouse" if client.player.captured else "Click to resume"
    info.text = "DRAFT   ·   %s   ·   X %d   Z %d\nWASD   Shift run   R restart   Home   PgUp/Dn pins   F2 look   ·   %s" % [
        location, square.x, square.y, hint]
    return false

func _verify() -> bool:
    if client.player.terrain != terrain or client.view.ground.get_child_count() == 0:
        return false
    for gate: Dictionary in portals:
        var entry := _xz(gate.min)
        if _portal(entry) != gate:
            return false
        var destination := _xz(gate.destination)
        _jump(destination, gate.name)
        if terrain.block_at(client.player.position) != 0 or terrain.center != Terrain.cell_at_mm(Vector3i(destination.x, 0, destination.y) * 1000):
            return false
    _jump(start, "Start")
    var feet := client.player.position
    return terrain.block_at(feet) == 0 and Move.step(terrain, feet, Move.FORWARD, 0, false).z < feet.z
